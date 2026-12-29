package testharness

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// tmuxWrapper is the breakable tmux (Options.BreakableTmux), given the folder of breaks and the real tmux. The folder
// has a file for each broken tmux command, or one named any for every call, saying how it breaks: fail, hang, or late
// and the seconds. A call breaks when one of its words is that command, so a sequence of commands does too. A hanging
// call goes on, late, once its file is gone; nothing it leaves behind outlasts the folder.
const tmuxWrapper = `#!/bin/sh
breaks=%s
for f in "$breaks"/*; do
	[ -e "$f" ] || continue
	hit=
	[ "${f##*/}" = any ] && hit=1
	for a in "$@"; do [ "$a" = "${f##*/}" ] && hit=1; done
	[ -n "$hit" ] || continue
	read -r how secs <"$f" || continue
	case $how in
	fail) echo 'tmux broken by the test' >&2; exit 1 ;;
	hang) while [ -e "$f" ]; do sleep 0.05 </dev/null >/dev/null 2>&1; done ;;
	late) sleep "$secs" </dev/null >/dev/null 2>&1 ;;
	esac
done
exec %s "$@"
`

// breakableTmux writes a tmux in the folder bin that breaks as the folder breaks says.
func breakableTmux(t *testing.T, bin, breaks string) {
	t.Helper()
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{bin, breaks} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	script := fmt.Sprintf(tmuxWrapper, "'"+breaks+"'", "'"+real+"'")
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

// FailTmux makes the server's tmux fail each of these tmux commands (such as list-windows) from now on, or every call
// with none named. As for HangTmux and DelayTmux, the server must have been started with Options.BreakableTmux, it lasts
// until MendTmux, and the test's own tmux (Server.Tmux) goes on working.
func (s *Server) FailTmux(commands ...string) {
	s.t.Helper()
	s.breakTmux("fail", commands)
}

// HangTmux makes the server's tmux give no answer to these commands, or to any: one still waiting at MendTmux is then
// carried out.
func (s *Server) HangTmux(commands ...string) {
	s.t.Helper()
	s.breakTmux("hang", commands)
}

// DelayTmux makes the server's tmux wait before it carries out each of these commands, or any, and answers.
func (s *Server) DelayTmux(by time.Duration, commands ...string) {
	s.t.Helper()
	s.breakTmux(fmt.Sprintf("late %.3f", by.Seconds()), commands)
}

// MendTmux undoes FailTmux, HangTmux and DelayTmux.
func (s *Server) MendTmux() {
	s.t.Helper()
	files, err := filepath.Glob(filepath.Join(s.tmuxBreaks, "*"))
	if err != nil || s.tmuxBreaks == "" {
		s.t.Fatal("MendTmux needs Options.BreakableTmux: ", err)
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s *Server) breakTmux(how string, commands []string) {
	s.t.Helper()
	if s.tmuxBreaks == "" {
		s.t.Fatal("breaking tmux needs Options.BreakableTmux")
	}
	if len(commands) == 0 {
		commands = []string{"any"}
	}
	for _, c := range commands {
		// Moved into place whole: a call never reads half of it.
		part := s.tmuxBreaks + "." + c
		if err := os.WriteFile(part, []byte(how+"\n"), 0o600); err != nil {
			s.t.Fatal(err)
		}
		if err := os.Rename(part, filepath.Join(s.tmuxBreaks, c)); err != nil {
			s.t.Fatal(err)
		}
	}
}
