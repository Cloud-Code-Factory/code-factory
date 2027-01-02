package window_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// bed is a job or a blank terminal with a real worktree and window @1, on the fake worker (or the Mac), whose tmux is a
// fake one: its windows are the lines of the file windows, "@id mark name", and one it kills leaves it. The files
// drop-before and drop-after make the worker drop off as the window is to be killed, before or after it goes.
type bed struct {
	owner    string // "job" or "terminal"
	ws       window.Windows
	dir      string
	down     string // while this file is there, the worker can't be reached
	worktree string
}

const (
	jobID, termID = "j1", "abcd1234"
	name          = "widgets-claude-abcd" // either's name
)

func newBed(t *testing.T, owner, worker string) *bed {
	t.Helper()
	ssh, home := testharness.FakeSSH(t)
	b := &bed{owner: owner, dir: t.TempDir(), down: filepath.Join(home, "..", "down")}
	for file, script := range map[string]string{
		"tmux": `case "$*" in
*kill-window*) for w; do :; done; grep -v "^$w " "$d/windows" > "$d/w"; mv "$d/w" "$d/windows" ;;
*list-windows*) cat "$d/windows" ;;
esac`,
		"ssh": `case "$*" in *kill-window*)
	if [ -e "$d/drop-before" ]; then touch "` + b.down + `"; exit 255; fi
	if [ -e "$d/drop-after" ]; then "` + ssh + `" "$@"; touch "` + b.down + `"; exit 255; fi ;;
esac
exec "` + ssh + `" "$@"`,
	} {
		if err := os.WriteFile(filepath.Join(b.dir, file), []byte("#!/bin/sh\nd='"+b.dir+"'\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := testharness.GitRepo(t)
	b.worktree = filepath.Join(src, ".claude", "worktrees", "term-abcd")
	if out, err := exec.Command("git", "-C", src, "worktree", "add", "-q", "-b", "code-factory/term-abcd", b.worktree, "HEAD").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	base, err := exec.Command("git", "-C", src, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	on := state.WindowRecord{Worker: worker, Window: "@1", Pane: "%1"}
	started := time.Now().UTC().Add(-time.Hour)
	mark := ""
	if owner == "job" {
		err = store.Put(state.Job{ID: jobID, Repo: "acme/widgets", Name: name, Status: state.Working, Started: started, WindowRecord: on,
			Worktree: b.worktree, Branch: "code-factory/term-abcd", PR: 7})
	} else {
		mark = termID
		err = store.PutTerminal(state.Terminal{ID: termID, Repo: "acme/widgets", Kind: state.TermClaude, Name: name, Created: started,
			WindowRecord: on, Worktree: b.worktree, Branch: "code-factory/term-abcd", Base: strings.TrimSpace(string(base))})
	}
	if err != nil {
		t.Fatal(err)
	}
	b.windows(t, "@1 "+mark+" "+name, "@2  by-hand")
	reach := &workers.Reach{}
	cfg := &config.Config{Workers: []config.Worker{{Alias: "cf-test"}}}
	on1 := machine.Machines{Dir: t.TempDir(), Reach: reach, Tmux: &tmux.Tmux{Bin: filepath.Join(b.dir, "tmux")},
		SSH: &workers.SSH{Bin: filepath.Join(b.dir, "ssh"), ControlDir: filepath.Join(t.TempDir(), "ctl"), Path: b.dir + ":" + workers.DefaultPath}}
	b.ws = window.Windows{Store: store, Cfg: cfg, Reach: reach, Removals: &window.Removals{},
		Machine: func(ctx context.Context, alias string, e machine.Ending) (machine.Ended, error) {
			return on1.For(alias).End(ctx, e)
		}}
	return b
}

func (b *bed) windows(t *testing.T, lines ...string) {
	t.Helper()
	b.write(t, filepath.Join(b.dir, "windows"), strings.Join(lines, "\n")+"\n")
}

func (b *bed) write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (b *bed) has(t *testing.T, id string) bool {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(b.dir, "windows"))
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(strings.Split(string(got), "\n"), func(l string) bool { return strings.HasPrefix(l, id+" ") })
}

func (b *bed) hasWorktree() bool { _, err := os.Stat(b.worktree); return err == nil }

// now is the window as its owner's entry has it; false when that is gone.
func (b *bed) now() (window.Window, bool) {
	if b.owner == "job" {
		j, ok := b.ws.Store.Job(jobID)
		return window.OfJob(j), ok
	}
	x, ok := b.ws.Store.Terminal(termID)
	return window.OfTerminal(x), ok
}

// end ends the window as its owner does, and records what is kept of it: a stopped job, a closed terminal.
func (b *bed) end(t *testing.T) window.Ended {
	t.Helper()
	w, _ := b.now()
	rule := machine.Keep
	if b.owner == "terminal" {
		rule = machine.RemoveIfUntouched
	}
	got, err := b.ws.End(context.Background(), w, rule, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b.owner == "job" {
		_, _, err = b.ws.Store.Update(jobID, func(j *state.Job) bool { j.Status, j.WindowRecord = state.Stopped, got.Record; return true })
	} else if got.Later {
		_, err = b.ws.Store.UpdateTerminal(termID, func(x *state.Terminal) { x.WindowRecord = got.Record })
	} else {
		_, err = b.ws.Store.RemoveTerminal(termID)
	}
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// back lets the worker answer again, and ends what was left there.
func (b *bed) back(t *testing.T) {
	t.Helper()
	for _, f := range []string{"drop-before", "drop-after"} {
		_ = os.Remove(filepath.Join(b.dir, f))
	}
	_ = os.Remove(b.down)
	b.ws.Reach.Note("cf-test", nil)
	for _, w := range b.ws.LeftOn("cf-test") {
		if err := b.ws.EndLeft(context.Background(), w, nil); err != nil {
			t.Error(err)
		}
	}
}

func (b *bed) away(t *testing.T) {
	t.Helper()
	b.write(t, b.down, "")
	b.ws.Reach.Note("cf-test", workers.UnreachableError{Msg: "ssh cf-test: no answer in time"})
}

func eachOwner(t *testing.T, test func(t *testing.T, owner string)) {
	for _, owner := range []string{"job", "terminal"} {
		t.Run(owner, func(t *testing.T) { test(t, owner) })
	}
}

// A job whose window never opened leaves nothing to end on a worker that is away.
func TestAJobWithNoWindowLeavesNothingToEnd(t *testing.T) {
	b := newBed(t, "job", "cf-test")
	if _, _, err := b.ws.Store.Update(jobID, func(j *state.Job) bool { j.Window = ""; return true }); err != nil {
		t.Fatal(err)
	}
	b.away(t)
	if got := b.end(t); !got.Later || got.Left() {
		t.Errorf("ended: %+v", got)
	}
}

// A window is ended now, or once its worker is back when the worker was away or dropped midway: the same is left, and
// the same becomes of it. Only the owner's own window ever goes.
func TestAWindowEnds(t *testing.T) {
	marked := map[string]string{"job": "", "terminal": termID}
	for what, c := range map[string]struct {
		worker string
		set    func(t *testing.T, b *bed)
		later  bool
		went   bool // it ended before its worker could say so
		// taken: another window has its number by the time it is ended.
		taken func(owner string) string
		kept  map[string]bool // by owner: whether that one stays
	}{
		"on the Mac":    {},
		"its worker up": {worker: "cf-test"},
		"its worker away": {worker: "cf-test", later: true,
			set: func(t *testing.T, b *bed) { b.away(t) }},
		"its worker drops before the window goes": {worker: "cf-test", later: true,
			set: func(t *testing.T, b *bed) { b.write(t, filepath.Join(b.dir, "drop-before"), "") }},
		"its worker drops after the window went": {worker: "cf-test", later: true, went: true,
			set: func(t *testing.T, b *bed) { b.write(t, filepath.Join(b.dir, "drop-after"), "") }},
		"another has its number": {worker: "cf-test",
			taken: func(string) string { return "@1  someone-elses" }, kept: map[string]bool{"job": true, "terminal": true}},
		"another has its number once its worker is back": {worker: "cf-test", later: true,
			set:   func(t *testing.T, b *bed) { b.away(t) },
			taken: func(string) string { return "@1  someone-elses" }, kept: map[string]bool{"job": true, "terminal": true}},
		"another terminal has its number and name": {worker: "cf-test",
			taken: func(string) string { return "@1 ef567890 " + name }, kept: map[string]bool{"terminal": true}},
		"renamed by hand": {worker: "cf-test", // a job's is known by its name, a terminal's by its mark
			taken: func(owner string) string { return "@1 " + marked[owner] + " renamed" }, kept: map[string]bool{"job": true}},
		"opened before terminals were marked": {worker: "cf-test",
			taken: func(string) string { return "@1  " + name }},
	} {
		t.Run(what, func(t *testing.T) {
			eachOwner(t, func(t *testing.T, owner string) {
				b := newBed(t, owner, c.worker)
				if c.set != nil {
					c.set(t, b)
				}
				if c.taken != nil && !c.later {
					b.windows(t, c.taken(owner), "@2  by-hand")
				}
				got := b.end(t)
				want := state.WindowRecord{Worker: c.worker}
				if c.later {
					want.KillOnReach = "@1"
				}
				if got.Later != c.later || got.Record != want {
					t.Fatalf("later %v, keeps %+v; want %v, %+v", got.Later, got.Record, c.later, want)
				}
				if c.later {
					if w, ok := b.now(); !ok || !w.Left() || w.Open() || !c.went && !(b.has(t, "@1") && b.hasWorktree()) {
						t.Fatalf("while its worker is away: %+v %v, worktree there %v", w, ok, b.hasWorktree())
					}
					if c.taken != nil {
						b.windows(t, c.taken(owner), "@2  by-hand")
					}
					b.back(t)
				}
				if b.has(t, "@1") != c.kept[owner] || !b.has(t, "@2") {
					t.Errorf("window @1 there %v, want %v; the one by hand there %v", b.has(t, "@1"), c.kept[owner], b.has(t, "@2"))
				}
				if b.hasWorktree() != (owner == "job") {
					t.Errorf("worktree there: %v", b.hasWorktree())
				}
				w, ok := b.now()
				if ok != (owner == "job") || w.Left() {
					t.Errorf("on the state file %v, still to end %v", ok, w.Left())
				}
				if left := b.ws.LeftOn("cf-test"); len(left) != 0 {
					t.Errorf("left on the worker: %+v", left)
				}
			})
		})
	}
}

// A closed terminal's worktree goes by the terminal's own rule once its worker is back: one with unsaved work is kept.
func TestAClosedTerminalsUnsavedWorkIsKeptOnceItsWorkerIsBack(t *testing.T) {
	b := newBed(t, "terminal", "cf-test")
	b.write(t, filepath.Join(b.worktree, "new.txt"), "")
	b.away(t)
	b.end(t)
	b.back(t)
	if _, ok := b.now(); ok || b.has(t, "@1") || !b.hasWorktree() {
		t.Errorf("on the state file %v, window there %v, worktree there %v", ok, b.has(t, "@1"), b.hasWorktree())
	}
}

// A terminal whose window never opened has its worktree and branch discarded once its worker is back, whatever is in it.
func TestAnUnopenedWindowsWorktreeIsDiscarded(t *testing.T) {
	b := newBed(t, "terminal", "cf-test")
	b.write(t, filepath.Join(b.worktree, "new.txt"), "")
	b.away(t)
	term, _ := b.ws.Store.Terminal(termID)
	term.Window, term.Pane = "", ""
	got, err := b.ws.End(context.Background(), window.OfTerminal(term), machine.Discard, nil)
	if want := (state.WindowRecord{Worker: "cf-test", KillOnReach: "unopened"}); err != nil || !got.Later || got.Record != want {
		t.Fatalf("%+v, %v; want to keep %+v", got, err, want)
	}
	if _, err := b.ws.Store.UpdateTerminal(termID, func(x *state.Terminal) { x.WindowRecord = got.Record }); err != nil {
		t.Fatal(err)
	}
	b.back(t)
	if _, ok := b.now(); ok || b.hasWorktree() || !b.has(t, "@1") {
		t.Errorf("on the state file %v, worktree there %v, window @1 there %v", ok, b.hasWorktree(), b.has(t, "@1"))
	}
}

// What is still to end on a worker goes with the worker, and is never ended on one added later under its alias. While a
// removal that may still put the worker back is under way, it stays.
func TestWhatIsLeftGoesWithItsWorker(t *testing.T) {
	at := func(d time.Duration) string { return time.Now().UTC().Add(d).Format(time.RFC3339Nano) }
	for what, c := range map[string]struct {
		workers []config.Worker
		keep    bool // its removal is under way
		left    bool
	}{
		"still there":                 {workers: []config.Worker{{Alias: "cf-test", Added: at(-2 * time.Hour)}}, left: true},
		"added before that was kept":  {workers: []config.Worker{{Alias: "cf-test"}}, left: true},
		"removed":                     {workers: []config.Worker{{Alias: "other"}}},
		"being removed":               {keep: true, left: true},
		"removed, and another added":  {workers: []config.Worker{{Alias: "cf-test", Added: at(-time.Minute)}}},
		"another added while removed": {workers: []config.Worker{{Alias: "cf-test", Added: at(-time.Minute)}}, keep: true},
	} {
		for how, forget := range map[string]func(t *testing.T, b *bed){
			"forgotten":           func(_ *testing.T, b *bed) { b.ws.Forget() },
			"as its worker is up": func(t *testing.T, b *bed) { b.back(t) },
		} {
			if c.left && how != "forgotten" {
				continue // it is ended there: TestAWindowEnds
			}
			t.Run(what+", "+how, func(t *testing.T) {
				eachOwner(t, func(t *testing.T, owner string) {
					b := newBed(t, owner, "cf-test")
					b.away(t)
					b.end(t)
					if c.keep {
						defer b.ws.Removals.Keep("cf-test")()
					}
					b.ws.Cfg.Workers = c.workers
					forget(t, b)
					w, ok := b.now()
					if ok != (c.left || owner == "job") || w.Left() != c.left {
						t.Errorf("on the state file %v, still to end %v; want it left %v", ok, w.Left(), c.left)
					}
					if j, _ := b.ws.Store.Job(jobID); owner == "job" && (j.Status != state.Stopped || j.PR != 7 || j.Worker != "cf-test") {
						t.Errorf("the job: %+v", j)
					}
					if !b.has(t, "@1") || !b.hasWorktree() {
						t.Errorf("window there %v, worktree there %v: want both as they were", b.has(t, "@1"), b.hasWorktree())
					}
				})
			})
		}
	}
}

// Once the removal that kept it is over with the worker gone, what was left goes too.
func TestARemovalsEndLetsWhatIsLeftGo(t *testing.T) {
	eachOwner(t, func(t *testing.T, owner string) {
		b := newBed(t, owner, "cf-test")
		b.away(t)
		b.end(t)
		first, second := b.ws.Removals.Keep("cf-test"), b.ws.Removals.Keep("cf-test")
		b.ws.Cfg.Workers = nil
		first()
		first()
		if b.ws.Forget(); len(b.ws.LeftOn("cf-test")) != 1 {
			t.Error("forgotten while another removal is under way")
		}
		second()
		if b.ws.Forget(); len(b.ws.LeftOn("cf-test")) != 0 {
			t.Error("still to end once the removals are over")
		}
	})
}

// A live job and an open terminal use their machine, and say so when it can't be reached. What ended doesn't, whatever
// is still to end there.
func TestWhatUsesAMachine(t *testing.T) {
	jobs := []state.Job{
		{ID: "1", Name: "live", Worker: "mini", Status: state.Working},
		{ID: "2", Name: "waits", Worker: "mini", Status: state.NeedsYou, Window: "@2"},
		{ID: "3", Name: "stopped", Worker: "mini", Status: state.Stopped, KillOnReach: "@3"},
		{ID: "4", Name: "merged", Worker: "mini", Status: state.Merged},
		{ID: "5", Name: "elsewhere", Status: state.Working},
	}
	terminals := []state.Terminal{
		{ID: "a", Name: "open", Worker: "mini", Window: "@4"},
		{ID: "b", Name: "closed", Worker: "mini", KillOnReach: "@5"},
		{ID: "c", Name: "never-opened", Worker: "mini", KillOnReach: "unopened"},
		{ID: "d", Name: "here", Window: "@1"},
	}
	for alias, want := range map[string][]string{
		"mini": {"live", "waits", "terminal open"},
		"":     {"elsewhere", "terminal here"},
		"box":  nil,
	} {
		if got := window.InUse(jobs, terminals, alias); !slices.Equal(got, want) {
			t.Errorf("%q is used by %q, want %q", alias, got, want)
		}
	}
	ws := window.Windows{Reach: &workers.Reach{}}
	ws.Reach.Note("mini", workers.UnreachableError{Msg: "no answer"})
	var away []string
	for _, w := range window.All(jobs, terminals) {
		if since, ok := ws.Away(w); ok && !since.IsZero() {
			away = append(away, w.Name)
		}
	}
	if want := []string{"live", "waits", "open"}; !slices.Equal(away, want) {
		t.Errorf("away: %q, want %q", away, want)
	}
}

// Whether a window tmux lists is the owner's (Is), and whether it is one code-factory knows, so not unknown (Known).
func TestWhichWindowIsIts(t *testing.T) {
	const triage = "widgets-triage-9"
	j := state.Job{ID: jobID, Name: "acme-1", Status: state.Working, Worker: "mini", Window: "@1"}
	stopped := state.Job{ID: jobID, Name: "acme-1", Status: state.Stopped, Worker: "mini", KillOnReach: "@1"}
	term := state.Terminal{ID: termID, Repo: "acme/widgets", Kind: state.TermClaude, Name: name, Worker: "mini", Window: "@1"}
	forIssue := term
	forIssue.Name, forIssue.Issue = triage, 9
	oldForIssue := term // from before triage terminals were named for their issue
	oldForIssue.Issue = 9
	closed := term
	closed.Window, closed.KillOnReach = "", "@1"
	unopened := term
	unopened.Window, unopened.KillOnReach = "", "unopened"
	for what, c := range map[string]struct {
		w         window.Window
		listed    tmux.Window
		is, known bool
	}{
		"a job's":                            {window.OfJob(j), tmux.Window{ID: "@1", Name: "acme-1"}, true, true},
		"a job's, renamed":                   {window.OfJob(j), tmux.Window{ID: "@1", Name: "mine"}, true, true},
		"another number":                     {window.OfJob(j), tmux.Window{ID: "@2", Name: "acme-1"}, false, false},
		"a stopped job's, to end":            {window.OfJob(stopped), tmux.Window{ID: "@1", Name: "acme-1"}, false, true},
		"not a stopped job's":                {window.OfJob(stopped), tmux.Window{ID: "@2", Name: "acme-1"}, false, false},
		"a terminal's by its mark":           {window.OfTerminal(term), tmux.Window{ID: "@1", Name: "mine", Terminal: termID}, true, true},
		"a terminal's by its name":           {window.OfTerminal(term), tmux.Window{ID: "@1", Name: name}, true, true},
		"another's mark":                     {window.OfTerminal(term), tmux.Window{ID: "@1", Name: name, Terminal: "ef567890"}, false, false},
		"no mark, another name":              {window.OfTerminal(term), tmux.Window{ID: "@1", Name: "mine"}, false, false},
		"a triage terminal's by its mark":    {window.OfTerminal(forIssue), tmux.Window{ID: "@1", Name: triage, Terminal: termID}, true, true},
		"a triage terminal's, another's":     {window.OfTerminal(forIssue), tmux.Window{ID: "@1", Name: triage, Terminal: "ef567890"}, false, false},
		"a triage terminal's name alone":     {window.OfTerminal(forIssue), tmux.Window{ID: "@1", Name: triage}, false, true},
		"an old triage terminal's name":      {window.OfTerminal(oldForIssue), tmux.Window{ID: "@1", Name: name}, true, true},
		"a closed terminal's, to end":        {window.OfTerminal(closed), tmux.Window{ID: "@1", Name: name, Terminal: termID}, false, true},
		"nothing of a window that never was": {window.OfTerminal(unopened), tmux.Window{ID: "@1", Name: "mine"}, false, false},
	} {
		if is, known := c.w.Is(c.listed), c.w.Known("mini", c.listed); is != c.is || known != c.known {
			t.Errorf("%s: is it %v, known %v; want %v, %v", what, is, known, c.is, c.known)
		}
		if c.w.Known("", c.listed) {
			t.Errorf("%s: known on another machine", what)
		}
	}
}

// A blank terminal is named for its repo, kind and id; a triage or explain terminal for its repo and issue, and a
// review terminal for its repo and pull request, whole however long the repo's name is.
func TestTerminalName(t *testing.T) {
	long := "acme/" + strings.Repeat("widget-", 8) + "store"
	for _, c := range []struct {
		repo, kind string
		issue, pr  int
		want       string
		explain    string
	}{
		{"acme/widgets", state.TermClaude, 0, 0, "widgets-claude-abcd", ""},
		{"acme/widgets", state.TermShell, 0, 0, "widgets-shell-abcd", ""},
		{"acme/widgets", state.TermClaude, 9, 0, "widgets-triage-9", ""},
		{"acme/widgets", state.TermClaude, 9, 0, "widgets-explain-9", "human"},
		{long, state.TermClaude, 12345, 0, "widget-widget-widget-widge-explain-12345", "waiting"},
		{"acme/wid.gets", state.TermClaude, 9, 0, "wid-gets-triage-9", ""},
		{long, state.TermClaude, 9, 0, "widget-widget-widget-widget-wid-triage-9", ""},
		{long, state.TermClaude, 12345, 0, "widget-widget-widget-widget-triage-12345", ""},
		{"acme/widgets", state.TermClaude, 0, 20, "widgets-review-20", ""},
		{long, state.TermClaude, 0, 12345, "widget-widget-widget-widget-review-12345", ""},
	} {
		got := window.TerminalName(state.Terminal{ID: "abcd1234", Repo: c.repo, Kind: c.kind, Issue: c.issue, Explain: c.explain, PullRequest: c.pr})
		if got != c.want || len(got) > 40 {
			t.Errorf("TerminalName(%q, %q, issue %d, pull request %d) = %q, want %q", c.repo, c.kind, c.issue, c.pr, got, c.want)
		}
	}
}
