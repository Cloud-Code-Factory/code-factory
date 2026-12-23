package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	env := launched(t, Launch{Argv: []string{"/bin/claude"}, Env: []string{"TERM=foo", "COLORTERM=24bit"}})
	if !slices.Equal(env, []string{"TERM=foo", "COLORTERM=24bit"}) {
		t.Errorf("env %v, want TERM=foo COLORTERM=24bit untouched", env)
	}
}

// launchedArgv runs RunLaunch on l and returns the command line it would exec and what it wrote to stderr.
func launchedArgv(t *testing.T, l Launch) (argv []string, stderr string) {
	t.Helper()
	t.Chdir(t.TempDir())
	l.Dir = t.TempDir()
	file := filepath.Join(t.TempDir(), "launch.json")
	b, _ := json.Marshal(l)
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	old, oldErr := execve, launchErr
	var buf strings.Builder
	execve = func(_ string, a, _ []string) error { argv = a; return nil }
	launchErr = &buf
	t.Cleanup(func() { execve, launchErr = old, oldErr })
	if err := RunLaunch(file); err != nil {
		t.Fatal(err)
	}
	return argv, buf.String()
}

// writeHome writes files (by path under home) and returns home.
func writeHome(t *testing.T, files map[string]string) string {
	t.Helper()
	home := t.TempDir()
	for name, body := range files {
		f := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

var jobArgv = []string{"/bin/claude", "--session-id", "s1", "--settings", "{}", "--", "/code-factory:implement-issue 3"}

// With HomeInstructions, the job's claude gets ~/.claude/CLAUDE.md, then each ~/.claude/rules/*.md in name order, in
// one --append-system-prompt, after the built-in instructions, before the "--" that ends the flags. Other files in rules/ aren't read.
func TestLaunchAppendsTheHomeClaudeMdAndRules(t *testing.T) {
	home := writeHome(t, map[string]string{
		".claude/CLAUDE.md":       "MAIN @~/other.md",
		".claude/rules/b.md":      "RULE B",
		".claude/rules/a.md":      "RULE A",
		".claude/rules/notes.txt": "NOT A RULE",
	})
	argv, _ := launchedArgv(t, Launch{Argv: jobArgv, Env: []string{"HOME=" + home}, Claude: true, HomeInstructions: true})
	i := slices.Index(argv, "--append-system-prompt")
	if i < 0 || i+2 >= len(argv) || argv[i+2] != "--" || !slices.Equal(argv[len(argv)-2:], jobArgv[len(jobArgv)-2:]) {
		t.Fatalf("argv %q", argv)
	}
	text := argv[i+1]
	if !strings.HasPrefix(text, BuiltInInstructions) {
		t.Errorf("appended %q, want the built-in instructions first", text)
	}
	main, a, b := strings.Index(text, "MAIN @~/other.md"), strings.Index(text, "RULE A"), strings.Index(text, "RULE B")
	if main < 0 || a < main || b < a || strings.Contains(text, "NOT A RULE") {
		t.Errorf("appended %q, want CLAUDE.md, rules/a.md, rules/b.md in order", text)
	}
	if !slices.Equal(slices.Delete(slices.Clone(argv), i, i+2), jobArgv) {
		t.Errorf("argv %q: the rest changed", argv)
	}
}

// On a worker the files are the worker's own: read under its HOME, not the Mac's.
func TestLaunchOnAWorkerReadsTheWorkersHome(t *testing.T) {
	home := writeHome(t, map[string]string{".claude/rules/only.md": "WORKER RULE"})
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	argv, _ := launchedArgv(t, Launch{Argv: jobArgv, OwnEnv: true, Claude: true, HomeInstructions: true})
	if i := slices.Index(argv, "--append-system-prompt"); i < 0 || !strings.Contains(argv[i+1], "WORKER RULE") {
		t.Errorf("argv %q", argv)
	}
}

// Every Claude session gets the built-in instructions, whether or not the home files are asked for or exist: before
// the "--" when there is one, at the end when there isn't, with the rest of the command line as it was.
func TestLaunchGivesEveryClaudeTheBuiltInInstructions(t *testing.T) {
	empty := t.TempDir()
	full := writeHome(t, map[string]string{".claude/CLAUDE.md": "MAIN"})
	blankArgv := []string{"/bin/claude", "-n", "x", "--model", "opus"}
	flag := []string{"--append-system-prompt", BuiltInInstructions}
	job := slices.Concat(jobArgv[:len(jobArgv)-2], flag, jobArgv[len(jobArgv)-2:])
	for name, c := range map[string]struct {
		l    Launch
		want []string
	}{
		"no home files":  {Launch{Argv: jobArgv, Env: []string{"HOME=" + empty}, Claude: true, HomeInstructions: true}, job},
		"no HOME":        {Launch{Argv: jobArgv, Claude: true, HomeInstructions: true}, job},
		"switch off":     {Launch{Argv: jobArgv, Env: []string{"HOME=" + full}, Claude: true}, job},
		"blank terminal": {Launch{Argv: blankArgv, Env: []string{"HOME=" + full}, Claude: true}, slices.Concat(blankArgv, flag)},
	} {
		if argv, stderr := launchedArgv(t, c.l); !slices.Equal(argv, c.want) || stderr != "" {
			t.Errorf("%s: argv %q, want %q; stderr %q", name, argv, c.want, stderr)
		}
	}
}

// A launch file written by a version from before Launch.Claude, read by an updated launcher: its home files still load.
func TestLaunchReadsAnOlderVersionsJob(t *testing.T) {
	home := writeHome(t, map[string]string{".claude/CLAUDE.md": "MAIN"})
	argv, _ := launchedArgv(t, Launch{Argv: jobArgv, Env: []string{"HOME=" + home}, HomeInstructions: true})
	if i := slices.Index(argv, "--append-system-prompt"); i < 0 || !strings.HasPrefix(argv[i+1], BuiltInInstructions) || !strings.Contains(argv[i+1], "MAIN") {
		t.Errorf("argv %q", argv)
	}
}

// A shell's command line is as it was.
func TestLaunchLeavesAShellsCommandLine(t *testing.T) {
	home := writeHome(t, map[string]string{".claude/CLAUDE.md": "MAIN"})
	shell := []string{"/bin/sh", "-c", `exec "${SHELL:-/bin/sh}" -l`}
	if argv, stderr := launchedArgv(t, Launch{Argv: shell, Env: []string{"HOME=" + home}}); !slices.Equal(argv, shell) || stderr != "" {
		t.Errorf("argv %q, stderr %q", argv, stderr)
	}
}

// Home files past the size limit are left out and said; the built-in instructions stay, and with home files right up
// to the limit the one argument still fits Linux's 128 KiB.
func TestLaunchKeepsTheBuiltInInstructionsPastTheSizeLimit(t *testing.T) {
	const linuxArgLimit = 128 << 10
	for name, c := range map[string]struct {
		size   int
		loaded bool
	}{
		"just under": {maxHomeInstructions - 200, true},
		"over":       {maxHomeInstructions + 1, false},
	} {
		home := writeHome(t, map[string]string{".claude/CLAUDE.md": strings.Repeat("x", c.size)})
		argv, stderr := launchedArgv(t, Launch{Argv: jobArgv, Env: []string{"HOME=" + home}, Claude: true, HomeInstructions: true})
		text := argv[slices.Index(argv, "--append-system-prompt")+1]
		if !strings.HasPrefix(text, BuiltInInstructions) || len(text) >= linuxArgLimit {
			t.Errorf("%s: %d bytes starting %.80q", name, len(text), text)
		}
		if strings.Contains(text, "xxx") != c.loaded || strings.Contains(stderr, "left out") == c.loaded {
			t.Errorf("%s: loaded should be %v; stderr %q", name, c.loaded, stderr)
		}
	}
}

// A file that can't be read is left out and said on stderr; the job still starts with the others.
func TestLaunchSkipsAnUnreadableFile(t *testing.T) {
	home := writeHome(t, map[string]string{".claude/rules/ok.md": "RULE OK"})
	if err := os.Mkdir(filepath.Join(home, ".claude", "CLAUDE.md"), 0o700); err != nil { // a folder can't be read as a file
		t.Fatal(err)
	}
	argv, stderr := launchedArgv(t, Launch{Argv: jobArgv, Env: []string{"HOME=" + home}, Claude: true, HomeInstructions: true})
	if i := slices.Index(argv, "--append-system-prompt"); i < 0 || !strings.HasPrefix(argv[i+1], BuiltInInstructions) || !strings.Contains(argv[i+1], "RULE OK") {
		t.Errorf("argv %q", argv)
	}
	if !strings.Contains(stderr, "CLAUDE.md") {
		t.Errorf("stderr %q doesn't name CLAUDE.md", stderr)
	}
}
