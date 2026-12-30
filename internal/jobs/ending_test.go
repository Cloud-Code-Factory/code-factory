package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// githubWith is a GitHub whose only pull request is number 7, in the state pr (none when empty), which calls asked before it
// answers for a branch's. It returns the cases of a fake gh's script that sign in to it.
func githubWith(t *testing.T, pr string, asked func()) (cases string) {
	t.Helper()
	nodes := ""
	if pr != "" {
		nodes = `{"number":7,"state":"` + pr + `","url":"https://x/7","isCrossRepository":false}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked()
		fmt.Fprint(w, `{"data":{"repository":{"pullRequests":{"nodes":[`+nodes+`],"pageInfo":{"hasNextPage":false}}}}}`)
	}))
	t.Cleanup(srv.Close)
	github.Refresh() // another test's sign-in is remembered
	return `"api /") echo '{"current_user_url":"` + srv.URL + `/user"}' ;;
"auth token") echo t ;;
"config get http_unix_socket") ;;`
}

// slowEnding is a folder with a fake tmux whose window @1, a dead pane of job acme-1, takes its time to be killed: the
// kill waits until during has run, and the window is gone after it. The fake gh beside it answers with pr, the state
// of pull request 7 (none when empty), and takes every claim off. Both are on the PATH.
func slowEnding(t *testing.T, pr string, during func()) (tmuxBin string) {
	t.Helper()
	dir := t.TempDir()
	asks := githubWith(t, pr, func() {})
	for name, script := range map[string]string{
		"tmux": `case "$*" in
*kill-window*) touch "$d/killing"; while [ ! -e "$d/go" ]; do sleep 0.02; done; touch "$d/gone" ;;
*list-windows*pane_dead*) [ -e "$d/gone" ] && echo '@9 %9 0  other' || echo '@1 %1 1  acme-1' ;;
*list-windows*) [ -e "$d/gone" ] && echo '@9  other' || echo '@1  acme-1' ;;
*display-message*"-t %1"*) exit 1 ;;
esac`,
		"gh": `case "$*" in
` + asks + `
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
	"stopped":     stopped(),
}

// untouched checks that an ending did nothing: the job is as before, with its window, worktree and claims, and nobody
// was told.
func (b *endingBed) untouched(t *testing.T, got, before state.Job) {
	t.Helper()
	if now, _ := b.m.Store.Job("j1"); !reflect.DeepEqual(now, before) || !reflect.DeepEqual(got, before) {
		t.Errorf("stored %+v, returned %+v; want %+v", now, got, before)
	}
	if b.windowGone() || !b.has(b.worktree) || b.ghLog() != "" {
		t.Errorf("window gone %v, worktree there %v, gh called %q", b.windowGone(), b.has(b.worktree), b.ghLog())
	}
	b.s.notified(t, "", false)
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	if len(b.s.changes) != 0 {
		t.Errorf("%d OnChange calls, want none", len(b.s.changes))
	}
}

