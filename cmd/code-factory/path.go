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

// nvmMark brackets its NVM_DIR the same way.
const nvmMark = "__code_factory_nvm_dir__"

// loginEnv is the PATH an interactive login shell sets up, the one tmux, gh and claude are found on in a terminal, and
// its NVM_DIR, the folder nvm's Nodes are in ("" when it sets none, or one that isn't a folder's full path).
func loginEnv(shell string) (path, nvmDir string, err error) {
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '`+pathMark+`%s`+pathMark+nvmMark+`%s`+nvmMark+`' "$PATH" "$NVM_DIR"`)
	// Something the startup files leave running in the background can hold the output open after the shell is
	// gone: stop waiting for it soon after, rather than never.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) { // the shell itself finished: its PATH is in out
		return "", "", err
	}
	if path, err = marked(string(out), pathMark); err != nil {
		return "", "", err
	}
	if nvmDir, _ = marked(string(out), nvmMark); !filepath.IsAbs(nvmDir) {
		nvmDir = ""
	}
	return path, nvmDir, nil
}

// marked is what stands between two of mark in a shell's output.
func marked(out, mark string) (string, error) {
	_, rest, ok := strings.Cut(out, mark)
	if !ok {
		return "", errors.New("the shell printed no PATH")
	}
	p, _, ok := strings.Cut(rest, mark)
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
