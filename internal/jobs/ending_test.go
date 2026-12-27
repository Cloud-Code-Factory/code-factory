package jobs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// slowEnding is a folder with a fake tmux whose window @1, a dead pane of job acme-1, takes its time to be killed: the
// kill waits until during has run, and the window is gone after it. The fake gh beside it answers with pr, the state
// of pull request 7 (none when empty), and takes every claim off. Both are on the PATH.
func slowEnding(t *testing.T, pr string, during func()) (tmuxBin string) {
	t.Helper()
	dir := t.TempDir()
	list, view := "[]", ""
	if pr != "" {
		list = `[{"number":7,"isCrossRepository":false}]`
		view = `{"number":7,"state":"` + pr + `","url":"https://x/7"}`
	}
	for name, script := range map[string]string{
		"tmux": `case "$*" in
*kill-window*) touch "$d/killing"; while [ ! -e "$d/go" ]; do sleep 0.02; done; touch "$d/gone" ;;
*list-windows*pane_dead*) [ -e "$d/gone" ] && echo '@9 %9 0  other' || echo '@1 %1 1  acme-1' ;;
*list-windows*) [ -e "$d/gone" ] && echo '@9  other' || echo '@1  acme-1' ;;
*display-message*"-t %1"*) exit 1 ;;
esac`,
		"gh": `case "$*" in
"pr list"*) echo '` + list + `' ;;
"pr view"*) echo '` + view + `' ;;
"issue edit"*|"issue comment"*) ;;
*) exit 1 ;;
esac`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nd='"+dir+"'\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(dir, "killing")); err == nil {
				during()
				break
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "go"), nil, 0o600) // the kill never waits for ever
	}()
	t.Cleanup(func() { <-done })
	return filepath.Join(dir, "tmux")
}

// A job whose session asks for permission while its window is being ended is still recorded with what ended it, rather
// than left live without a window for the screen check to fail as "its session ended". What the hooks saved meanwhile
// stays on it.
func TestAnEndingIsRecordedWhateverItsStatusBecame(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		pr     string // its pull request's state on GitHub
		job    func(*state.Job)
		end    func(*testing.T, *Manager)
		status state.Status
		why    string // how its error starts
	}{
		"its turn ended, merged": {
			pr:     "MERGED",
			job:    func(j *state.Job) { j.Status, j.Step = state.TurnEnded, state.StepMerge },
			end:    func(_ *testing.T, m *Manager) { m.turnEnded(ctx, "j1") },
			status: state.Merged,
		},
		"merged on GitHub": {
			pr:     "MERGED",
			job:    func(j *state.Job) { j.Status = state.AwaitingMerge },
			end:    func(_ *testing.T, m *Manager) { m.CheckPRs(ctx) },
			status: state.Merged,
		},
		"its turn ended, no pull request": {
			job:    func(j *state.Job) { j.Status, j.Step = state.TurnEnded, state.StepPullRequest },
			end:    func(_ *testing.T, m *Manager) { m.turnEnded(ctx, "j1") },
			status: state.Failed,
			why:    NoPullRequest,
		},
		"the restart check": {
			end: func(t *testing.T, m *Manager) {
				if err := m.Recover(ctx); err != nil {
					t.Error(err)
				}
			},
			status: state.Failed,
			why:    "its session had ended when Code Factory restarted",
		},
		"the restart check, once its worker is back": {
			job: func(j *state.Job) { j.Worker = "cf-test" },
			end: func(_ *testing.T, m *Manager) {
				m.recoverLater("cf-test", "j1")
				m.recoverWorker(ctx, "cf-test", []tmux.Window{{ID: "@1", Pane: "%1", Name: "acme-1", Dead: true}})
			},
			status: state.Failed,
			why:    "its session had ended when Code Factory restarted",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _, _, _ := spoolJob(t)
			j := runningJob(time.Now().UTC().Add(-time.Hour))
			j.HookToken, j.Claimed, j.LastLine, j.Hooked = "tok", true, "built", true
			j.RepoConfig = &config.Repo{Name: j.Repo}
			if c.job != nil {
				c.job(&j)
			}
			if err := m.Store.Put(j); err != nil {
				t.Fatal(err)
			}
			s := watched(m)
			during := func() {
				prompt := HookEvent{Event: "Notification", NotificationType: "permission_prompt"}
				for _, ev := range []HookEvent{prompt, {Event: "Stop", LastAssistantMessage: "said meanwhile"}, prompt} {
					if err := m.Hook(ctx, "j1", "tok", ev); err != nil {
						t.Errorf("the hook: %v", err)
					}
				}
				if now, _ := m.Store.Job("j1"); now.Status != state.NeedsYou {
					t.Errorf("status %s while its window is ended, want needs you", now.Status)
				}
			}
			bin := slowEnding(t, c.pr, during)
			m.Tmux = &tmux.Tmux{Bin: bin}
			m.Workers.Path = filepath.Dir(bin) + ":" + workers.DefaultPath
			before := time.Now().UTC()

			c.end(t, m)
			m.CheckScreens(ctx, time.Nanosecond)

			got := stamped(t, m, "j1", c.status, before)
			if c.why == "" && got.Error != "" || !strings.HasPrefix(got.Error, c.why) {
				t.Errorf("error %q, want %q", got.Error, c.why)
			}
			if got.Window != "" || got.Pane != "" || got.Waiting != "" || got.WaitKind != "" || got.Claimed {
				t.Errorf("window %q, pane %q, waiting %q (%q), claimed %v: want none left", got.Window, got.Pane, got.Waiting, got.WaitKind, got.Claimed)
			}
			if got.LastLine != "said meanwhile" {
				t.Errorf("last line %q, want the one a hook saved meanwhile", got.LastLine)
			}
			// Auto waits for a change to the issues of a job that failed with no pull request on it (endedWithNoPR), and
			// counts a job by its status: a merged one is no failure.
			if c.status == state.Failed && got.PR != 0 || c.status == state.Merged && got.PR != 7 {
				t.Errorf("pull request %d", got.PR)
			}
			failures := 0
			s.mu.Lock()
			for _, ch := range s.changes {
				if ch[1].Status == state.Failed {
					failures++
				}
			}
			s.mu.Unlock()
			if want := map[state.Status]int{state.Failed: 1}[c.status]; failures != want {
				t.Errorf("failed %d times, want %d", failures, want)
			}
			if c.status == state.Failed {
				s.notified(t, "Code Factory: acme-1 failed", true)
				return
			}
			time.Sleep(100 * time.Millisecond) // a notification is sent on its own
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, title := range s.titles {
				if strings.Contains(title, "failed") {
					t.Errorf("notified %q for a merged job", title)
				}
			}
		})
	}
}

