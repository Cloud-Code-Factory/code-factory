package workers_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

func sq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// hard are texts whose quotes and backslashes a worker's SSH side or login shell may read otherwise than sh does.
var hard = []string{"can't", `a\`, `'`, `\'`, `it's a "path" \`, `\\`, `\047 %s \n`, "two\nlines\\\nthree", "wow! !!", "é ✻", "$HOME `id` $(id)", "\ttab", ""}

// Whatever quotes and backslashes a script has, and however often it is quoted, a Fly Sprite's SSH side (the fake ssh
// refuses a command as it does) lets it through as it is, with its input. Not in parallel with other
// tests, as testharness.FakeSSH sets the environment: its texts are, with each other.
func TestAnyScriptGetsThrough(t *testing.T) {
	bin, _ := testharness.FakeSSH(t)
	s := workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")}
	var wg sync.WaitGroup
	for _, text := range hard {
		wg.Go(func() {
			script := "printf '%s|' " + sq(text) + ` "$#"; cat`
			for quoted := range 4 {
				out, err := s.RunWith(context.Background(), "box", script, strings.NewReader("input"))
				if want := text + "|0|input"; err != nil || string(out) != want {
					t.Errorf("%q quoted %d times more: %q %v, want %q", text, quoted, out, err, want)
				}
				script = "/bin/sh -c " + sq(script)
			}
		})
	}
	wg.Wait()
}

// The fake ssh refuses what Fly was seen to refuse (#368), and no more.
func TestTheFakeSSHRefusesACommandAsFlyDoes(t *testing.T) {
	bin, _ := testharness.FakeSSH(t)
	for _, c := range []struct {
		cmd string
		ok  bool
	}{
		{`echo 'a\'`, false},
		{`echo 'a\' 'b\'`, true},
		{"/bin/sh -c " + sq(`echo "can't"`), true},
		{"/bin/sh -c " + sq("/bin/sh -c "+sq(`echo "can't"`)), false},
	} {
		out, err := exec.Command(bin, "box", c.cmd).CombinedOutput()
		if (err == nil) != c.ok || !c.ok && string(out) != "SSH exec failed: invalid_command\n" {
			t.Errorf("%s: %q %v, want it run: %v", c.cmd, out, err, c.ok)
		}
	}
}

// A worker's login shell reads the command before sh does, and may be any.
func TestAScriptRunsUnderAnyLoginShell(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"sh", "bash", "dash", "zsh", "fish", "csh", "tcsh"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skip("no " + shell + " here")
			}
			bin := filepath.Join(t.TempDir(), "ssh")
			if err := writeScript(bin, []byte("#!/bin/sh\nwhile [ \"$1\" != -- ]; do shift; done\nshift 2\nexec "+sq(path)+" -c \"$*\"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			s := workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")}
			for _, text := range hard {
				out, err := s.RunWith(context.Background(), "box", "printf '%s|' "+sq(text)+"\ncat", strings.NewReader("input"))
				if want := text + "|input"; err != nil || string(out) != want {
					t.Errorf("%q: %q %v, want %q", text, out, err, want)
				}
			}
		})
	}
}

// A sign-in command for a folder with a quote or a backslash in its name gets through too.
func TestASignInCommandGetsThroughWhateverItsFolder(t *testing.T) {
	bin, home := testharness.FakeSSH(t)
	claude := filepath.Join(home, `it's \`)
	if err := writeScript(claude, []byte("#!/bin/sh\nprintf '%s|' \"$CLAUDE_CONFIG_DIR\" \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{`/srv/a\`, `/srv/it's`} {
		line := "ssh() { " + sq(bin) + ` "$@"; }` + "\n" + workers.SignInCommand("box", claude, dir)
		out, err := exec.Command("/bin/sh", "-c", line).CombinedOutput()
		if want := dir + "|auth|login|"; err != nil || string(out) != want {
			t.Errorf("%s: %q %v, want %q", dir, out, err, want)
		}
	}
}

// What is typed into a worker's terminal fits in one argument on Linux (128 KiB), were it all apostrophes, the longest.
func TestTypedTextFitsAWorkersCommandLine(t *testing.T) {
	t.Parallel()
	s := workers.SSH{Bin: "true", ControlDir: filepath.Join(t.TempDir(), "ctl")}
	longest, typed := 0, 0
	tm := tmux.Tmux{Bin: "tmux", Over: func(ctx context.Context, script string, tty bool) *exec.Cmd {
		cmd := s.Cmd(ctx, "box", script, tty)
		longest = max(longest, len(cmd.Args[len(cmd.Args)-1]))
		typed++
		return cmd
	}}
	if err := tm.Type(context.Background(), "%1", []byte(strings.Repeat("'", 32<<10))); err != nil {
		t.Fatal(err)
	}
	if typed < 2 || longest >= 128<<10 {
		t.Errorf("%d commands, the longest %d bytes", typed, longest)
	}
}
