package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// LoginURL is the sign-in link the fake `claude auth login` prints.
const LoginURL = "https://claude.ai/oauth/authorize?code=true&client_id=fake&state=fake-state"

// authLogin is `claude auth login`. It records the call in login.jsonl and its pid in login-pids.txt, then does what
// $FAKE_CLAUDE_DIR/login-mode says: "fail" exits 1 at once with an error; "nolink" prints no link and sleeps; anything
// else prints the link and the paste prompt and waits until a code comes on stdin ("bad#code" fails, any other signs in)
// or the file callback appears (the sign-in finished in a browser on this machine). Signed in, it adds its
// CLAUDE_CONFIG_DIR ("default" when unset; configDir) to signed-in.txt.
func authLogin(dir string, args []string) {
	record(filepath.Join(dir, "login.jsonl"), args)
	appendLine(filepath.Join(dir, "login-pids.txt"), strconv.Itoa(os.Getpid()))
	mode, _ := os.ReadFile(filepath.Join(dir, "login-mode"))
	switch strings.TrimSpace(string(mode)) {
	case "fail":
		fmt.Fprintln(os.Stderr, "Login failed: the fake claude was told to fail")
		os.Exit(1)
	case "nolink":
		fmt.Println("Starting the sign-in…")
		time.Sleep(10 * time.Minute)
		os.Exit(1)
	}
	fmt.Println("Opening browser to sign in…")
	fmt.Printf("If the browser didn't open, visit: \x1b]8;;%s\x07%s\x1b]8;;\x07\n", LoginURL, LoginURL)
	fmt.Print("Paste code here if prompted > ")
	codes := make(chan string)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			codes <- strings.TrimSpace(sc.Text())
		}
		close(codes)
	}()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case code, ok := <-codes:
			if !ok {
				fmt.Fprintln(os.Stderr, "Login failed: stdin closed")
				os.Exit(1)
			}
			appendLine(filepath.Join(dir, "login-codes.txt"), code)
			if code == "bad#code" {
				fmt.Fprintln(os.Stderr, "Login failed: Invalid code")
				os.Exit(1)
			}
			signIn(dir)
			return
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(dir, "callback")); err == nil {
				signIn(dir)
				return
			}
		}
	}
}

// signIn signs this CLAUDE_CONFIG_DIR in. As the real one does, it leaves the folder's .claude.json (made when
// missing) without hasCompletedOnboarding: claude's first-run setup is still to do, in a terminal.
func signIn(dir string) {
	appendLine(filepath.Join(dir, "signed-in.txt"), configDir())
	if _, err := os.Stat(claudeJSON()); os.IsNotExist(err) {
		if d, ok := os.LookupEnv("CLAUDE_CONFIG_DIR"); ok {
			_ = os.MkdirAll(d, 0o700)
		}
		if err := os.WriteFile(claudeJSON(), []byte(`{"numStartups": 0}`), 0o600); err != nil {
			fail(err.Error())
		}
	}
	fmt.Println("\nLogin successful.")
}

// claudeJSON is the config file claude keeps its own state in: <CLAUDE_CONFIG_DIR>/.claude.json, or ~/.claude.json
// with it unset.
func claudeJSON() string {
	if d, ok := os.LookupEnv("CLAUDE_CONFIG_DIR"); ok {
		return filepath.Join(d, ".claude.json")
	}
	return filepath.Join(os.Getenv("HOME"), ".claude.json")
}

// finishSetup is a session's start, which finishes claude's first-run setup as running it in a terminal does: its
// .claude.json says hasCompletedOnboarding true from then on, whatever else it holds kept.
func finishSetup() {
	f := map[string]any{}
	if b, err := os.ReadFile(claudeJSON()); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if f["hasCompletedOnboarding"] == true {
		return
	}
	f["hasCompletedOnboarding"] = true
	b, _ := json.Marshal(f)
	_ = os.WriteFile(claudeJSON(), b, 0o600)
}

// signedIn says whether `claude auth login` signed in this CLAUDE_CONFIG_DIR.
func signedIn(dir string) bool {
	b, _ := os.ReadFile(filepath.Join(dir, "signed-in.txt"))
	return slices.Contains(strings.Split(string(b), "\n"), configDir())
}

// configDir is the sign-in's CLAUDE_CONFIG_DIR as signed-in.txt has it: "default" when unset, and on the harness's
// fake worker with "worker:" in front, so a sign-in there and one here, in the same folder, are told apart.
func configDir() string {
	d, ok := os.LookupEnv("CLAUDE_CONFIG_DIR")
	if !ok {
		d = "default"
	}
	if os.Getenv("FAKE_ON_WORKER") != "" {
		d = "worker:" + d
	}
	return d
}

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err.Error())
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}