// endingBed is a job in window @1 with a real worktree, on the Mac or on the fake worker, a fake tmux and a fake gh.
// Files in dir steer them: "stuck" (the window can't be killed), "refuse" (GitHub takes no claim off issue 12),
// and "drop-before" or "drop-after" (the worker drops off as the window is to be
// killed, before or after it goes).
type endingBed struct {
	m        *Manager
	s        *seen
	j        state.Job
	dir      string
	home     string // the fake worker's; its "../down" keeps it away
	revoked  chan string
	worktree string
}

// endGrants has every worker a cloud worker until its job's grant is revoked.
type endGrants struct {
	Grants
	gone    atomic.Bool
	revoked chan string
}

func (g *endGrants) Cloud(string) bool { return !g.gone.Load() }

func (g *endGrants) Revoke(_ context.Context, alias, job string) error {
	g.gone.Store(true)
	g.revoked <- alias + " " + job
	return nil
}

func newEndingBed(t *testing.T, worker string) *endingBed {
	t.Helper()
	m, _, _, home, _ := spoolJob(t)
	b := &endingBed{m: m, home: home, dir: t.TempDir(), revoked: make(chan string, 4)}
	for name, script := range map[string]string{
		"tmux": `case "$*" in
*kill-window*) [ -e "$d/stuck" ] && { echo "no kill" >&2; exit 1; }; touch "$d/gone" ;;
*list-windows*pane_dead*) [ -e "$d/gone" ] && echo '@9 %9 0  other' || echo '@1 %1 1  acme-1' ;;
*list-windows*) [ -e "$d/gone" ] && echo '@9  other' || echo '@1  acme-1' ;;
esac`,
		"gh": `echo "$*" >> "$d/gh.log"
case "$*" in
"issue edit 12 "*) [ -e "$d/refuse" ] && { echo "HTTP 403" >&2; exit 1; } ;;
"issue edit"*|"issue comment"*) ;;
*) exit 1 ;;
esac
exit 0`,
		"ssh": `case "$*" in *kill-window*)
	if [ -e "$d/drop-before" ]; then touch "` + home + `/../down"; exit 255; fi
	if [ -e "$d/drop-after" ]; then "$real" "$@"; touch "` + home + `/../down"; exit 255; fi ;;
esac
exec "$real" "$@"`,
	} {
		head := "#!/bin/sh\nd='" + b.dir + "'\nreal='" + m.Workers.Bin + "'\n"
		if err := os.WriteFile(filepath.Join(b.dir, name), []byte(head+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", b.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	m.Tmux = &tmux.Tmux{Bin: filepath.Join(b.dir, "tmux")}
	m.Workers.Bin, m.Workers.Path = filepath.Join(b.dir, "ssh"), b.dir+":"+workers.DefaultPath
	m.Grants = &endGrants{revoked: b.revoked}

	repo := filepath.Join(t.TempDir(), "widgets")
	b.worktree = filepath.Join(repo, ".claude", "worktrees", "acme-1")
	for _, args := range [][]string{
		{"init", "-q", repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "base"},
		{"-C", repo, "worktree", "add", "-q", "-b", "code-factory/acme-1", b.worktree},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
	}
	b.j = runningJob(time.Now().UTC().Add(-time.Hour))
	b.j.Status, b.j.Numbers, b.j.Claimed = state.TurnEnded, []int{11, 12}, true
	b.j.Worker, b.j.Worktree, b.j.Branch = worker, b.worktree, "code-factory/acme-1"
	b.j.HookToken, b.j.Hooked = "tok", true
	b.j.RepoConfig = &config.Repo{Name: b.j.Repo}
	if err := m.Store.Put(b.j); err != nil {
		t.Fatal(err)
	}
	b.s = watched(m)
	return b
}

func (b *endingBed) touch(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(b.dir, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (b *endingBed) has(p string) bool { _, err := os.Stat(p); return err == nil }

func (b *endingBed) windowGone() bool { return b.has(filepath.Join(b.dir, "gone")) }

func (b *endingBed) ghLog() string {
	out, _ := os.ReadFile(filepath.Join(b.dir, "gh.log"))
	return string(out)
}

// workerBack lets the worker answer again, and waits until it is due another try.
func (b *endingBed) workerBack(t *testing.T) {
	t.Helper()
	for _, name := range []string{"drop-before", "drop-after"} {
		_ = os.Remove(filepath.Join(b.dir, name))
	}
	if err := os.Remove(filepath.Join(b.home, "..", "down")); err != nil {
		t.Fatal(err)
	}
	for !b.m.Reach.Due("cf-test") {
		time.Sleep(20 * time.Millisecond)
	}
}

var testOutcomes = map[string]outcome{
	"merged":      mergedWith(&prInfo{Number: 7, URL: "https://x/7", State: "MERGED"}),
	"failed":      failedFor("its session ended"),
	"server lost": {status: state.Failed, why: "the tmux server stopped", serverLost: true},
}

// Every outcome, with everything that can happen while a job ends: what is left of the job, its window, its worktree
// and its claims, and who is told.
func TestAJobEnds(t *testing.T) {
	const kept, removed = true, false
	type want struct {
		windowGone  bool
		killOnReach string
		errs        []string // each in its error, after the outcome's own reason; none: nothing more there
		claimed     bool
		worktree    bool   // a merged job's; any other is kept
		note        string // how a merged job's starts; any other's is left alone
	}
	away := want{killOnReach: "@1", worktree: kept, note: "worktree kept: worker cf-test can't be reached"}
	awayRefused := away
	awayRefused.errs, awayRefused.claimed = []string{"#12", "HTTP 403"}, true
	for name, c := range map[string]struct {
		worker string
		set    func(*testing.T, *endingBed)
		want   want
	}{
		"on the Mac": {want: want{windowGone: true, worktree: removed, note: "worktree removed"}},
		"its worker up": {worker: "cf-test",
			want: want{windowGone: true, worktree: removed, note: "worktree removed"}},
		"its worker away": {worker: "cf-test", want: away, set: func(t *testing.T, b *endingBed) {
			if err := os.WriteFile(filepath.Join(b.home, "..", "down"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			b.m.Reach.Note("cf-test", workers.UnreachableError{Msg: "ssh cf-test: no answer in time"})
		}},
		"its worker drops before the window goes": {worker: "cf-test", want: away,
			set: func(t *testing.T, b *endingBed) { b.touch(t, "drop-before") }},
		"its worker drops, and GitHub refuses": {worker: "cf-test", want: awayRefused,
			set: func(t *testing.T, b *endingBed) { b.touch(t, "drop-before"); b.touch(t, "refuse") }},
		"a claim refused": {set: func(t *testing.T, b *endingBed) { b.touch(t, "refuse") },
			want: want{windowGone: true, claimed: true, errs: []string{"#12", "HTTP 403"}, worktree: removed, note: "worktree removed"}},
		"its window can't be ended": {set: func(t *testing.T, b *endingBed) { b.touch(t, "stuck") },
			want: want{errs: []string{"killing its window"}, worktree: kept, note: "worktree kept: killing its window"}},
		"unsaved work": {set: func(t *testing.T, b *endingBed) {
			if err := os.WriteFile(filepath.Join(b.worktree, "new.txt"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, want: want{windowGone: true, worktree: kept, note: "worktree kept: it has unsaved changes"}},
	} {
		for as, o := range testOutcomes {
			t.Run(name+", "+as, func(t *testing.T) {
				b := newEndingBed(t, c.worker)
				if c.set != nil {
					c.set(t, b)
				}
				before := time.Now().UTC()
				got, err := b.m.endAs(context.Background(), b.j, o)
				if err != nil {
					t.Fatal(err)
				}
				stored := stamped(t, b.m, "j1", o.status, before)
				if !reflect.DeepEqual(got, stored) {
					t.Errorf("returned %+v, stored %+v", got, stored)
				}
				if got.Window != "" || got.Pane != "" || got.Waiting != "" || got.WaitKind != "" {
					t.Errorf("window %q, pane %q, waiting %q (%q): want none left", got.Window, got.Pane, got.Waiting, got.WaitKind)
				}
				if b.windowGone() != c.want.windowGone || got.KillOnReach != c.want.killOnReach {
					t.Errorf("window gone %v, to kill later %q; want %v, %q", b.windowGone(), got.KillOnReach, c.want.windowGone, c.want.killOnReach)
				}
				if got.ServerLost != o.serverLost || got.NothingToBuild {
					t.Errorf("server lost %v, nothing to build %v", got.ServerLost, got.NothingToBuild)
				}
				if len(c.want.errs) == 0 && got.Error != o.why || !strings.HasPrefix(got.Error, o.why) {
					t.Errorf("error %q, want it to start with %q", got.Error, o.why)
				}
				for _, w := range c.want.errs {
					if !strings.Contains(got.Error, w) {
						t.Errorf("error %q doesn't say %q", got.Error, w)
					}
				}
				if got.Claimed != c.want.claimed {
					t.Errorf("claimed %v, want %v", got.Claimed, c.want.claimed)
				}
				if strings.Contains(got.Error, "#11") {
					t.Errorf("error %q names an issue whose claim came off", got.Error)
				}
				log := b.ghLog()
				for _, n := range []string{"11", "12"} {
					if !strings.Contains(log, "issue edit "+n+" ") {
						t.Errorf("no try to take the claim off #%s:\n%s", n, log)
					}
				}
				if lines := strings.Split(strings.TrimSpace(log), "\n"); strings.HasPrefix(lines[len(lines)-1], "issue ") {
					t.Errorf("the queue wasn't read again after the claims:\n%s", log)
				}

				worktree, note, pr, title := kept, "", 0, "Code Factory: acme-1 failed"
				if o.status == state.Merged {
					worktree, note, pr, title = c.want.worktree, c.want.note, 7, ""
				}
				if b.has(b.worktree) != worktree {
					t.Errorf("worktree there %v, want %v", !worktree, worktree)
				}
				if !strings.HasPrefix(got.Note, note) || note == "" && got.Note != "" {
					t.Errorf("note %q, want %q", got.Note, note)
				}
				if got.PR != pr {
					t.Errorf("pull request %d, want %d", got.PR, pr)
				}
				b.s.notified(t, title, title != "")
				b.s.changed(t, state.TurnEnded, o.status)
				if c.worker != "" {
					select {
					case r := <-b.revoked:
						if r != "cf-test j1" {
							t.Errorf("revoked %q", r)
						}
					case <-time.After(5 * time.Second):
						t.Error("its grant wasn't revoked")
					}
				}
				if c.want.killOnReach != "" {
					b.workerBack(t)
					b.m.ReadSpools(context.Background())
					if now, _ := b.m.Store.Job("j1"); !b.windowGone() || now.KillOnReach != "" || now.Status != o.status {
						t.Errorf("once the worker is back: window gone %v, to kill %q, %s", b.windowGone(), now.KillOnReach, now.Status)
					}
				}
			})
		}
	}
}

// A worker that ended the window and dropped before it could say so is one that was away: the window is noted, and
// found gone once the worker is back.
func TestAWorkerThatDropsAfterTheWindowWentEndsTheJobAllTheSame(t *testing.T) {
	for as, o := range testOutcomes {
		t.Run(as, func(t *testing.T) {
			b := newEndingBed(t, "cf-test")
			b.touch(t, "drop-after")
			got, err := b.m.endAs(context.Background(), b.j, o)
			if err != nil || got.Status != o.status || got.Error != o.why || got.KillOnReach != "@1" || got.Claimed {
				t.Fatalf("%+v, %v", got, err)
			}
			<-b.revoked
			b.workerBack(t)
			b.m.ReadSpools(context.Background())
			if now, _ := b.m.Store.Job("j1"); now.KillOnReach != "" || now.Status != o.status {
				t.Errorf("once the worker is back: to kill %q, %s", now.KillOnReach, now.Status)
			}
		})
	}
}

// A job that moved since its caller read it isn't ended, and the caller is told: its record, its window, its worktree
// and its claims are as they were.
func TestAJobThatMovedIsNotEnded(t *testing.T) {
	for name, move := range map[string]func(*state.Job){
		"back at work":               func(j *state.Job) { j.Status, j.Since = state.Working, time.Now().UTC() },
		"back at the same status":    func(j *state.Job) { j.Since = time.Now().UTC() },
		"in another window":          func(j *state.Job) { j.Window = "@2" },
		"ended by something else":    func(j *state.Job) { j.Status, j.Window, j.Pane = state.Stopped, "", "" },
		"no longer live, window set": func(j *state.Job) { j.Status = state.Stopped },
	} {
		for as, o := range testOutcomes {
			t.Run(name+", "+as, func(t *testing.T) {
				b := newEndingBed(t, "")
				if _, _, err := b.m.Store.Update("j1", func(j *state.Job) bool { move(j); return true }); err != nil {
					t.Fatal(err)
				}
				before, _ := b.m.Store.Job("j1")
				got, err := b.m.endAs(context.Background(), b.j, o)
				if !errors.As(err, new(jobMoved)) {
					t.Errorf("error %v, want that it moved", err)
				}
				if now, _ := b.m.Store.Job("j1"); !reflect.DeepEqual(now, before) || !reflect.DeepEqual(got, before) {
					t.Errorf("stored %+v, returned %+v; want %+v", now, got, before)
				}
				if b.windowGone() || !b.has(b.worktree) || b.ghLog() != "" {
					t.Errorf("window gone %v, worktree there %v, gh called %q", b.windowGone(), b.has(b.worktree), b.ghLog())
				}
				b.s.notified(t, "", false)
				if len(b.s.changes) != 0 {
					t.Errorf("%d OnChange calls, want none", len(b.s.changes))
				}
			})
		}
	}
	b := newEndingBed(t, "")
	b.j.ID = "gone"
	if _, err := b.m.endAs(context.Background(), b.j, testOutcomes["merged"]); !errors.As(err, new(NotFound)) || b.windowGone() {
		t.Errorf("no such job: error %v, window gone %v", err, b.windowGone())
	}
}

// Once its window has been ended, a job's outcome is recorded whatever its status became, on the record as it is then;
// only a job something else ended meanwhile is left as it is, which is logged and returned.
func TestAJobThatChangesWhileItEnds(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	for as, o := range testOutcomes {
		for name, c := range map[string]struct {
			change   func(*state.Job)
			recorded bool
		}{
			"at a prompt": {func(j *state.Job) {
				j.Status, j.Waiting, j.WaitKind, j.Since, j.LastLine = state.NeedsYou, "a prompt", "permission_prompt", time.Now(), "said meanwhile"
			}, true},
			"read":                    {func(j *state.Job) { j.LastLine = "said meanwhile" }, true},
			"ended by something else": {func(j *state.Job) { j.Status, j.Window, j.LastLine = state.Stopped, "", "said meanwhile" }, false},
		} {
			t.Run(name+", "+as, func(t *testing.T) {
				b := newEndingBed(t, "")
				log.Reset()
				b.m.Tmux.Bin = slowEnding(t, "", func() {
					if _, _, err := b.m.Store.Update("j1", func(j *state.Job) bool { c.change(j); return true }); err != nil {
						t.Error(err)
					}
				})
				got, err := b.m.endAs(context.Background(), b.j, o)
				want := o.status
				if !c.recorded {
					want = state.Stopped
				}
				now, _ := b.m.Store.Job("j1")
				if (err == nil) != c.recorded || got.Status != want || now.Status != want || now.LastLine != "said meanwhile" || now.Waiting != "" {
					t.Errorf("error %v, returned %s, stored %s waiting %q, last line %q; want %s", err, got.Status, now.Status, now.Waiting, now.LastLine, want)
				}
				logged := strings.Contains(log.String(), "level=ERROR") && strings.Contains(log.String(), "acme-1") &&
					strings.Contains(log.String(), "as="+string(o.status))
				if logged == c.recorded {
					t.Errorf("logged %q", log.String())
				}
			})
		}
	}
}

// A session that goes back to work while GitHub is asked for its pull request isn't cut off: whichever way the end was
// noticed, the job keeps its window, its claims and its status.
func TestASessionBackAtWorkIsNotCutOff(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		pr     string
		status state.Status
		step   string
		end    func(*Manager)
	}{
		"its turn ended, merged":          {"MERGED", state.TurnEnded, state.StepMerge, func(m *Manager) { m.turnEnded(ctx, "j1") }},
		"its turn ended, closed":          {"CLOSED", state.TurnEnded, state.StepMerge, func(m *Manager) { m.turnEnded(ctx, "j1") }},
		"its turn ended, no pull request": {"", state.TurnEnded, state.StepPullRequest, func(m *Manager) { m.turnEnded(ctx, "j1") }},
		"merged on GitHub":                {"MERGED", state.AwaitingMerge, "", func(m *Manager) { m.CheckPRs(ctx) }},
	} {
		t.Run(name, func(t *testing.T) {
			b := newEndingBed(t, "")
			list, view := "[]", `{"number":7,"state":"`+c.pr+`","url":"https://x/7"}`
			if c.pr != "" {
				list = `[{"number":7,"isCrossRepository":false}]`
			}
			gh := "#!/bin/sh\nd='" + b.dir + "'\n" + `case "$*" in
"pr list"*) touch "$d/asked"; while [ ! -e "$d/go" ]; do sleep 0.02; done; echo '` + list + `' ;;
"pr view"*) echo '` + view + `' ;;
*) echo "$*" >> "$d/gh.log"; exit 1 ;;
esac
`
			if err := os.WriteFile(filepath.Join(b.dir, "gh"), []byte(gh), 0o755); err != nil {
				t.Fatal(err)
			}
			b.j.Status, b.j.Step = c.status, c.step
			if err := b.m.Store.Put(b.j); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { defer close(done); c.end(b.m) }()
			for end := time.Now().Add(10 * time.Second); !b.has(filepath.Join(b.dir, "asked")) && time.Now().Before(end); {
				time.Sleep(5 * time.Millisecond)
			}
			if err := b.m.move(ctx, "j1", func(j *state.Job) bool { j.Status = state.Working; return true }); err != nil {
				t.Error(err)
			}
			b.touch(t, "go")
			<-done
			got, _ := b.m.Store.Job("j1")
			if got.Status != state.Working || got.Window != "@1" || !got.Claimed || b.windowGone() || b.ghLog() != "" {
				t.Errorf("%s in %q, claimed %v, window gone %v, gh called %q; want it left at work", got.Status, got.Window, got.Claimed, b.windowGone(), b.ghLog())
			}
		})
	}
}
