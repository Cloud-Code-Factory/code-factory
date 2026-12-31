package machine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

// A Claude terminal, blank or triage, starts with Remote Control on under its window name, as a job's session does
// (sessions.Spec.Argv), on the model it is given; the flags come before "--", so a triage terminal's first prompt is still its prompt. A shell
// is just the machine's shell: on a worker its login shell there.
func TestTerminalArgv(t *testing.T) {
	name := "code-factory-claude-7079"
	for _, c := range []struct {
		kind    Kind
		plugins []string
		prompt  string
		shell   []string
		want    []string
	}{
		{Claude, nil, "", nil, []string{"claude", "-n", name, "--remote-control", name, "--model", "sonnet"}},
		{Claude, nil, "/triage 9", nil, []string{"claude", "-n", name, "--remote-control", name, "--model", "sonnet", "--", "/triage 9"}},
		{Claude, []string{"/p", "/q"}, "/code-review 9", nil, []string{"claude", "-n", name, "--remote-control", name, "--model", "sonnet", "--plugin-dir", "/p", "--plugin-dir", "/q", "--", "/code-review 9"}},
		{Shell, nil, "", []string{"/bin/zsh"}, []string{"/bin/zsh"}},
		{Shell, nil, "", terminalShell, []string{"/bin/sh", "-c", `exec "${SHELL:-/bin/sh}" -l`}},
	} {
		if got := terminalArgv("claude", c.shell, c.kind, name, "sonnet", c.plugins, c.prompt); !slices.Equal(got, c.want) {
			t.Errorf("kind %d (prompt %q): %q, want %q", c.kind, c.prompt, got, c.want)
		}
	}
}

// runs is every session the fake claude was started as on r, so far.
func runs(t *testing.T, r rig) []testharness.ClaudeCall {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.claude, "runs.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []testharness.ClaudeCall
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c testharness.ClaudeCall
		if json.Unmarshal([]byte(l), &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// windowCommand is the command the window named name started with on r's tmux; "" when there is no such window.
func windowCommand(t *testing.T, r rig, name string) string {
	t.Helper()
	out, err := r.tmux.Run(context.Background(), "list-windows", "-t", "=code-factory", "-F", "#{window_name} #{pane_start_command}")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(out, "\n") {
		if n, cmd, _ := strings.Cut(l, " "); n == name {
			return cmd
		}
	}
	return ""
}

// launchFiles is the launch files left in code-factory's own folder on r.
func launchFiles(t *testing.T, r rig) []string {
	t.Helper()
	f, err := r.machine.a.folders(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	own := f.Own
	if r.down != nil { // a worker: its folder, as this test reaches it
		own = filepath.Join(r.home, ".code-factory")
	}
	files, _ := filepath.Glob(filepath.Join(own, "launch", "*.json"))
	return files
}

// What the gate prepares launches a window: a blank Claude terminal opens in its worktree through code-factory's
// launcher, with the account's environment less the forbidden variables, a color terminal type and a UTF-8 locale; a
// shell opens in the checkout. No launch file is left once the window has read it.
func TestContractWhatTheGatePreparesLaunchesAWindow(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		start, err := r.machine.Begin(ctx, What{Kind: Claude, Repo: r.repo, Model: "sonnet"})
		if err != nil {
			t.Fatal(err)
		}
		defer start.Done()
		wt, err := start.Worktree(ctx, "term-ab12")
		if err != nil {
			t.Fatal(err)
		}
		opened, err := start.Open(ctx, Opening{Name: "widgets-claude-ab12", Dir: wt.Path, Terminal: "ab12cd"})
		if err != nil {
			t.Fatal(err)
		}
		if opened.Window.ID == "" {
			t.Errorf("no window: %+v", opened)
		}
		waitFor(t, "claude to start", func() bool { return len(runs(t, r)) == 1 })
		run := runs(t, r)[0]
		if d, _ := filepath.EvalSymlinks(run.Dir); d != wt.Path {
			t.Errorf("claude ran in %s, want %s", run.Dir, wt.Path)
		}
		if want := []string{"-n", "widgets-claude-ab12", "--remote-control", "widgets-claude-ab12", "--model", "sonnet",
			"--append-system-prompt", sessions.BuiltInInstructions}; !slices.Equal(run.Args, want) {
			t.Errorf("claude's arguments: %q, want %q", run.Args, want)
		}
		if v, ok := run.Env["ANTHROPIC_API_KEY"]; ok {
			t.Errorf("claude saw ANTHROPIC_API_KEY=%s", v)
		}
		if run.Env["COLORTERM"] == "" || run.Env["TERM"] == "" {
			t.Errorf("no color terminal type: TERM %q COLORTERM %q", run.Env["TERM"], run.Env["COLORTERM"])
		}
		locale := map[string]string{"darwin": "en_US.UTF-8", "linux": "C.UTF-8"}[runtime.GOOS]
		if got := run.Env["LANG"]; got == "" || got != locale {
			t.Errorf("LANG is %q, want %q", got, locale)
		}
		if cmd := windowCommand(t, r, "widgets-claude-ab12"); !strings.Contains(cmd, " launch ") {
			t.Errorf("the window's command isn't the launcher's: %q", cmd)
		}
		if f := launchFiles(t, r); len(f) != 0 {
			t.Errorf("launch files left: %q", f)
		}

		shell, err := r.machine.Begin(ctx, What{Kind: Shell, Repo: r.repo})
		if err != nil {
			t.Fatal(err)
		}
		defer shell.Done()
		checkout, err := shell.Checkout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := shell.Open(ctx, Opening{Name: "widgets-shell-ef34", Dir: checkout, Terminal: "ef34gh"}); err != nil {
			t.Fatal(err)
		}
		if cmd := windowCommand(t, r, "widgets-shell-ef34"); !strings.Contains(cmd, " launch ") {
			t.Errorf("the shell's window command isn't the launcher's: %q", cmd)
		}
	})
}

// A hook fired the adapter's way reaches the hook handler: on the Mac a job's Stop is posted to its hook URL with
// its token; on a worker it is appended to its spool there, which Collect brings back.
func TestContractAHookFiredTheAdaptersWayReachesTheHookHandler(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		start, err := r.machine.Begin(ctx, What{Kind: Job, Repo: r.repo})
		if err != nil {
			t.Fatal(err)
		}
		defer start.Done()
		wt, err := start.Worktree(ctx, "widgets-spec-3")
		if err != nil {
			t.Fatal(err)
		}
		o := Opening{Name: wt.Name, Dir: wt.Path, JobID: "job1", SessionID: "11111111-2222-4333-8444-555555555555",
			Prompt: "/code-factory:implement-spec 3", HookToken: "tok123"}
		opened, err := start.Open(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the session to start", func() bool { return len(runs(t, r)) == 1 })
		if _, err := r.tmux.Run(ctx, "send-keys", "-t", opened.Window.Pane, "!stop Built it.", "Enter"); err != nil {
			t.Fatal(err)
		}
		if r.hooks != nil {
			waitFor(t, "the Stop hook to be posted", func() bool {
				return slices.Contains(r.hooks(), "/hook/job1 Bearer tok123")
			})
			return
		}
		if opened.Spool == "" || !strings.HasPrefix(opened.PluginDir, r.home+"/.code-factory/plugin/") {
			t.Fatalf("opened %+v", opened)
		}
		waitFor(t, "the Stop hook to reach the spool", func() bool {
			c, err := r.machine.Collect(ctx, []Spool{{Path: opened.Spool}})
			return err == nil && len(c.Spools) == 1 && strings.Contains(string(c.Spools[0].Data), `"hook_event_name":"Stop"`)
		})
	})
}

