package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// launched runs RunLaunch on a launch file for l and returns the environment the command would be exec'd with.
func launched(t *testing.T, l Launch) []string {
	t.Helper()
	t.Chdir(t.TempDir()) // RunLaunch changes folder: t.Chdir puts it back
	l.Dir = t.TempDir()
	file := filepath.Join(t.TempDir(), "launch.json")
	b, _ := json.Marshal(l)
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	old := execve
	execve = func(_ string, _, env []string) error { got = env; return nil }
	t.Cleanup(func() { execve = old })
	if err := RunLaunch(file); err != nil {
		t.Fatal(err)
	}
	return got
}

// Opened from Finder, the app has no TERM or COLORTERM: a job's claude and a blank terminal's shell or claude, which
// all go through the launcher, still get a color terminal.
func TestLaunchFillsInAColorTerminal(t *testing.T) {
	for _, argv := range [][]string{
		{"/bin/claude", "--session-id", "x"}, // a job's claude
		{"/bin/zsh", "-l"},                   // a blank terminal's shell
		{"/bin/claude"},                      // a blank terminal's claude
	} {
		env := launched(t, Launch{Argv: argv, Env: CleanEnv([]string{"PATH=/bin", "HOME=/h"}, "/cfg")})
		for _, want := range []string{"TERM=xterm-256color", "COLORTERM=truecolor", "PATH=/bin", "HOME=/h", "CLAUDE_CONFIG_DIR=/cfg"} {
			if !slices.Contains(env, want) {
				t.Errorf("%v: env %v has no %s", argv, env, want)
			}
		}
	}
}

// Empty counts as missing.
func TestLaunchFillsInEmptyTerminalVariables(t *testing.T) {
	env := launched(t, Launch{Argv: []string{"/bin/claude"}, Env: []string{"TERM=", "COLORTERM="}})
	if !slices.Contains(env, "TERM=xterm-256color") || !slices.Contains(env, "COLORTERM=truecolor") ||
		slices.Contains(env, "TERM=") || slices.Contains(env, "COLORTERM=") {
		t.Errorf("env %v", env)
	}
}

// Run from a terminal, code-factory's own TERM and COLORTERM are kept as they are.
func TestLaunchKeepsTheTerminalVariablesItHas(t *testing.T) {
	env := launched(t, Launch{Argv: []string{"/bin/claude"}, Env: []string{"TERM=foo", "COLORTERM=24bit", "LANG=de_DE.UTF-8"}})
	if !slices.Equal(env, []string{"TERM=foo", "COLORTERM=24bit", "LANG=de_DE.UTF-8"}) {
		t.Errorf("env %v, want TERM=foo COLORTERM=24bit LANG=de_DE.UTF-8 untouched", env)
	}
}

// localeOf is env's locale variables, in order.
func localeOf(env []string) []string {
	var out []string
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); k == "LC_ALL" || k == "LC_CTYPE" || k == "LANG" {
			out = append(out, kv)
		}
	}
	return out
}

// Opened from Finder, the app has no locale either: everything the launcher starts gets this machine's UTF-8 one.
func TestLaunchFillsInAUTF8Locale(t *testing.T) {
	want := []string{"LANG=" + utf8Locale(runtime.GOOS)}
	for _, argv := range [][]string{
		{"/bin/claude", "--session-id", "x"}, // a job's claude
		{"/bin/zsh", "-l"},                   // a blank terminal's shell
		{"/bin/claude"},                      // a blank terminal's claude
	} {
		env := launched(t, Launch{Argv: argv, Env: CleanEnv([]string{"PATH=/bin", "HOME=/h"}, "/cfg")})
		if got := localeOf(env); !slices.Equal(got, want) {
			t.Errorf("%v: locale %q, want %q", argv, got, want)
		}
	}
}

