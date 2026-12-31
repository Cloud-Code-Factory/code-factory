package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// A spool's lines are handled in order, and the read stops at one whose handling failed, so it is handled again at
// the next read rather than lost. A part line at the end waits for the rest; a line that isn't a hook is skipped.
func TestASpoolIsReadOnlyPastTheLinesHandled(t *testing.T) {
	out := []byte(`{"hook_event_name":"Stop"}` + "\nnot json\n" + `{"hook_event_name":"Notification"}` + "\n" +
		`{"hook_event_name":"Stop"}` + "\n" + `{"hook_ev`)
	var seen []string
	fail := 2
	n := handleSpool(out, func(ev HookEvent) error {
		seen = append(seen, ev.Event)
		if len(seen) == fail {
			return errors.New("the worker went away")
		}
		return nil
	})
	if want := len(`{"hook_event_name":"Stop"}` + "\nnot json\n"); n != want {
		t.Errorf("read %d bytes, want %d: up to the line that failed", n, want)
	}
	if len(seen) != 2 {
		t.Errorf("handled %q: the read goes on past a failure", seen)
	}

	seen, fail = nil, 0
	if n, want := handleSpool(out, func(ev HookEvent) error { seen = append(seen, ev.Event); return nil }), len(out)-len(`{"hook_ev`); n != want {
		t.Errorf("read %d bytes, want %d: every whole line", n, want)
	}
	if len(seen) != 3 {
		t.Errorf("handled %q", seen)
	}
}

// spoolJob is a Manager reaching the fake worker cf-test with the test harness's fake ssh, with a working job there
// whose spool is empty. Each hook the spool reader handles moves the job to Needs you, waiting on the hook's
// message: the messages it returns are the hooks handled, in order.
func spoolJob(t *testing.T) (m *Manager, j state.Job, spool, home string, handled func() []string) {
	t.Helper()
	bin, home := testharness.FakeSSH(t)
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []string
	m = &Manager{Store: store, Cfg: &config.Config{Workers: []config.Worker{{Alias: "cf-test"}}}, Reach: &workers.Reach{},
		Workers:  &workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")},
		OnChange: func(_, after state.Job) { mu.Lock(); seen = append(seen, after.Waiting); mu.Unlock() }}
	spool = filepath.Join(home, ".code-factory", "spool", "j1.jsonl")
	if err := os.MkdirAll(filepath.Dir(spool), 0o700); err != nil {
		t.Fatal(err)
	}
	j = state.Job{ID: "j1", Name: "widgets-3", Status: state.Working, Worker: "cf-test", Spool: spool, Hooked: true,
		Started: time.Now(), Since: time.Now()}
	if err := store.Put(j); err != nil {
		t.Fatal(err)
	}
	return m, j, spool, home, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(seen) }
}

// hookLine is a spool line: a permission prompt waiting on msg, padded with pad bytes of a field no hook reads.
func hookLine(msg string, pad int) string {
	return fmt.Sprintf(`{"hook_event_name":"Notification","notification_type":"permission_prompt","message":%q,"pad":%q}`,
		msg, strings.Repeat("x", pad)) + "\n"
}

