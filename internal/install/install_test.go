package install_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// rig is a Manager whose worker is this machine's /bin/sh with a home folder of the test's own: its plan's commands are
// harmless ones the test gives, never a real install.
type rig struct {
	*install.Manager
	home   string
	plan   *workers.InstallPlan
	checks chan string
}

func newRig(t *testing.T, commands ...string) *rig {
	t.Helper()
	r := &rig{home: t.TempDir(), plan: &workers.InstallPlan{ID: "p1"}, checks: make(chan string, 10)}
	r.plan.Commands = append(r.plan.Commands, workers.InstallCommand{Command: "touch ~/operators", ByOperator: true})
	for _, c := range commands {
		r.plan.Commands = append(r.plan.Commands, workers.InstallCommand{Command: c})
	}
	r.Manager = &install.Manager{
		Cmd: func(ctx context.Context, _, script string, _ bool) *exec.Cmd {
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script)
			cmd.Env = []string{"HOME=" + r.home, "PATH=" + os.Getenv("PATH")}
			return cmd
		},
		Plan:    func(context.Context, string, workers.InstallChoice) (*workers.InstallPlan, error) { return r.plan, nil },
		OnEnded: func(worker string) { r.checks <- worker },
	}
	t.Cleanup(r.Close)
	return r
}

func (r *rig) start(t *testing.T) {
	t.Helper()
	if _, err := r.Start("box", "p1", ""); err != nil {
		t.Fatal(err)
	}
}

// On is whether an install is under way on the worker.
func (r *rig) On(worker string) bool {
	st := r.State(worker)
	return st.Phase != "" && !ended(st)
}

func (r *rig) wait(t *testing.T, what string, ok func(workers.Install) bool) workers.Install {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		st := r.State("box")
		if ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: %+v", what, st)
		}
	}
}

func ended(st workers.Install) bool {
	return st.Phase == workers.InstallDone || st.Phase == workers.InstallFailed
}

func (r *rig) has(name string) bool {
	_, err := os.Stat(filepath.Join(r.home, name))
	return err == nil
}

