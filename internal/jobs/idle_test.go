package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"

	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// The idle time counts from the first check that saw the job idle, not from its last change of status, and starts
// again after a check that saw it busy, once its status changed, or once what the session shows (its screen, its
// transcript's size: the mark) changed.
func TestIdleClock(t *testing.T) {
	var c idleClock
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	j := state.Job{ID: "a", Status: state.Working, Since: t0.Add(-time.Hour)}
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	for _, step := range []struct {
		what string
		j    state.Job
		idle bool
		mark string
		now  time.Time
		want time.Duration
	}{
		{"first idle check, after an hour's work", j, true, "m", at(0), 0},
		{"idle again", j, true, "m", at(1), time.Second},
		{"idle still", j, true, "m", at(2), 2 * time.Second},
		{"busy in between", j, false, "m", at(3), 0},
		{"idle after busy", j, true, "m", at(4), 0},
		{"idle again after busy", j, true, "m", at(5), time.Second},
		{"a hook moved it", state.Job{ID: "a", Status: state.Working, Since: at(5)}, true, "m", at(6), 0},
		{"idle since the hook", state.Job{ID: "a", Status: state.Working, Since: at(5)}, true, "m", at(8), 2 * time.Second},
		{"its screen changed", state.Job{ID: "a", Status: state.Working, Since: at(5)}, true, "n", at(9), 0},
		{"unchanged since", state.Job{ID: "a", Status: state.Working, Since: at(5)}, true, "n", at(11), 2 * time.Second},
		{"another job", state.Job{ID: "b", Status: state.Working, Since: t0}, true, "m", at(12), 0},
	} {
		if got := c.idleFor(step.j, step.idle, step.mark, step.now, 0, 0); got != step.want {
			t.Errorf("%s: idle for %v, want %v", step.what, got, step.want)
		}
	}
	c.forget("a")
	if got := c.idleFor(state.Job{ID: "a", Status: state.Working, Since: at(5)}, true, "n", at(13), 0, 0); got != 0 {
		t.Errorf("after forget: idle for %v", got)
	}
}

// With the checks far apart, as on a slow Mac, each adds no more than one at the usual pace would: a job idle on the
// first two of them hasn't been idle for the grace yet.
func TestIdleClockWithTheChecksFarApart(t *testing.T) {
	var c idleClock
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	j := state.Job{ID: "a", Status: state.Working}
	for _, step := range []struct{ at, want int }{{0, 0}, {30, 2}, {60, 4}, {61, 5}, {91, 7}} {
		got := c.idleFor(j, true, "m", t0.Add(time.Duration(step.at)*time.Second), time.Hour, 2*time.Second)
		if want := time.Duration(step.want) * time.Second; got != want {
			t.Errorf("after %d seconds: idle for %v, want %v", step.at, got, want)
		}
	}
}

// A job whose last Stop said background tasks still ran (Background) waits backgroundGrace times the grace on an
// idle screen before the screen check ends its turn; one without waits the grace.
func TestLostStopWaitsLongerWithBackgroundTasks(t *testing.T) {
	for _, bg := range []bool{false, true} {
		store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		j := state.Job{ID: "j1", Name: "widgets-1", Status: state.Working, Pane: "%1", Background: bg,
			Since: time.Now().Add(-time.Hour)}
		if err := store.Put(j); err != nil {
			t.Fatal(err)
		}
		m := &Manager{Store: store, Cfg: &config.Config{}}
		const grace = time.Millisecond
		ended := func() bool { return m.lostStop(context.Background(), j, true, "> ", grace, 0) }
		ended() // the first idle check
		time.Sleep(5 * grace)
		if got := ended(); got == bg {
			t.Errorf("background %v: ended after 5 graces %v", bg, got)
		}
		if bg {
			time.Sleep(backgroundGrace * grace)
			if !ended() {
				t.Error("background: not ended after backgroundGrace graces")
			}
		}
		// The flow moves an ended turn on by itself (here to stalled: no repo in the config); let it finish writing
		// the state file before the folder goes.
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if got, _ := store.Job(j.ID); got.Status == state.Stalled {
				break
			}
		}
		if got, _ := store.Job(j.ID); got.Status != state.Stalled || got.Background {
			t.Errorf("background %v: after the turn ended: status %q, background %v", bg, got.Status, got.Background)
		}
	}
}

// A session with no transcript yet hasn't submitted its first prompt, so it has had no turn to end: the screen check
// never ends its turn, however long its screen reads idle (Claude Code still starting, its first-run setup).
// Once its transcript exists, an idle screen past the grace ends the turn as before.
func TestLostStopWaitsForTheFirstTranscript(t *testing.T) {
	dir := t.TempDir()
	store, err := state.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(dir, "claude-work")
	j := state.Job{ID: "j1", Name: "widgets-1", Status: state.Working, Pane: "%1", Account: "work",
		Worktree: filepath.Join(dir, "widgets-1"), SessionID: "s1", Since: time.Now().Add(-time.Hour)}
	if err := store.Put(j); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Store: store, Cfg: &config.Config{Accounts: []config.Account{{Name: "work", ConfigDir: cfgDir}}}}
	const grace = time.Millisecond
	ended := func() bool { return m.lostStop(context.Background(), j, true, "> ", grace, 0) }
	ended()
	time.Sleep(5 * grace)
	if ended() {
		t.Fatal("ended a turn with no transcript")
	}
	if got, _ := store.Job(j.ID); got.Status != state.Working {
		t.Fatalf("status %q with no transcript", got.Status)
	}
	// Where Claude Code keeps it: projects/, the worktree's path with everything but letters and digits made "-".
	tr := filepath.Join(cfgDir, "projects", strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, j.Worktree), j.SessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(tr), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tr, []byte(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ended() // the mark changed: the clock starts again
	time.Sleep(5 * grace)
	if !ended() {
		t.Fatal("not ended once its transcript exists")
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if got, _ := store.Job(j.ID); got.Status == state.Stalled {
			break
		}
	}
}

// Past the grace the time counts as it passes: a wait of many graces isn't stretched by checks that have thinned out.
func TestIdleTimePastTheGraceIsntLimited(t *testing.T) {
	c := &idleClock{}
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	j := state.Job{ID: "a", Status: state.Working, Since: t0}
	for i, want := range []int{0, 2, 4, 6, 36, 66} {
		now := t0.Add(time.Duration(i) * 30 * time.Second)
		if got := c.idleFor(j, true, "m", now, 6*time.Second, 2*time.Second); got != time.Duration(want)*time.Second {
			t.Errorf("check %d: %v, want %ds", i, got, want)
		}
	}
}
