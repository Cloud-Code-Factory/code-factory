package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// firstRun is claude opened with no arguments on an account that hasn't finished its first-run setup: the theme picker,
// which any line typed answers, finishing the setup, and then the folder-trust check, where it stays. `!exit` leaves
// either. It records its pid in first-run-pids.txt, and with the file first-run-stubborn ignores a hang-up and a
// polite kill.
func firstRun(dir string) {
	if _, err := os.Stat(filepath.Join(dir, "first-run-stubborn")); err == nil {
		signal.Ignore(syscall.SIGHUP, syscall.SIGTERM)
	}
	appendLine(filepath.Join(dir, "first-run-pids.txt"), strconv.Itoa(os.Getpid()))
	fmt.Print("Welcome to Claude Code\n\nChoose the text style that looks best with your terminal\n\n❯ 1. Dark mode\n  2. Light mode\n")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "!exit" {
			return
		}
		finishSetup()
		fmt.Print("Do you trust the files in this folder?\n")
	}
	if _, err := os.Stat(filepath.Join(dir, "first-run-stubborn")); err == nil {
		time.Sleep(10 * time.Minute)
	}
}

// onboarded says whether this account's first-run setup is finished.
func onboarded() bool {
	var f struct {
		HasCompletedOnboarding bool `json:"hasCompletedOnboarding"`
	}
	b, err := os.ReadFile(claudeJSON())
	return err == nil && json.Unmarshal(b, &f) == nil && f.HasCompletedOnboarding
}