func TestAnInstallRunsItsCommandsAndShowsTheirOutput(t *testing.T) {
	r := newRig(t, "printf '10%%\\r100%%\\n'; echo \"it's\" there >&2; pwd >~/ran-in", "cat; until [ -e ~/go ]; do sleep 0.05; done; touch ~/second")
	r.start(t)
	st := r.wait(t, "the second command", func(st workers.Install) bool { return st.Runs[1].State == workers.RunRunning })
	if st.Phase != workers.InstallRunning || st.Runs[0].State != workers.RunDone || st.Runs[0].Output != "100%\nit's there\n" || !r.On("box") {
		t.Errorf("while it runs: %+v", st)
	}
	// One at a time: a second start is the one under way.
	if again, err := r.Start("box", "another", ""); err != nil || again.Plan != "p1" {
		t.Errorf("a second start: %+v %v", again, err)
	}
	if err := os.WriteFile(filepath.Join(r.home, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if st = r.wait(t, "the end", ended); st.Phase != workers.InstallDone || st.Error != "" || r.On("box") {
		t.Errorf("at the end: %+v", st)
	}
	if len(r.checks) != 1 || !r.has("second") || r.has("operators") || r.has(workers.InstallDir) {
		t.Errorf("checks %d, second %v, the operator's command %v, its folder left %v", len(r.checks), r.has("second"), r.has("operators"), r.has(workers.InstallDir))
	}
	if b, _ := os.ReadFile(filepath.Join(r.home, "ran-in")); !strings.HasSuffix(strings.TrimSpace(string(b)), workers.InstallDir) {
		t.Errorf("it ran in %s", b)
	}
}

// A plan other than the one the machine needs now runs nothing.
func TestAnInstallRefusesAPlanTheMachineChangedUnder(t *testing.T) {
	r := newRig(t, "touch ~/ran")
	refuse := func(name, id string, want error) {
		t.Helper()
		if _, err := r.Start("box", id, ""); !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	refuse("another plan", "p0", install.ErrChanged)
	refuse("no plan", "", install.ErrChanged)
	refuse("a command for a plan", "touch ~/ran", install.ErrChanged)
	r.plan = nil
	refuse("nothing missing any more", "p1", install.ErrChanged)
	r.plan = &workers.InstallPlan{Commands: []workers.InstallCommand{{Command: "touch ~/ran", ByOperator: true}}}
	refuse("nothing left to run", "", install.ErrChanged)
	if st := r.State("box"); st.Phase != "" || r.has("ran") {
		t.Errorf("something ran: %+v", st)
	}
}

func TestAFailedInstallNamesItsCommandAndCanBeTriedAgain(t *testing.T) {
	r := newRig(t, "touch ~/first", "echo no space left; exit 255", "touch ~/third")
	r.start(t)
	st := r.wait(t, "the end", ended)
	if st.Phase != workers.InstallFailed || st.Error != "echo no space left; exit 255 failed (exit 1)" ||
		st.Runs[1].State != workers.RunFailed || st.Runs[1].Output != "no space left\n" || st.Runs[2].State != workers.RunWaiting || r.has("third") || len(r.checks) != 1 {
		t.Errorf("%+v, checks %d", st, len(r.checks))
	}
	r.plan = &workers.InstallPlan{ID: "p2", Commands: []workers.InstallCommand{{Command: "touch ~/third"}}}
	if _, err := r.Start("box", "p2", ""); err != nil {
		t.Fatal(err)
	}
	if st = r.wait(t, "the end", ended); st.Phase != workers.InstallDone || len(st.Runs) != 1 || !r.has("third") {
		t.Errorf("tried again: %+v", st)
	}
}

// A Sprite stopped at its spend limit is named as that though ssh warned first, as it may when it opens the connection. A
// command that ran and ended with the same words, and no others, is one that failed. The mark that it ran isn't shown.
func TestAnInstallOnAStoppedSpriteWhoseSSHWarnsFirst(t *testing.T) {
	const spent = "echo 'SSH exec failed: This Sprite reached its spend limit of $2.00, so it is stopped.' >&2; exit 1"
	const says = "echo 'a warning' >&2; " + spent
	r := newRig(t, "touch ~/ran")
	r.Cmd = func(ctx context.Context, _, _ string, _ bool) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sh", "-c", says)
	}
	r.start(t)
	if st := r.wait(t, "the end", ended); st.Error != "box is stopped at its spend limit. Fly says: This Sprite reached its spend limit of $2.00, so it is stopped." {
		t.Errorf("%+v", st)
	}
	r = newRig(t, "touch ~/ran")
	over := r.Cmd
	r.Cmd = func(ctx context.Context, worker, script string, tty bool) *exec.Cmd {
		if strings.Contains(script, "touch ~/ran") { // the folder was made: it stopped since
			return exec.CommandContext(ctx, "/bin/sh", "-c", says)
		}
		return over(ctx, worker, script, tty)
	}
	r.start(t)
	if st := r.wait(t, "the end", ended); !strings.HasPrefix(st.Error, "box is stopped at its spend limit.") {
		t.Errorf("stopped before the command: %+v", st)
	}
	r = newRig(t, spent)
	r.start(t)
	if st := r.wait(t, "the end", ended); st.Error != spent+" failed (exit 1)" || strings.Contains(fmt.Sprintf("%+v", st), "code-factory: the script runs") {
		t.Errorf("a command that ran: %+v", st)
	}
}

// The operator's own command of several lines is named by its tools when it fails: its first line may say nothing. What the
// check after an install still found missing is kept with it.
func TestAFailedOwnCommandIsNamedByItsTools(t *testing.T) {
	r := newRig(t)
	r.Missing = func(worker string) []string { return []string{worker + "-tool"} }
	r.plan.Commands = []workers.InstallCommand{{Tools: []string{"just", "jq"}, Own: []string{"acme/a"}, Command: "set -e\nexit 22"}}
	r.start(t)
	st := r.wait(t, "the end", ended)
	if st.Error != "your install command for just, jq failed (exit 22)" || !slices.Equal(st.Missing, []string{"box-tool"}) {
		t.Errorf("%+v", st)
	}
}

// Canceled, out of time or with its worker removed, an install's processes are gone, those that ignore a polite kill and
// those a command started included, and nothing after them runs.
func TestAnInstallEndedLeavesNothingRunning(t *testing.T) {
	const stubborn = `(trap '' TERM; echo $$ >~/pid; sleep 300 & echo $! >~/child; wait; while :; do sleep 1; done) & wait; sleep 300`
	for name, c := range map[string]struct {
		end  func(r *rig)
		want string
	}{
		"canceled":      {func(r *rig) { r.Cancel("box") }, "the install was canceled"},
		"out of time":   {func(*rig) {}, "the install took longer than 1.5s, so it was stopped"},
		"removed":       {func(r *rig) { r.EndOn("box") }, ""},
		"shutting down": {func(r *rig) { r.Close() }, "Code Factory shut down"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, stubborn, "touch ~/after")
			if name == "out of time" {
				r.Timeout = 1500 * time.Millisecond
			}
			r.start(t)
			r.wait(t, "its processes", func(workers.Install) bool { return r.has("child") && r.has("pid") })
			c.end(r)
			st := r.wait(t, "the end", func(st workers.Install) bool { return ended(st) || st.Phase == "" })
			if st.Error != c.want || r.has("after") {
				t.Errorf("%+v, after ran: %v", st, r.has("after"))
			}
			child, _ := os.ReadFile(filepath.Join(r.home, "child"))
			for deadline := time.Now().Add(10 * time.Second); exec.Command("kill", "-0", strings.TrimSpace(string(child))).Run() == nil; time.Sleep(50 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("a process it started still runs")
				}
			}
			if name == "shutting down" {
				if _, err := r.Start("box", "p1", ""); !errors.Is(err, install.ErrClosed) || len(r.checks) != 0 {
					t.Errorf("after Close: %v, checks %d", err, len(r.checks))
				}
			}
		})
	}
}