// A window that fails to open leaves no launch file on either machine.
func TestContractAWindowThatFailsToOpenLeavesNoLaunchFile(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		start, err := r.machine.Begin(ctx, What{Kind: Claude, Repo: r.repo})
		if err != nil {
			t.Fatal(err)
		}
		defer start.Done()
		wt, err := start.Worktree(ctx, "term-ab12")
		if err != nil {
			t.Fatal(err)
		}
		r.breakWindows(true)
		defer r.breakWindows(false)
		if _, err := start.Open(ctx, Opening{Name: "widgets-claude-ab12", Dir: wt.Path, Terminal: "ab12cd"}); err == nil {
			t.Fatal("a window opened on a broken tmux")
		}
		if f := launchFiles(t, r); len(f) != 0 {
			t.Errorf("launch files left: %q", f)
		}
	})
}

// A capacity test keeps every start off the machine, and is kept off by one, however far it is: a job's or a terminal's.
func TestAMachineUnderTestTakesNoStart(t *testing.T) {
	for alias, c := range map[string]struct {
		r    func(*testing.T) rig
		says string
	}{
		"cf-test": {workerRig, "worker cf-test can't take it now: it is running a capacity test"},
		"":        {macRig, "the Mac can't take it now: it is running a capacity test"},
	} {
		r, ctx := c.r(t), context.Background()
		u := usesOf(t, &r)
		for _, kind := range []Kind{Job, Shell, Claude} {
			start, err := r.machine.Begin(ctx, What{Kind: kind, Repo: r.repo})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := u.Begin(alias, uses.CapacityTest); err == nil {
				t.Errorf("%q, kind %v: tested with a start under way", alias, kind)
			}
			start.Done()
			release, err := u.Begin(alias, uses.CapacityTest)
			if err != nil {
				t.Fatalf("%q, kind %v: not tested once it was done: %v", alias, kind, err)
			}
			if _, err := r.machine.Begin(ctx, What{Kind: kind, Repo: r.repo}); !errors.Is(err, ErrNotReady) || !strings.HasPrefix(err.Error(), c.says) {
				t.Errorf("%q, kind %v: a start on a machine under test: %v", alias, kind, err)
			}
			release()
		}
	}
}

// usesOf is what r's machine asks before a start, with no job or terminal open.
func usesOf(t *testing.T, r *rig) *uses.Uses {
	t.Helper()
	u := uses.New(func(string) []string { return nil }, nil)
	switch a := r.machine.a.(type) {
	case worker:
		a.uses = u
		r.machine.a = a
	case mac:
		a.uses = u
		r.machine.a = a
	}
	return u
}

