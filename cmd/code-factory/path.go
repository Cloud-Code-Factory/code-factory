package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// pathMark brackets the PATH a login shell prints, so what its startup files print besides is left out.
const pathMark = "__code_factory_path__"

// loginPath is the PATH an interactive login shell sets up: the one tmux, gh and claude are found on in a terminal.
func loginPath(shell string) (string, error) {
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '`+pathMark+`%s`+pathMark+`' "$PATH"`)
	// Something the startup files leave running in the background can hold the output open after the shell is
	// gone: stop waiting for it soon after, rather than never.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) { // the shell itself finished: its PATH is in out
		return "", err
	}
	return markedPath(string(out))
}

// markedPath is the PATH between the marks in a shell's output.
func markedPath(out string) (string, error) {
	_, rest, ok := strings.Cut(out, pathMark)
	if !ok {
		return "", errors.New("the shell printed no PATH")
	}
	p, _, ok := strings.Cut(rest, pathMark)
	if !ok || p == "" {
		return "", errors.New("the shell printed no PATH")
	}
	return p, nil
}

// withDefaults is path with Homebrew's and the system's folders added at the end, where it hasn't got them.
func withDefaults(path string) string {
	dirs := filepath.SplitList(path)
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"} {
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}
