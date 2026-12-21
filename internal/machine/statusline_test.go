package machine

import (
	"os"
	"path/filepath"
	"testing"
)

// The script a status line command runs is the first word that, with a leading ~/ or $HOME/ expanded, is a file here
// outside the system's folders, so not an interpreter such as /bin/sh; the word is found where it is in the command, quotes and all, so only it is replaced.
func TestScriptToken(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(home, ".claude", "x.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho hi\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(home, ".local", "bin", "node") // an interpreter in the home folder: a binary, not the script
	if err := os.MkdirAll(filepath.Dir(node), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(node, []byte("\x7fELF\x02\x01\x01\x00\x00"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ cmd, word string }{
		{"~/.local/bin/node ~/.claude/x.sh", "~/.claude/x.sh"},
		{"~/.local/bin/node", ""},
		{"~/.claude/x.sh", "~/.claude/x.sh"},
		{"bash ~/.claude/x.sh --flag", "~/.claude/x.sh"},
		{`"$HOME/.claude/x.sh"`, `"$HOME/.claude/x.sh"`},
		{`sh ${HOME}/.claude/x.sh|cat`, `${HOME}/.claude/x.sh`},
		{"python3 " + script + " a", script},
		{"/bin/sh ~/.claude/x.sh", "~/.claude/x.sh"},
		{"/usr/bin/env bash ~/.claude/x.sh", "~/.claude/x.sh"},
		{"/bin/sh", ""},
		{"'" + script + "'", "'" + script + "'"},
		{"echo hi", ""},
		{"~/.claude/missing.sh", ""},
		{"~/.claude", ""},
		{"$OTHER/.claude/x.sh", ""},
		{"'~/.claude/x.sh'", ""},
	} {
		start, end, file := scriptToken(c.cmd, home)
		if c.word == "" {
			if file != "" {
				t.Errorf("%q: names %q, want none", c.cmd, file)
			}
			continue
		}
		if file != script || c.cmd[start:end] != c.word {
			t.Errorf("%q: %q (%q), want %q (%q)", c.cmd, c.cmd[start:end], file, c.word, script)
		}
	}
}
