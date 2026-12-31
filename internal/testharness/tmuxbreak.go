package testharness

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tmuxWrapper is the breakable tmux (Options.BreakableTmux), given the folder of breaks and the real tmux. The folder
// has a file for each broken tmux command, or one named any for every call, saying how it breaks: fail, hang, or late
// and the seconds. A call breaks when one of its words is that command, so a sequence of commands does too. A hanging
// call goes on, late, once its file is gone; nothing it leaves behind outlasts the folder.
//
// The server's kept connection (tmux -C) goes through it line by line, a call on each, and those break the same way: one
// that fails is answered here, in place of tmux, and one that hangs is dropped once the server has closed the connection.
// It ends when the real tmux does. The lines that ask for the end of a call's answers (code-factory-end-) go with the call before them.
//
// Each call, made either way, is first noted, as its words, in the file beside the folder named as it is with .calls after
// it. The fake worker's tmux (Options.FakeWorker) comes this way too, and is neither broken nor noted.
const tmuxWrapper = `#!/bin/sh
breaks=%[1]s
[ -n "$FAKE_ON_WORKER" ] && exec %[2]s "$@"
control=
for a in "$@"; do [ "$a" = -C ] && control=1; done
# broken WORDS: notes a call of these words, waits as the breaks say for it, and fails when it is to fail.
broken() {
	printf '%%s\n' "$1" >>"$breaks.calls"
	for f in "$breaks"/*; do
		[ -e "$f" ] || continue
		case " $1 " in *" ${f##*/} "*) ;; *) [ "${f##*/}" = any ] || continue ;; esac
		read -r how secs <"$f" || continue
		case $how in
		fail) return 1 ;;
		hang) while [ -e "$f" ] && kill -0 $$ 2>/dev/null; do sleep 0.05 </dev/null >/dev/null 2>&1; done ;;
		late) sleep "$secs" </dev/null >/dev/null 2>&1 ;;
		esac
	done
}
if ! broken "$*"; then
	echo 'tmux broken by the test' >&2
	exit 1
fi
[ -n "$control" ] || exec %[2]s "$@"
exec 3>&1
while IFS= read -r line; do
	case $line in *code-factory-end-*) ;; *)
		if ! broken "$line"; then
			printf '%%%%begin 0 0 1\ntmux broken by the test\n%%%%error 0 0 1\n' >&3
			continue
		fi
		kill -0 $$ 2>/dev/null || exit
	esac
	printf '%%s\n' "$line"
done 2>/dev/null | { %[2]s "$@"; kill $$; }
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
// carried out, unless the server gave up on it first.
func (s *Server) HangTmux(commands ...string) {
	s.t.Helper()
	s.breakTmux("hang", commands)
}

// DelayTmux makes the server's tmux wait before it carries out each of these commands, or any, and answers.
func (s *Server) DelayTmux(by time.Duration, commands ...string) {
	s.t.Helper()
	s.breakTmux(fmt.Sprintf("late %.3f", by.Seconds()), commands)
}

// CutTmux closes the server's kept connection to tmux, once there is one, as a tmux that ends it would.
func (s *Server) CutTmux() {
	s.t.Helper()
	client := s.TmuxConnection()
	if _, err := s.Tmux.Run(context.Background(), "detach-client", "-t", client); err != nil {
		s.t.Fatal(err)
	}
}

// TmuxConnection waits for the server to have its kept connection to tmux open, and returns its client's name.
func (s *Server) TmuxConnection() string {
	s.t.Helper()
	name := ""
	s.WaitFor("the kept tmux connection", func() bool {
		names := s.tmuxConnections()
		if len(names) != 1 { // two while a closed one is still going
			return false
		}
		name = names[0]
		return true
	})
	return name
}

func (s *Server) tmuxConnections() []string {
	out, _ := s.Tmux.Run(context.Background(), "list-clients", "-F", "#{client_control_mode} #{client_name}")
	var names []string
	for _, l := range strings.Split(out, "\n") {
		if name, ok := strings.CutPrefix(l, "1 "); ok {
			names = append(names, name)
		}
	}
	return names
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

// TmuxCalls is every call the server has made to the Mac's tmux so far, over its kept connection or not, as lines of a
// call's words, without the quotes the connection has some in (Options.BreakableTmux).
func (s *Server) TmuxCalls() []string {
	s.t.Helper()
	if s.tmuxBreaks == "" {
		s.t.Fatal("TmuxCalls needs Options.BreakableTmux")
	}
	b, err := os.ReadFile(s.tmuxBreaks + ".calls")
	if err != nil && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), `"`, ""), "\n"), "\n")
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
