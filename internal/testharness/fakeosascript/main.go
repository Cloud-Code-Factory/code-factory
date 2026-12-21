// Command fakeosascript stands in for macOS's `osascript` in tests. A notification appends its arguments, as a JSON
// array, to $FAKE_OSASCRIPT_DIR/osascript.jsonl, so a test sees every notification the server sent. A folder picker
// (a script with `choose folder`) appends its arguments to picker.jsonl instead and answers as picker.json says
// (testharness.FolderPick).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func main() {
	dir := os.Getenv("FAKE_OSASCRIPT_DIR")
	if dir == "" {
		os.Exit(1)
	}
	picker := slices.ContainsFunc(os.Args[1:], func(a string) bool { return strings.Contains(a, "choose folder") })
	log := "osascript.jsonl"
	if picker {
		log = "picker.jsonl"
	}
	b, _ := json.Marshal(os.Args[1:])
	f, err := os.OpenFile(filepath.Join(dir, log), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(1)
	}
	_, _ = f.Write(append(b, '\n'))
	f.Close()
	if picker {
		choose(dir)
	}
}

func choose(dir string) {
	var p struct {
		Folder string `json:"folder"`
		Cancel bool   `json:"cancel"`
		Fail   string `json:"fail"`
		Hold   bool   `json:"hold"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, "picker.json")); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	if p.Hold {
		_ = os.WriteFile(filepath.Join(dir, "picker-open"), nil, 0o600)
		for {
			if _, err := os.Stat(filepath.Join(dir, "picker-release")); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	switch {
	case p.Cancel:
		fmt.Fprintln(os.Stderr, "0:1: execution error: User canceled. (-128)")
		os.Exit(1)
	case p.Fail != "":
		fmt.Fprintln(os.Stderr, "0:1: execution error: "+p.Fail+" (-1743)")
		os.Exit(1)
	}
	fmt.Println(strings.TrimSuffix(p.Folder, "/") + "/")
}