func appendSpool(t *testing.T, spool, s string) {
	t.Helper()
	f, err := os.OpenFile(spool, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func spoolRead(t *testing.T, m *Manager) int64 {
	t.Helper()
	j, _ := m.Store.Job("j1")
	return j.SpoolRead
}

// A spool that grew past one part while its worker couldn't be reached is caught up with over several passes, a part
// at a time, in order: every hook handled once.
func TestASpoolLargerThanAPartIsCaughtUpOverSeveralPasses(t *testing.T) {
	ctx := context.Background()
	m, _, spool, home, handled := spoolJob(t)
	down := filepath.Join(home, "..", "down")
	if err := os.WriteFile(down, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var want []string
	var all strings.Builder
	for i := range 2600 { // about 2.6 MiB
		want = append(want, fmt.Sprintf("hook %d", i))
		all.WriteString(hookLine(want[i], 950))
	}
	appendSpool(t, spool, all.String())
	m.ReadSpools(ctx)
	if _, _, isDown := m.Reach.Down("cf-test"); !isDown || len(handled()) != 0 {
		t.Fatalf("while the worker was away: down %v, handled %d", isDown, len(handled()))
	}
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	for !m.Reach.Due("cf-test") {
		time.Sleep(50 * time.Millisecond)
	}
	passes := 0
	for len(handled()) < len(want) && passes < 10 {
		before := spoolRead(t, m)
		m.ReadSpools(ctx)
		passes++
		if got := spoolRead(t, m) - before; got <= 0 || got > 1<<20 {
			t.Fatalf("pass %d read %d bytes: want some, at most a part (1 MiB)", passes, got)
		}
	}
	if passes < 3 {
		t.Errorf("caught up in %d passes: want a part at a time", passes)
	}
	if got := handled(); !slices.Equal(got, want) {
		t.Fatalf("handled %d hooks, want %d, each once in order", len(got), len(want))
	}
	if got, size := spoolRead(t, m), int64(all.Len()); got != size {
		t.Errorf("read %d of the spool's %d bytes", got, size)
	}
}

// A line longer than one part is skipped with a warning naming the job, and the hooks after it are handled.
func TestASpoolLineLongerThanAPartIsSkipped(t *testing.T) {
	ctx := context.Background()
	var log bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	m, j, spool, _, handled := spoolJob(t)
	appendSpool(t, spool, hookLine("before", 0)+hookLine("huge", 5<<19)+hookLine("after", 0)+hookLine("last", 0))
	for range 6 {
		m.ReadSpools(ctx)
	}
	if got := handled(); !slices.Equal(got, []string{"before", "after", "last"}) {
		t.Errorf("handled %q: want the oversized line skipped and the hooks after it handled", got)
	}
	if !strings.Contains(log.String(), j.Name) || !strings.Contains(log.String(), "longer than") {
		t.Errorf("no warning naming the job: %s", log.String())
	}
	if n := strings.Count(log.String(), "longer than"); n != 1 {
		t.Errorf("warned %d times about one line", n)
	}
}

// Every live job's spool on a worker is read in one round trip for that worker, however many jobs it has, and each
// job's hooks are handled once and in order.
func TestTwoJobsOnOneWorkerAreReadInOneRoundTrip(t *testing.T) {
	ctx := context.Background()
	m, _, spool, home, handled := spoolJob(t)
	spool2 := filepath.Join(filepath.Dir(spool), "j2.jsonl")
	j2 := state.Job{ID: "j2", Name: "widgets-4", Status: state.Working, Worker: "cf-test", Spool: spool2, Hooked: true,
		Started: time.Now(), Since: time.Now()}
	if err := m.Store.Put(j2); err != nil {
		t.Fatal(err)
	}
	appendSpool(t, spool, hookLine("one 1", 0)+hookLine("one 2", 0))
	appendSpool(t, spool2, hookLine("two 1", 0)+hookLine("two 2", 0))
	trips := func() int {
		b, _ := os.ReadFile(filepath.Join(home, "..", "ssh.log"))
		return strings.Count(string(b), " sh 'PATH=")
	}
	before := trips()
	m.ReadSpools(ctx)
	if n := trips() - before; n != 1 {
		t.Errorf("two jobs' spools took %d round trips, want 1", n)
	}
	var one, two []string
	for _, h := range handled() {
		if strings.HasPrefix(h, "one") {
			one = append(one, h)
		} else {
			two = append(two, h)
		}
	}
	if !slices.Equal(one, []string{"one 1", "one 2"}) || !slices.Equal(two, []string{"two 1", "two 2"}) {
		t.Errorf("handled %q: want each job's hooks once, in order", handled())
	}
	m.ReadSpools(ctx)
	if n := len(handled()); n != 4 {
		t.Errorf("after a second pass, %d hooks handled: want each once", n)
	}
}

// A worker's usage comes in on the spools' round trip, by one rule: taken in through the status line's merge when it
// is the newer reading and the account is signed in there as on the Mac, and left out, logged once, when it is
// signed in there to another login.
func TestAWorkersUsageIsTakenInByOneRule(t *testing.T) {
	ctx := context.Background()
	var log bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	m, _, _, home, _ := spoolJob(t)
	m.Dir = t.TempDir()
	differs := ""
	m.Readiness = func(string) (workers.Readiness, bool) {
		return workers.Readiness{Accounts: []workers.AccountCheck{{Name: "", SignedIn: true, Differs: differs}}}, true
	}
	usage := func(dir string, pct, at int) {
		writeUsage(t, filepath.Join(dir, "usage", "default.json"),
			fmt.Sprintf(`{"windows":{"five_hour":{"used_percentage":%d,"resets_at":%d}},"at":%d}`, pct, time.Now().Add(time.Hour).Unix(), at))
	}
	here := func() string { b, _ := os.ReadFile(filepath.Join(m.Dir, "usage", "default.json")); return string(b) }
	usage(m.Dir, 10, 100)
	usage(filepath.Join(home, ".code-factory"), 85, 200)
	m.ReadSpools(ctx)
	if !strings.Contains(here(), "85") {
		t.Errorf("the worker's newer reading wasn't taken in: %s", here())
	}
	usage(m.Dir, 20, 300)
	m.ReadSpools(ctx)
	if !strings.Contains(here(), "20") {
		t.Errorf("an older reading on the worker undid a newer one here: %s", here())
	}
	differs = "someone@else"
	usage(filepath.Join(home, ".code-factory"), 71, 400)
	m.ReadSpools(ctx)
	m.ReadSpools(ctx)
	if !strings.Contains(here(), "20") {
		t.Errorf("another login's usage was taken in: %s", here())
	}
	if n := strings.Count(log.String(), "leaving out a worker's usage"); n != 1 {
		t.Errorf("logged leaving it out %d times, want once: %s", n, log.String())
	}
}

// A worker whose clock is fast has its usage left out, logged once, until its readings are from now again.
func TestAWorkersUsageFromLaterThanNowIsLeftOutAndLoggedOnce(t *testing.T) {
	var log bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	m, _, _, home, _ := spoolJob(t)
	m.Dir = t.TempDir()
	m.Readiness = func(string) (workers.Readiness, bool) {
		return workers.Readiness{Accounts: []workers.AccountCheck{{SignedIn: true}}}, true
	}
	reading := func(at time.Time) {
		writeUsage(t, filepath.Join(home, ".code-factory", "usage", "default.json"),
			fmt.Sprintf(`{"windows":{"five_hour":{"used_percentage":85,"resets_at":%d}},"at":%d}`, time.Now().Add(5*time.Hour).Unix(), at.Unix()))
	}
	here := filepath.Join(m.Dir, "usage", "default.json")
	reading(time.Now().Add(time.Hour))
	m.ReadSpools(context.Background())
	m.ReadSpools(context.Background())
	if _, err := os.Stat(here); err == nil {
		t.Error("a reading from later than now was taken in")
	}
	if n := strings.Count(log.String(), "leaving out a worker's usage"); n != 1 || !strings.Contains(log.String(), "clock") {
		t.Errorf("logged %d times, want once with why: %s", n, log.String())
	}
	reading(time.Now())
	m.ReadSpools(context.Background())
	if _, err := os.Stat(here); err != nil {
		t.Error("a reading from now wasn't taken in")
	}
}

func writeUsage(t *testing.T, p, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// With many live jobs on a worker, a collect's parts are shrunk to share its budget (machine.Collect), but a hook line
// shorter than a full part (machine.SpoolPart) is still read whole on a following pass: only one longer than that is
// skipped.
func TestAHookLineShorterThanAPartIsReadWithManyJobsOnAWorker(t *testing.T) {
	ctx := context.Background()
	var log bytes.Buffer
	defer slog.SetDefault(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	m, _, spool, _, handled := spoolJob(t)
	for i := 2; i <= 8; i++ {
		other := state.Job{ID: fmt.Sprintf("j%d", i), Name: fmt.Sprintf("widgets-%d", i+2), Status: state.Working,
			Worker: "cf-test", Spool: filepath.Join(filepath.Dir(spool), fmt.Sprintf("j%d.jsonl", i)), Hooked: true,
			Started: time.Now(), Since: time.Now()}
		if err := m.Store.Put(other); err != nil {
			t.Fatal(err)
		}
		appendSpool(t, other.Spool, hookLine(fmt.Sprintf("other %d", i), 0))
	}
	appendSpool(t, spool, hookLine("big", 900<<10)+hookLine("after", 0))
	for range 4 {
		m.ReadSpools(ctx)
	}
	var mine []string
	for _, h := range handled() {
		if !strings.HasPrefix(h, "other") {
			mine = append(mine, h)
		}
	}
	if !slices.Equal(mine, []string{"big", "after"}) {
		t.Errorf("handled %q: want the 900 KB hook read whole, then the one after it", mine)
	}
	if n := len(handled()) - len(mine); n != 7 {
		t.Errorf("handled %d of the other jobs' 7 hooks", n)
	}
	if strings.Contains(log.String(), "longer than") {
		t.Errorf("a line shorter than a part was skipped: %s", log.String())
	}
}

// A worker whose tmux server answers without a pid (it couldn't be told) ends the restart check's wait on it: its
// jobs aren't failed for a server that is unreadable rather than gone, and the screen check takes them from then,
// rather than skip them for good.
func TestTheRestartChecksWaitOnAWorkerEndsWhenItsTmuxCantBeRead(t *testing.T) {
	m, _, _, _, _ := spoolJob(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\necho 'tmux: lost its socket' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	m.Workers.Path = dir + ":" + workers.DefaultPath
	m.recoverLater("cf-test", "j1")
	m.ReadSpools(context.Background())
	if m.recoveringOnReach("cf-test") {
		t.Error("the screen check still skips the worker's jobs")
	}
	if j, _ := m.Store.Job("j1"); j.Status != state.Working || j.ServerLost {
		t.Errorf("job %s (server lost %v): want it left working", j.Status, j.ServerLost)
	}
}

// The restart check's wait on a worker ends too once no job it left there runs, though the worker isn't asked any more.
func TestTheRestartChecksWaitOnAWorkerEndsWithItsJobs(t *testing.T) {
	m, j, _, _, _ := spoolJob(t)
	m.recoverLater("cf-test", "j1")
	j.Status = state.Stopped
	if err := m.Store.Put(j); err != nil {
		t.Fatal(err)
	}
	m.ReadSpools(context.Background())
	if m.recoveringOnReach("cf-test") {
		t.Error("the restart check still waits on a worker with none of its jobs left")
	}
}

// What the spool pass keeps by job or worker goes once nothing needs it, rather than for the life of the process: the
// full part asked for a job no longer live, and the windows noted ended on a worker no longer asked.
func TestTheSpoolPassForgetsWhatNoJobNeeds(t *testing.T) {
	m, _, _, _, _ := spoolJob(t)
	m.wholeParts = map[string]bool{"ended-job": true}
	m.forgetWorkerWindow("idle-worker", "@3")
	m.ReadSpools(context.Background())
	m.wholeMu.Lock()
	if len(m.wholeParts) != 0 {
		t.Errorf("full parts kept: %v", m.wholeParts)
	}
	m.wholeMu.Unlock()
	m.serversMu.Lock()
	defer m.serversMu.Unlock()
	if len(m.endedWindows) != 0 {
		t.Errorf("ended windows kept: %v", m.endedWindows)
	}
}

// Hooks written while a worker refuses SSH sessions are each handled once, in order, once it takes them again. Meanwhile
// it is asked less and less often, and nothing of its job or terminals changes; then it is read at the usual pace.
func TestARefusingWorkerIsBackedOffAndCaughtUpWith(t *testing.T) {
	m, j, spool, home, handled := spoolJob(t)
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool { x.Pane, x.Window = "%1", "@1"; return true }); err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[string]string{"t1": state.TermClaude, "t2": state.TermShell} {
		if err := m.Store.PutTerminal(state.Terminal{ID: id, Repo: "o/r", Kind: kind, Name: id, Worker: "cf-test", Window: "@2", Pane: "%2"}); err != nil {
			t.Fatal(err)
		}
	}
	refuse := filepath.Join(home, "..", "refuse")
	if err := os.WriteFile(refuse, []byte("SSH session rejected: rate_limited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := func(f string) int {
		b, _ := os.ReadFile(filepath.Join(home, "..", f))
		return strings.Count(string(b), "refused\n")
	}
	ctx, cancel := context.WithCancel(context.Background())
	var loop sync.WaitGroup
	defer loop.Wait()
	defer cancel()
	loop.Go(func() { m.WatchWorkers(ctx, 20*time.Millisecond) })
	for i := range 5 {
		appendSpool(t, spool, hookLine(fmt.Sprintf("hook %d", i), 0))
		time.Sleep(500 * time.Millisecond)
	}
	// Tried at once, a second later, and 2 seconds after that: not 50 times a second.
	if n := lines("refused.log"); n < 1 || n > 3 {
		t.Errorf("%d sessions refused in 2.5 s, want 1 to 3", n)
	}
	if now, _ := m.Store.Job(j.ID); now.Status != state.Working || len(handled()) != 0 {
		t.Errorf("the job moved while its worker refused sessions: %+v", now)
	}
	if n := len(m.LastTerminals()); n != 2 {
		t.Errorf("%d terminals listed, want both", n)
	}
	if _, msg, down := m.Reach.Down("cf-test"); !down || !strings.Contains(msg, "rate_limited") {
		t.Errorf("down %v: %q", down, msg)
	}
	// The terminals, which have no windows there, go once it answers.
	if err := os.Remove(refuse); err != nil {
		t.Fatal(err)
	}
	want := []string{"hook 0", "hook 1", "hook 2", "hook 3", "hook 4"}
	for end := time.Now().Add(6 * time.Second); len(handled()) < len(want) && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	appendSpool(t, spool, hookLine("later", 0)) // at the usual pace again, not after the 8 seconds its next wait would have been
	for end := time.Now().Add(2500 * time.Millisecond); len(handled()) < len(want)+1 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	got := handled()
	if i := slices.Index(got, "later"); i >= 0 {
		got = got[:i+1]
	}
	if !slices.Equal(got, append(want, "later")) {
		t.Errorf("handled %q, want %q", handled(), append(want, "later"))
	}
}

// A round's jobs may have been listed before the round before it had handled their hooks: those aren't handled again.
func TestARoundListedBeforeTheLastEndedHandlesNoHookTwice(t *testing.T) {
	m, j, spool, _, handled := spoolJob(t)
	appendSpool(t, spool, hookLine("first", 0)+hookLine("second", 0))
	listed := []state.Job{j}
	m.readWorker(context.Background(), "cf-test", listed, time.Hour)
	m.readWorker(context.Background(), "cf-test", listed, time.Hour)
	if got := handled(); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("handled %q, want each once", got)
	}
}

// A worker that answers, but whose spools and usage can't be read, as with its disk full, still has its screens checked.
func TestAWorkerWhoseSpoolsCantBeReadHasItsScreensChecked(t *testing.T) {
	m, j, _, _, _ := spoolJob(t)
	if _, _, err := m.Store.Update(j.ID, func(x *state.Job) bool {
		x.Status, x.WaitKind, x.Waiting, x.Pane, x.Window = state.NeedsYou, waitScreen, "a prompt on its screen", "%1", "@1"
		x.Since = time.Now().Add(-time.Minute)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/sh\ncase \"$*\" in *mktemp*) echo 'mktemp: No space left on device' >&2; exit 1;; *capture-pane*) printf '0 7\\n✻ Working… (3s · esc to interrupt)\\n'; exit 0;; esac\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	m.Workers = &workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")}
	m.readWorker(context.Background(), "cf-test", []state.Job{j}, time.Second)
	if now, _ := m.Store.Job(j.ID); now.Status != state.Working {
		t.Errorf("its answered prompt wasn't seen: %+v", now)
	}
	for range 4 {
		m.collect(context.Background(), "cf-test", nil)
	}
	if msg, failing := m.Reach.ReadsFailing("cf-test"); !failing || !strings.Contains(msg, "No space left on device") {
		t.Errorf("its reads keep failing: %v %q", failing, msg)
	}
}

// A worker slow to answer still has its screens gone by: their age counts from when the answer came.
func TestASlowAnswersScreensAreStillFresh(t *testing.T) {
	now := time.Now()
	s := screens{at: now.Add(-10 * time.Second), came: now, panes: map[string]tmux.PaneRead{"%1": {}}}
	if _, ok := s.pane("%1", now.Add(-time.Minute)); !ok {
		t.Error("a screen that just came is read again")
	}
	if _, ok := s.pane("%1", now.Add(-time.Second)); ok {
		t.Error("a screen read before its job last changed is gone by")
	}
	s.came = now.Add(-screensFresh)
	if _, ok := s.pane("%1", now.Add(-time.Minute)); ok {
		t.Error("an old screen is gone by")
	}
}
