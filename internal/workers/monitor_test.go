package workers_test

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// overlap runs a check of mini that has looked at the worker, but not ended, while during runs, and is what that check
// itself returned.
func overlap(f *fakeSSH, m *workers.Monitor, during func()) workers.Readiness {
	f.t.Helper()
	held, release := f.holdFirst(m, "")
	done := make(chan workers.Readiness, 1)
	go func() { done <- m.Check(f.t.Context(), "mini") }()
	held()
	during()
	release()
	return <-done
}

// reachable lets ssh through to mini again.
func (f *fakeSSH) reachable() {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.dir, "mini", "unreachable")); err != nil {
		f.t.Fatal(err)
	}
}

// A check that began before a repo's tools changed, and ends after one that began since, changes nothing: the worker
// still lacks the new tool, with the plan to install it.
func TestAnOlderCheckDoesntReplaceANewerOne(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	f.tool("mini", "curl", "exit 0") // what the plan downloads Go with
	var tools atomic.Pointer[[]workers.RepoTools]
	tools.Store(&[]workers.RepoTools{})
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts },
		Tools: func() []workers.RepoTools { return *tools.Load() }, Reach: &workers.Reach{}}
	older := overlap(f, m, func() {
		tools.Store(&[]workers.RepoTools{{Repo: "acme/api", Tools: []string{"go"}}})
		m.Check(t.Context(), "mini")
	})
	if older.Status != workers.Ready || len(older.Problems) != 0 {
		t.Errorf("the older check's own result: %+v", older)
	}
	r, ok := m.Last("mini")
	if !ok || len(r.Problems) != 1 || r.Problems[0].Kind != workers.ProblemRepoTools {
		t.Errorf("last %+v %v, want the newer check's, which lacks go", r, ok)
	}
	if m.Stale("mini") {
		t.Error("stale, though the newer check looked for the tools needed now")
	}
	if p := (workers.Setup{Last: &r}).Plan(); p == nil || p.Go == nil {
		t.Errorf("the install plan: %+v", p)
	}
}

// Which check is kept doesn't depend on what either found: whether the worker was reached is the newer one's too.
func TestAnOlderCheckDoesntChangeWhetherAWorkerIsReached(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ older, newer workers.Status }{
		"the older one didn't get through": {workers.Unreachable, workers.Ready},
		"the newer one didn't get through": {workers.Ready, workers.Unreachable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeSSH(t)
			f.worker("mini", "Linux", "x86_64", 4)
			m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }, Reach: &workers.Reach{}}
			if c.older == workers.Unreachable {
				f.file("mini", "unreachable", "")
			}
			older := overlap(f, m, func() {
				if c.older == workers.Unreachable {
					f.reachable()
				} else {
					f.file("mini", "unreachable", "")
				}
				m.Check(t.Context(), "mini")
			})
			if older.Status != c.older {
				t.Errorf("the older check's own result: %+v", older)
			}
			if r, ok := m.Last("mini"); !ok || r.Status != c.newer {
				t.Errorf("last %+v %v, want %s", r, ok, c.newer)
			}
			if _, _, down := m.Reach.Down("mini"); down != (c.newer == workers.Unreachable) {
				t.Errorf("down %v", down)
			}
		})
	}
}

// A check given up before it ends (the page that asked went away) found nothing: the older one still running is kept.
func TestACheckGivenUpDoesntReplaceAnOlderOne(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }, Reach: &workers.Reach{}}
	overlap(f, m, func() {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if r := m.Check(ctx, "mini"); r.Status == workers.Ready {
			t.Errorf("the check given up: %+v", r)
		}
		if r, ok := m.Last("mini"); ok {
			t.Errorf("the check given up was kept: %+v", r)
		}
	})
	if r, ok := m.Last("mini"); !ok || r.Status != workers.Ready {
		t.Errorf("last %+v %v, want the older check's", r, ok)
	}
}

// A worker forgotten and added again keeps its first check, however many the one before it had, and whether or not a
// check of that one is still running and ends after it.
func TestTheFirstCheckOfAWorkerAddedAgainIsKept(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }, Reach: &workers.Reach{}}
	m.Check(t.Context(), "mini")
	m.Check(t.Context(), "mini")
	m.Forget("mini")
	f.worker("mini", "Linux", "aarch64", 8)
	m.Check(t.Context(), "mini")
	if r, ok := m.Last("mini"); !ok || r.Arch != "arm64" {
		t.Errorf("last %+v %v, want the first check since it was added again", r, ok)
	}
	overlap(f, m, func() {
		m.Forget("mini")
		f.worker("mini", "Linux", "x86_64", 2)
		m.Check(t.Context(), "mini")
	})
	if r, ok := m.Last("mini"); !ok || r.Arch != "amd64" || r.CPUs != 2 {
		t.Errorf("last %+v %v, want the first check since it was added again", r, ok)
	}
}