// The locale is filled in only when none of its variables has a value (empty counts as missing); otherwise they are
// all passed on as they are, UTF-8 or not.
func TestTerminalEnvLocale(t *testing.T) {
	for _, c := range []struct {
		goos      string
		env, want []string
	}{
		{"darwin", nil, []string{"LANG=en_US.UTF-8"}},
		{"linux", nil, []string{"LANG=C.UTF-8"}},
		{"darwin", []string{"LC_ALL=", "LANG=", "LC_CTYPE="}, []string{"LANG=en_US.UTF-8"}},
		{"linux", []string{"LANG="}, []string{"LANG=C.UTF-8"}},
		{"darwin", []string{"LANG=C"}, []string{"LANG=C"}},
		{"linux", []string{"LC_CTYPE=UTF-8"}, []string{"LC_CTYPE=UTF-8"}},
		{"darwin", []string{"LANG=", "LC_ALL=POSIX"}, []string{"LANG=", "LC_ALL=POSIX"}},
	} {
		if got := localeOf(terminalEnv(c.env, c.goos)); !slices.Equal(got, c.want) {
			t.Errorf("%s, %q: locale %q, want %q", c.goos, c.env, got, c.want)
		}
	}
}

// launchedArgv runs RunLaunch on a launch file with l's JSON and returns the command line it would exec.
func launchedArgv(t *testing.T, l any) (argv []string) {
	t.Helper()
	t.Chdir(t.TempDir())
	file := filepath.Join(t.TempDir(), "launch.json")
	b, _ := json.Marshal(l)
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	old := execve
	execve = func(_ string, a, _ []string) error { argv = a; return nil }
	t.Cleanup(func() { execve = old })
	if err := RunLaunch(file); err != nil {
		t.Fatal(err)
	}
	return argv
}

var (
	jobArgv = []string{"/bin/claude", "--session-id", "s1", "--settings", "{}", "--", "/code-factory:implement-issue 3"}
	// jobArgvLaunched is jobArgv as the launcher runs it: the built-in instructions before the "--" that ends the flags.
	jobArgvLaunched = slices.Concat(jobArgv[:len(jobArgv)-2], []string{"--append-system-prompt", BuiltInInstructions}, jobArgv[len(jobArgv)-2:])
)

// Every Claude session gets the built-in instructions: before the "--" when there is one, at the end when there
// isn't, with the rest of the command line as it was.
func TestLaunchGivesEveryClaudeTheBuiltInInstructions(t *testing.T) {
	blankArgv := []string{"/bin/claude", "-n", "x", "--model", "opus"}
	for name, c := range map[string]struct{ argv, want []string }{
		"job":            {jobArgv, jobArgvLaunched},
		"blank terminal": {blankArgv, slices.Concat(blankArgv, []string{"--append-system-prompt", BuiltInInstructions})},
	} {
		if argv := launchedArgv(t, Launch{Dir: t.TempDir(), Argv: c.argv, Claude: true}); !slices.Equal(argv, c.want) {
			t.Errorf("%s: argv %q, want %q", name, argv, c.want)
		}
	}
}

// A launch file an older version wrote may carry homeInstructions, which asked for ~/.claude/CLAUDE.md: the job still
// launches, with the built-in instructions only.
func TestLaunchIgnoresAnOlderVersionsHomeInstructions(t *testing.T) {
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("MAIN"), 0o600); err != nil {
		t.Fatal(err)
	}
	argv := launchedArgv(t, map[string]any{"dir": t.TempDir(), "argv": jobArgv, "env": []string{"HOME=" + home}, "claude": true,
		"homeInstructions": true})
	if !slices.Equal(argv, jobArgvLaunched) {
		t.Errorf("argv %q, want %q", argv, jobArgvLaunched)
	}
}

// A shell's command line is as it was.
func TestLaunchLeavesAShellsCommandLine(t *testing.T) {
	shell := []string{"/bin/sh", "-c", `exec "${SHELL:-/bin/sh}" -l`}
	if argv := launchedArgv(t, Launch{Dir: t.TempDir(), Argv: shell}); !slices.Equal(argv, shell) {
		t.Errorf("argv %q", argv)
	}
}