// The script works in shells with no setsid too, as on macOS, whose /bin/sh is bash.
func TestAnInstallsProcessesEndWithoutSetsid(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	r := newRig(t, "sleep 300 & echo $! >~/child; wait")
	r.Cmd = func(ctx context.Context, _, script string, _ bool) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bash, "--posix", "-c", strings.Replace(script, "command -v setsid", "false", 1))
		cmd.Env = []string{"HOME=" + r.home, "PATH=" + os.Getenv("PATH")}
		return cmd
	}
	r.start(t)
	r.wait(t, "its processes", func(workers.Install) bool { return r.has("child") })
	time.Sleep(50 * time.Millisecond)
	if st := r.Cancel("box"); st.Runs[0].State != workers.RunFailed {
		t.Errorf("canceled: %+v", st)
	}
	child, _ := os.ReadFile(filepath.Join(r.home, "child"))
	if exec.Command("kill", "-0", strings.TrimSpace(string(child))).Run() == nil {
		t.Error("a process it started still runs")
	}
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\nb\n":                      "a\nb\n",
		"#  1%\r## 50%\r### 100%\nnext": "### 100%\nnext",
		"## 50%\r":                      "## 50%",
		"\x1b[31mred\x1b[0m\a\ttab":     "red\ttab",
		"cut \xe2\x9c":                  "cut ",
	} {
		if got := install.Text([]byte(in)); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

// A command that reads the display token gets it on its standard input alone, asked for as it starts; what it prints of it
// isn't shown, and the plan and its commands never have it.
func TestASecretReachesACommandsInputOnly(t *testing.T) {
	r := newRig(t, "touch ~/before", `IFS= read -r s; printf '%s\n' "$s" >~/got; echo "it is $s"; ps -ww -o args= -p $$ >~/args; env >~/env`)
	r.plan.Commands[2].DisplayToken = true
	asked := make(chan bool, 1)
	r.Secret = func(string) (string, error) {
		asked <- r.has("before")
		return "s3cret", nil
	}
	r.start(t)
	st := r.wait(t, "the end", ended)
	if st.Phase != workers.InstallDone || !<-asked {
		t.Fatalf("%+v", st)
	}
	got, _ := os.ReadFile(filepath.Join(r.home, "got"))
	if string(got) != "s3cret\n" || st.Runs[1].Output != "it is (hidden)\n" {
		t.Errorf("the command read %q and shows %q", got, st.Runs[1].Output)
	}
	for _, f := range []string{"args", "env"} {
		if b, _ := os.ReadFile(filepath.Join(r.home, f)); len(b) == 0 || strings.Contains(string(b), "s3cret") {
			t.Errorf("the command's %s has it, or is empty: %q", f, b)
		}
	}
}

// OnStart is told before anything runs, and can refuse it; Wait returns once the run is wholly over.
func TestOnStartComesBeforeTheCommands(t *testing.T) {
	r := newRig(t, "touch ~/ran")
	refuse := errors.New("no")
	r.OnStart = func(string, workers.InstallChoice) error { return refuse }
	if _, err := r.Start("box", "p1", "set-up"); !errors.Is(err, refuse) || r.has("ran") || r.On("box") {
		t.Errorf("refused: %v, ran %v", err, r.has("ran"))
	}
	r.OnStart = func(_ string, choice workers.InstallChoice) error {
		if choice != "set-up" || r.has("ran") {
			t.Errorf("told of %q, ran %v", choice, r.has("ran"))
		}
		return nil
	}
	if _, err := r.Start("box", "p1", "set-up"); err != nil {
		t.Fatal(err)
	}
	if st := r.Wait(t.Context(), "box"); st.Phase != workers.InstallDone || st.Choice != "set-up" || len(r.checks) != 1 {
		t.Errorf("after Wait: %+v, checks %d", st, len(r.checks))
	}
}

// A run has the worker until it was checked again, and one that joins it asks for nothing. A start that failed gives it
// back, and one that can't have it leaves the last run's state as it was.
func TestAnInstallHasTheWorkerUntilItWasCheckedAgain(t *testing.T) {
	r := newRig(t, "touch ~/ran")
	var asked, given atomic.Int32
	r.Use = func(string) (func(), error) {
		asked.Add(1)
		given.Add(1)
		return func() { given.Add(-1) }, nil
	}
	r.OnEnded = func(string) {
		if _, err := r.Start("box", "p1", ""); err != nil || asked.Load() != 1 || given.Load() != 1 {
			t.Errorf("a start during the check: %v, asked %d times, given %d", err, asked.Load(), given.Load())
		}
	}
	r.start(t)
	r.wait(t, "the end", func(st workers.Install) bool {
		had := given.Load()
		if ended(st) && had != 0 {
			t.Error("it still has the worker once it is over")
		}
		return ended(st)
	})
	if _, err := r.Start("box", "another", ""); !errors.Is(err, install.ErrChanged) || asked.Load() != 2 || given.Load() != 0 {
		t.Errorf("a start that failed: %v, asked %d times, given %d", err, asked.Load(), given.Load())
	}
	no := errors.New("in the way")
	r.Use = func(string) (func(), error) { return nil, no }
	if _, err := r.Start("box", "p1", ""); !errors.Is(err, no) || r.State("box").Phase != workers.InstallDone {
		t.Errorf("a worker it can't have: %v, %+v", err, r.State("box"))
	}
}