// Every outcome, with everything that can happen while a job ends: what is left of the job, its window, its worktree
// and its claims, and who is told.
func TestAJobEnds(t *testing.T) {
	const kept, removed = true, false
	type want struct {
		windowGone  bool
		killOnReach string
		errs        []string // each in its error, after the outcome's own reason (a stopped job's: returned instead); none: nothing more there
		running     bool     // a stopped job isn't ended at all, and errs says why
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
			want: want{errs: []string{"killing its window"}, running: true, worktree: kept, note: "worktree kept: killing its window"}},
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
				problem := got.Error
				if o.status == state.Stopped && len(c.want.errs) > 0 {
					if err == nil || got.Error != "" {
						t.Fatalf("error returned %v, on the job %q; want it returned only", err, got.Error)
					}
					problem = err.Error()
				} else if err != nil {
					t.Fatal(err)
				}
				for _, w := range c.want.errs {
					if !strings.Contains(problem, w) {
						t.Errorf("error %q doesn't say %q", problem, w)
					}
				}
				if o.status == state.Stopped && c.want.running {
					b.untouched(t, got, b.j)
					return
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
				if got.Claimed != c.want.claimed {
					t.Errorf("claimed %v, want %v", got.Claimed, c.want.claimed)
				}
				if strings.Contains(problem, "#11") {
					t.Errorf("error %q names an issue whose claim came off", problem)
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

				worktree, note, pr, title := kept, "", 0, ""
				switch o.status {
				case state.Merged:
					worktree, note, pr = c.want.worktree, c.want.note, 7
				case state.Failed:
					title = "Code Factory: acme-1 failed"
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
// and its claims are as they were. A Stop is yours, not a reading of its status, so it ends a job that is still live in
// its window whatever its status is by then, and is refused for one that isn't.
func TestAJobThatMovedIsNotEnded(t *testing.T) {
	for name, c := range map[string]struct {
		move  func(*state.Job)
		stops bool
	}{
		"back at work":               {func(j *state.Job) { j.Status, j.Since = state.Working, time.Now().UTC() }, true},
		"back at the same status":    {func(j *state.Job) { j.Since = time.Now().UTC() }, true},
		"in another window":          {func(j *state.Job) { j.Window = "@2" }, false},
		"ended by something else":    {func(j *state.Job) { j.Status, j.Window, j.Pane = state.Failed, "", "" }, false},
		"no longer live, window set": {func(j *state.Job) { j.Status = state.Failed }, false},
	} {
		for as, o := range testOutcomes {
			t.Run(name+", "+as, func(t *testing.T) {
				b := newEndingBed(t, "")
				if _, _, err := b.m.Store.Update("j1", func(j *state.Job) bool { c.move(j); return true }); err != nil {
					t.Fatal(err)
				}
				before, _ := b.m.Store.Job("j1")
				got, err := b.m.endAs(context.Background(), b.j, o)
				if o.status == state.Stopped && c.stops {
					if err != nil || got.Status != state.Stopped || !b.windowGone() || got.Claimed {
						t.Errorf("%+v, %v, window gone %v; want it stopped", got, err, b.windowGone())
					}
					return
				}
				if !errors.As(err, new(jobMoved)) {
					t.Errorf("error %v, want that it moved", err)
				}
				var refused Refused
				if !before.Status.Live() && (!errors.As(err, &refused) || refused.Msg != "job acme-1 isn't running: it's failed") {
					t.Errorf("error %v, want a click on it refused", err)
				}
				b.untouched(t, got, before)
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
		other := state.Stopped
		if o.status == other {
			other = state.Failed
		}
		for name, c := range map[string]struct {
			change   func(*state.Job)
			recorded bool
		}{
			"at a prompt": {func(j *state.Job) {
				j.Status, j.Waiting, j.WaitKind, j.Since, j.LastLine = state.NeedsYou, "a prompt", "permission_prompt", time.Now(), "said meanwhile"
			}, true},
			"read":                    {func(j *state.Job) { j.LastLine = "said meanwhile" }, true},
			"ended by something else": {func(j *state.Job) { j.Status, j.Window, j.LastLine = other, "", "said meanwhile" }, false},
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
					want = other
					if !errors.As(err, new(Refused)) {
						t.Errorf("error %v, want a click on it refused", err)
					}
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
			asked, answer := make(chan struct{}), make(chan struct{})
			asks := githubWith(t, c.pr, sync.OnceFunc(func() { close(asked); <-answer }))
			gh := "#!/bin/sh\nd='" + b.dir + "'\n" + `case "$*" in
` + asks + `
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
			select {
			case <-asked:
			case <-time.After(10 * time.Second):
				t.Error("GitHub was never asked for the pull request")
			}
			if err := b.m.move(ctx, "j1", func(j *state.Job) bool { j.Status = state.Working; return true }); err != nil {
				t.Error(err)
			}
			close(answer)
			<-done
			got, _ := b.m.Store.Job("j1")
			if got.Status != state.Working || got.Window != "@1" || !got.Claimed || b.windowGone() || b.ghLog() != "" {
				t.Errorf("%s in %q, claimed %v, window gone %v, gh called %q; want it left at work", got.Status, got.Window, got.Claimed, b.windowGone(), b.ghLog())
			}
		})
	}
}

// A job that ends while it waits with nothing to build keeps its report, whichever way it ends, so Auto leaves its item
// alone; what it waited for, and why a Close or End job didn't finish, go.
func TestAJobWithNothingToBuildKeepsItsReport(t *testing.T) {
	for as, o := range testOutcomes {
		t.Run(as, func(t *testing.T) {
			b := newEndingBed(t, "")
			b.j.Status, b.j.Waiting, b.j.WaitKind, b.j.Error = state.NothingToBuild, "merged in #9", "flow", "closing #12: HTTP 403"
			b.j.Built = []int{12}
			if err := b.m.Store.Put(b.j); err != nil {
				t.Fatal(err)
			}
			got, err := b.m.endAs(context.Background(), b.j, o)
			if err != nil || got.Status != o.status || !got.NothingToBuild || !reflect.DeepEqual(got.Built, []int{12}) {
				t.Errorf("%+v, %v; want its report kept", got, err)
			}
			if got.Waiting != "" || got.WaitKind != "" || got.Error != o.why {
				t.Errorf("waiting %q (%q), error %q", got.Waiting, got.WaitKind, got.Error)
			}
		})
	}
}

// Stop says nothing of its own on the job: an error it already had stays.
func TestAStoppedJobKeepsAnEarlierError(t *testing.T) {
	b := newEndingBed(t, "")
	b.j.Error = "couldn't claim its issues again: HTTP 403"
	if err := b.m.Store.Put(b.j); err != nil {
		t.Fatal(err)
	}
	if got, err := b.m.Stop(context.Background(), "j1"); err != nil || got.Status != state.Stopped || got.Error != b.j.Error {
		t.Errorf("%+v, %v; want it stopped with its error", got, err)
	}
}

// Once begun, a Stop is finished though the page that asked for it goes away.
func TestAStopOutlivesItsPage(t *testing.T) {
	b := newEndingBed(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := b.m.Stop(ctx, "j1"); err != nil || got.Status != state.Stopped || !b.windowGone() || got.Claimed {
		t.Errorf("%+v, %v, window gone %v; want it stopped", got, err, b.windowGone())
	}
}

// Each click of End job does only what is left: a claim GitHub refused, then the window that couldn't be ended. The job
// waits on, with the error on it, until all of it is done.
func TestEndJobDoesWhatIsLeft(t *testing.T) {
	ctx := context.Background()
	b := newEndingBed(t, "")
	b.j.Status, b.j.Waiting, b.j.WaitKind = state.NothingToBuild, "no ticket is ready", "flow"
	if err := b.m.Store.Put(b.j); err != nil {
		t.Fatal(err)
	}
	click := func(why string, claimed bool) {
		t.Helper()
		_, err := b.m.EndJob(ctx, "j1")
		now, _ := b.m.Store.Job("j1")
		if err == nil || !strings.Contains(err.Error(), why) || now.Status != state.NothingToBuild || now.Error != err.Error() ||
			now.Window != "@1" || now.Claimed != claimed {
			t.Fatalf("%v, job %+v; want it waiting on, with %q", err, now, why)
		}
	}
	b.touch(t, "refuse")
	click("HTTP 403", true)
	if err := os.Remove(filepath.Join(b.dir, "refuse")); err != nil {
		t.Fatal(err)
	}
	b.touch(t, "stuck")
	click("killing its window", false)
	if log := b.ghLog(); strings.Count(log, "issue edit 11 ") != 1 || strings.Count(log, "issue edit 12 ") != 2 {
		t.Errorf("want #11 released once and #12 tried again:\n%s", log)
	}
	if err := os.Remove(filepath.Join(b.dir, "stuck")); err != nil {
		t.Fatal(err)
	}
	edits := strings.Count(b.ghLog(), "issue edit")
	got, err := b.m.EndJob(ctx, "j1")
	if err != nil || got.Status != state.Stopped || !b.windowGone() || got.Error != "" || !got.NothingToBuild || got.Note != "nothing to build: no ticket is ready" {
		t.Errorf("%+v, %v; want it ended", got, err)
	}
	if n := strings.Count(b.ghLog(), "issue edit"); n != edits {
		t.Errorf("%d more tries at claims already off", n-edits)
	}
}

// A session that goes back to work while Close or End job closes its issues or takes its claims off isn't cut off:
// the click is refused, and the job gets its claims back, but not on the issue Close closed.
func TestEndingWithNothingLeavesASessionBackAtWork(t *testing.T) {
	for name, c := range map[string]struct {
		at    string // the gh call it goes back to work during
		built []int
	}{
		"as End job takes a claim off": {at: "remove-label"},
		"as Close closes an issue":     {at: "issue close", built: []int{12}},
	} {
		t.Run(name, func(t *testing.T) { backAtWorkDuring(t, c.at, c.built) })
	}
}

func backAtWorkDuring(t *testing.T, at string, built []int) {
	t.Helper()
	ctx := context.Background()
	b := newEndingBed(t, "")
	b.j.Status, b.j.Waiting, b.j.WaitKind, b.j.Built = state.NothingToBuild, "no ticket is ready", "flow", built
	if err := b.m.Store.Put(b.j); err != nil {
		t.Fatal(err)
	}
	gh := "#!/bin/sh\nd='" + b.dir + "'\n" + `case "$*" in
*"` + at + `"*) touch "$d/asked"; while [ ! -e "$d/go" ]; do sleep 0.02; done ;;
"issue view"*) echo '{"state":"OPEN"}' ;;
esac
echo "$*" >> "$d/gh.log"
`
	if err := os.WriteFile(filepath.Join(b.dir, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		var err error
		if built == nil {
			_, err = b.m.EndJob(ctx, "j1")
		} else {
			_, err = b.m.CloseBuilt(ctx, "j1", built)
		}
		done <- err
	}()
	for end := time.Now().Add(10 * time.Second); !b.has(filepath.Join(b.dir, "asked")) && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if err := b.m.move(ctx, "j1", func(j *state.Job) bool { j.Status = state.Working; return true }); err != nil {
		t.Error(err)
	}
	b.touch(t, "go")
	if err := <-done; !errors.As(err, new(Refused)) {
		t.Errorf("error %v, want the click refused", err)
	}
	var got state.Job
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got, _ = b.m.Store.Job("j1"); got.Claimed && !got.Unclaiming {
			break
		}
	}
	b.m.mu.Lock() // the reclaim holds it until it has read the queue again, after it saved the claims
	b.m.mu.Unlock()
	if got.Status != state.Working || got.Window != "@1" || b.windowGone() || !got.Claimed || got.Unclaiming || got.Error != "" || !slices.Equal(got.Released, built) {
		t.Errorf("%+v, window gone %v; want it left at work with its claims", got, b.windowGone())
	}
}

// A session that ended after a hook moved its job, while the screens of the jobs before it were read, is failed on that
// same check: the job is taken as it is when its own screen is read, not as it was listed.
func TestASessionThatEndedAfterItsJobMovedFailsOnTheSameCheck(t *testing.T) {
	ctx := context.Background()
	b := newEndingBed(t, "")
	first := b.j
	first.ID, first.Name, first.Window, first.Pane = "j0", "acme-0", "@5", "%5"
	first.Numbers, first.Claimed = nil, false
	if err := b.m.Store.Put(first); err != nil {
		t.Fatal(err)
	}
	// The first screen read, whichever job's it is, waits; both sessions are dead.
	script := "#!/bin/sh\nd='" + b.dir + "'\n" + `case "$*" in
*display-message*"-t %"*) if [ ! -e "$d/asked" ]; then echo "$*" > "$d/asked"; while [ ! -e "$d/go" ]; do sleep 0.02; done; fi; echo "can't find pane" >&2; exit 1 ;;
*list-windows*) echo '@9  other' ;;
esac
`
	if err := os.WriteFile(b.m.Tmux.Bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); b.m.CheckScreens(ctx, time.Minute) }()
	for end := time.Now().Add(10 * time.Second); !b.has(filepath.Join(b.dir, "asked")) && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	asked, _ := os.ReadFile(filepath.Join(b.dir, "asked"))
	later := "j1"
	if strings.Contains(string(asked), "%1") {
		later = "j0"
	}
	if err := b.m.move(ctx, later, func(j *state.Job) bool { j.Status = state.Working; return true }); err != nil {
		t.Error(err)
	}
	b.touch(t, "go")
	<-done
	if got, _ := b.m.Store.Job(later); got.Status != state.Failed || got.Error != "its session ended" {
		t.Errorf("%s is %s (%q), want it failed on this check", later, got.Status, got.Error)
	}
}