// The gate on a worker is its readiness check: one that doesn't pass refuses the start as not ready, and one that
// can't be reached as such, with nothing made; once it is known down and not yet due another try, a Begin fails at
// once with no round trip. A job's start counts as under way from Begin until Done.
func TestTheGateOnAWorker(t *testing.T) {
	r := workerRig(t)
	ctx := context.Background()
	u := usesOf(t, &r)
	start, err := r.machine.Begin(ctx, What{Kind: Job, Repo: r.repo})
	if err != nil {
		t.Fatal(err)
	}
	if !u.Awake("cf-test") {
		t.Error("no start under way after Begin")
	}
	start.Done()
	start.Done()
	if u.Awake("cf-test") {
		t.Error("a start under way once done")
	}

	writeIn(t, filepath.Join(r.claude, "worker-auth.json"), `{"loggedIn": false}`)
	if _, err := r.machine.Begin(ctx, What{Kind: Job, Repo: r.repo}); !errors.Is(err, ErrNotReady) || !strings.Contains(err.Error(), "claude sign-in") {
		t.Errorf("a signed-out worker: %v", err)
	} else if name, why := Why(err); name != "worker cf-test" || why.On(name) != err.Error() || !strings.HasPrefix(why.On("cf-test"), "cf-test isn't ready") {
		t.Errorf("a signed-out worker is refused as %q: %q", name, why)
	}
	if start, err := r.machine.Begin(ctx, What{Kind: Shell, Repo: r.repo}); err != nil {
		t.Errorf("a shell needs no sign-in: %v", err)
	} else {
		start.Done()
	}
	if u.Awake("cf-test") {
		t.Error("a start under way after a refusal")
	}

	r.down(true)
	if _, err := r.machine.Begin(ctx, What{Kind: Shell, Repo: r.repo}); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a worker that can't be reached: %v", err)
	}
	before := r.trips()
	if _, err := r.machine.Begin(ctx, What{Kind: Shell, Repo: r.repo}); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a worker known down: %v", err)
	}
	if n := r.trips() - before; n != 0 {
		t.Errorf("a Begin on a worker known down took %d round trips", n)
	}
}

// The gate on the Mac: a job's account through the sign-in check, refused as such; a blank terminal with no sign-in
// check, refused only when the repo's folder is missing.
func TestTheGateOnTheMac(t *testing.T) {
	r := macRig(t)
	ctx := context.Background()
	writeIn(t, filepath.Join(r.claude, "auth.json"), `{"loggedIn": false}`)
	if _, err := r.machine.Begin(ctx, What{Kind: Job, Repo: r.repo}); !errors.Is(err, ErrSignInRefused) || !strings.HasPrefix(err.Error(), "sign-in check: ") {
		t.Errorf("a signed-out account's job: %v", err)
	}
	if _, err := r.machine.Begin(ctx, What{Kind: Claude, Repo: r.repo}); err != nil {
		t.Errorf("a blank Claude terminal: %v", err)
	}
	gone := r.repo
	gone.Folder = filepath.Join(t.TempDir(), "gone")
	if _, err := r.machine.Begin(ctx, What{Kind: Shell, Repo: gone}); !errors.Is(err, ErrNotReady) || !strings.Contains(err.Error(), "is missing or isn't a folder") {
		t.Errorf("a shell in a missing folder: %v", err)
	}
}

// A start given up here, as one is once its worker is removed, doesn't have the worker taken for one that can't be reached.
func TestAStartGivenUpSaysNothingOfItsWorker(t *testing.T) {
	r := workerRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.machine.Begin(ctx, What{Kind: Shell, Repo: r.repo}); err == nil {
		t.Fatal("it began")
	}
	if _, msg, down := r.reach.Down("cf-test"); down {
		t.Errorf("noted as down: %s", msg)
	}
}

// What a command to a worker removed since finds is nothing of its alias, which may be another worker's by then.
func TestAWorkerRemovedSinceIsNotNotedAsDown(t *testing.T) {
	r := workerRig(t)
	added := "1"
	u := uses.New(func(string) []string { return nil }, func(alias string) (config.Worker, bool) {
		return config.Worker{Alias: alias, Added: added}, added != ""
	})
	w := r.machine.a.(worker)
	ms := Machines{SSH: w.ssh, Reach: r.reach, Uses: u}
	r.down(true)
	run := func(m Machine) { _, _ = m.a.(worker).run(context.Background(), "true", nil) }
	old := ms.For("cf-test")
	added = ""
	run(old)
	run(ms.For("cf-test")) // asked for once it was gone, as to undo a start
	added = "2"
	run(old)
	if _, msg, down := r.reach.Down("cf-test"); down {
		t.Errorf("noted as down: %s", msg)
	}
	run(ms.For("cf-test"))
	if _, _, down := r.reach.Down("cf-test"); !down {
		t.Error("the new one isn't noted as down")
	}
}
