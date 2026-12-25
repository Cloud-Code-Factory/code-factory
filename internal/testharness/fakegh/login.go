package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// authLogin is `gh auth login --web --hostname github.com` as gh 2.108 runs it with no terminal: it prints a one-time
// code and GitHub's page for it on stderr, opens no browser, and waits until GitHub says the code was entered: until
// $FAKE_GH_DIR/github-device says "approve <login>" or "deny". Approved, gh on the worker is signed in as that login. As
// the real one does, it leaves git alone. With a token in the environment it signs nothing in. It keeps its pid in
// github-login-pids.txt.
//
// $FAKE_GH_DIR/github-login-mode changes it: "nocode" never gets a code from GitHub; "old" is a gh from before 2.5, which
// even with no terminal waits for Enter, then opens a browser: $BROWSER, or else the machine's own, which it notes in
// github-browser.txt.
//
// In a terminal the real one asks questions and opens a browser there. Code Factory must never run it so: it fails.
func authLogin(dir string, w World, args []string) {
	for _, env := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if os.Getenv(env) != "" {
			fail("The value of the " + env + " environment variable is being used for authentication.\n" +
				"To have GitHub CLI store credentials instead, first clear the value from the environment.")
		}
	}
	web, host := false, "github.com"
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--web":
			web = true
		case args[i] == "--hostname" && i+1 < len(args):
			i++
			host = args[i]
		default:
			fail("fake gh auth login doesn't know " + args[i])
		}
	}
	if host != "github.com" {
		fail("fake gh signs in only to github.com")
	}
	if !web {
		fail("--web or --with-token required when not running interactively")
	}
	if terminal(os.Stdin) && os.Getenv("GH_PROMPT_DISABLED") == "" {
		appendTo(dir, "github-browser.txt", "asked in a terminal")
		fail("fake gh auth login ran in a terminal: the real one would open a browser there")
	}
	appendTo(dir, "github-login-pids.txt", strconv.Itoa(os.Getpid()))
	mode, _ := os.ReadFile(filepath.Join(dir, "github-login-mode"))
	const code, page = "ABCD-1234", "https://github.com/login/device"
	switch strings.TrimSpace(string(mode)) {
	case "nocode":
		time.Sleep(10 * time.Minute)
		os.Exit(1)
	case "old":
		fmt.Fprintf(os.Stderr, "\n! First copy your one-time code: %s\n- Press Enter to open github.com in your browser... ", code)
		bufio.NewScanner(os.Stdin).Scan()
		if b := os.Getenv("BROWSER"); b == "" {
			appendTo(dir, "github-browser.txt", page)
		} else if err := exec.Command(b, page).Run(); err != nil {
			fmt.Fprintf(os.Stderr, "! Failed opening a web browser at %s\n  %v\n", page, err)
		}
	default:
		fmt.Fprintf(os.Stderr, "\n! First copy your one-time code: %s\nOpen this URL to continue in your web browser: %s\n", code, page)
	}
	answer := filepath.Join(dir, "github-device")
	for {
		b, err := os.ReadFile(answer)
		what, login, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
		switch {
		case err != nil || what == "":
			time.Sleep(50 * time.Millisecond)
			continue
		case what == "approve":
			_ = os.Remove(answer)
			w.WorkerSignedOut, w.WorkerExpired, w.WorkerLogin = false, false, login
			save(dir, w)
			fmt.Fprintf(os.Stderr, "✓ Authentication complete.\n✓ Logged in as %s\n", login)
			return
		}
		_ = os.Remove(answer)
		fail("failed to authenticate via web browser: The authorization request was denied. (access_denied)")
	}
}

// terminal says whether f is a terminal: a character device other than /dev/null.
func terminal(f *os.File) bool {
	st, err := f.Stat()
	if err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(st, null)
}

// setupGit is `gh auth setup-git --hostname github.com`: gh becomes git's only credential helper for github.com and its
// gists, in ~/.gitconfig.
func setupGit(me string, args []string) {
	if h := one(flags(args, "--hostname"), "--hostname"); me == "" || h != "github.com" {
		fail(fmt.Sprintf("You are not logged into the GitHub host %q. Run gh auth login -h %s to authenticate or provide `--force`", h, h))
	}
	gh, err := os.Executable()
	if err != nil {
		fail(err.Error())
	}
	for _, host := range []string{"https://github.com", "https://gist.github.com"} {
		key := "credential." + host + ".helper"
		for _, set := range [][]string{{"--replace-all", key, ""}, {"--add", key, "!" + gh + " auth git-credential"}} {
			if out, err := exec.Command("git", append([]string{"config", "--global"}, set...)...).CombinedOutput(); err != nil {
				fail(fmt.Sprintf("failed to set up git credential helper: %v %s", err, out))
			}
		}
	}
}

// configSet is `gh config set --host github.com git_protocol https`; the call is on record.
func configSet(args []string) {
	if strings.Join(args, " ") != "--host github.com git_protocol https" {
		fail("fake gh config set doesn't know " + strings.Join(args, " "))
	}
}

// userLogin is `gh api user --hostname github.com --jq .login`: the login alone.
func userLogin(me string, args []string) {
	if strings.Join(args, " ") != "--hostname github.com --jq .login" {
		fail("fake gh api user doesn't know " + strings.Join(args, " "))
	}
	if me == "" {
		fail("gh: not signed in")
	}
	fmt.Println(me)
}

func appendTo(dir, name, line string) {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err.Error())
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}
