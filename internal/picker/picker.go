// Package picker shows the macOS folder picker for the console, which can't learn a chosen folder's path itself: a
// browser gives a page only the names of what was picked.
package picker

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// Cancelled is the error when the operator cancels the picker.
var Cancelled = errors.New("the folder picker was cancelled")

// Kind is which folder the picker is for. Each kind has its own fixed prompt, and says whether hidden folders show.
type Kind string

const (
	Repo   Kind = "repo"   // a repo's Folder
	Config Kind = "config" // an account's Claude config folder, usually a hidden dotfolder such as ~/.claude-work
)

// FolderChooser asks the operator for a folder of a kind, starting at start ("" for the default location), and
// returns its path. Tests put a fake osascript first on PATH.
type FolderChooser interface {
	ChooseFolder(ctx context.Context, kind Kind, start string) (string, error)
}

// options are each kind's fixed `choose folder` options: its prompt, and for a config folder hidden folders too.
// Nothing from a request goes into them.
var options = map[Kind]string{
	Repo:   `with prompt "Choose the repo's folder"`,
	Config: `with prompt "Choose the account's Claude config folder" with invisibles`,
}

// script is the picker for kind: brought to the front, opened at the folder in argv when there is one. The folder
// goes in as an argument, never into the script's text. A kind with no options is an error.
func script(kind Kind) ([]string, error) {
	opts, ok := options[kind]
	if !ok {
		return nil, errors.New("no folder picker of kind " + string(kind))
	}
	return []string{
		"on run argv",
		"activate",
		"if (count of argv) > 0 then",
		"set f to choose folder " + opts + " default location (POSIX file (item 1 of argv))",
		"else",
		"set f to choose folder " + opts,
		"end if",
		"return POSIX path of f",
		"end run",
	}, nil
}

// OSAScript chooses through macOS's osascript (Bin, "osascript" on PATH by default). It runs until the operator
// answers or ctx ends (the browser went away), which kills it.
type OSAScript struct{ Bin string }

func (o OSAScript) ChooseFolder(ctx context.Context, kind Kind, start string) (string, error) {
	bin := o.Bin
	if bin == "" {
		bin = "osascript"
	}
	lines, err := script(kind)
	if err != nil {
		return "", err
	}
	var args []string
	for _, line := range lines {
		args = append(args, "-e", line)
	}
	if start != "" {
		args = append(args, start)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if strings.Contains(msg, "(-128)") {
			return "", Cancelled
		}
		if msg == "" {
			return "", err
		}
		return "", errors.New(msg)
	}
	folder := strings.TrimSpace(string(out))
	if len(folder) > 1 {
		folder = strings.TrimSuffix(folder, "/")
	}
	return folder, nil
}
