package workers_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// A worker without node isn't ready: its missing list names node with the plugin's minimum.
func TestAWorkerWithoutNodeIsNotReady(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.remove("box", "node")
	r := f.ssh().Check(context.Background(), "box", accounts)
	if want := []string{"node >=" + plugin.NodeMinimum()}; r.Status != workers.NotReady || !slices.Equal(r.Missing, want) {
		t.Errorf("readiness %s, missing %q, want not ready, %q", r.Status, r.Missing, want)
	}
}

// A node older than the plugin's minimum isn't enough: the missing item gives the version found and the one needed.
func TestAWorkerWithAnOldNodeIsNotReady(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "node", "echo v20.11.1")
	r := f.ssh().Check(context.Background(), "box", accounts)
	want := []string{"node >=" + plugin.NodeMinimum() + " (this is v20.11.1)"}
	if r.Status != workers.NotReady || !slices.Equal(r.Missing, want) {
		t.Errorf("readiness %s, missing %q, want not ready, %q", r.Status, r.Missing, want)
	}
}

// A node that is there but doesn't run (Node's arm64 build without libatomic.so.1) is no node.
func TestANodeThatDoesntRunIsNotReady(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "aarch64", 4)
	f.tool("box", "node", "echo 'error while loading shared libraries: libatomic.so.1' >&2; exit 127")
	r := f.ssh().Check(context.Background(), "box", accounts)
	want := []string{"node >=" + plugin.NodeMinimum() + " (the node there doesn't run)"}
	if r.Status != workers.NotReady || !slices.Equal(r.Missing, want) {
		t.Errorf("readiness %s, missing %q, want not ready, %q", r.Status, r.Missing, want)
	}
}

// A newer node than the minimum is ready, as the minimum itself is (TestReadyWorker).
func TestAWorkerWithANewerNodeIsReady(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "node", "echo v999.1.0")
	if r := f.ssh().Check(context.Background(), "box", accounts); r.Status != workers.Ready {
		t.Errorf("readiness %+v", r)
	}
}

// A repo's tools a worker needs are looked for as the built-in ones are. A worker without one is still ready for the
// other repos; the repo that needs it is named, with the tool, in a warning, and Lacks gives what it lacks.
func TestARepoToolTheWorkerLacks(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "make", "exit 0")
	r := f.ssh().Check(context.Background(), "box", accounts,
		workers.RepoTools{Repo: "acme/api", Tools: []string{"go", "make"}},
		workers.RepoTools{Repo: "acme/web", Tools: []string{"make"}})
	if r.Status != workers.Ready || len(r.Missing) != 0 {
		t.Fatalf("readiness %+v: a repo's tool keeps the whole worker from jobs", r)
	}
	if got := r.Lacks([]string{"go", "make"}); !slices.Equal(got, []string{"go"}) {
		t.Errorf("Lacks(go make) = %q, want [go]", got)
	}
	if got := r.Lacks([]string{"make"}); len(got) != 0 {
		t.Errorf("Lacks(make) = %q, want none", got)
	}
	if got := r.Lacks(nil); len(got) != 0 {
		t.Errorf("Lacks(nil) = %q", got)
	}
	want := "acme/api needs go on box"
	if !slices.ContainsFunc(r.Warnings, func(w string) bool { return strings.HasPrefix(w, want) }) {
		t.Errorf("warnings %q lack %q", r.Warnings, want)
	}
	// It names the setting by its label, which reads as a check, not an install.
	if !slices.ContainsFunc(r.Warnings, func(w string) bool {
		return strings.HasSuffix(w, `(or taken off the repo's "Commands its jobs need on a worker" list)`)
	}) {
		t.Errorf("warnings %q don't name the setting %q", r.Warnings, "Commands its jobs need on a worker")
	}
	for _, w := range r.Warnings {
		if strings.Contains(w, "acme/web") {
			t.Errorf("a warning for a repo with all its tools: %q", w)
		}
	}
}

// A tool the check didn't look for isn't counted as lacking: the job's start checks it.
func TestAToolNotCheckedIsntLacking(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	r := f.ssh().Check(context.Background(), "box", accounts)
	if got := r.Lacks([]string{"go"}); len(got) != 0 {
		t.Errorf("Lacks(go) before any check of go = %q", got)
	}
}

// A tool name that isn't a plain command name never reaches the worker's shell.
func TestAToolNameIsNotRunAsShell(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	r := f.ssh().Check(context.Background(), "box", accounts, workers.RepoTools{Repo: "acme/api", Tools: []string{"go; touch pwned"}})
	if r.Status != workers.Ready {
		t.Fatalf("readiness %+v", r)
	}
	if got := r.Lacks([]string{"go; touch pwned"}); len(got) != 1 {
		t.Errorf("Lacks = %q: a name that can't be a command is lacking", got)
	}
}

// ToolsOf are the tools lists of the repos that may run on workers, those with one.
func TestToolsOf(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{Repos: []config.Repo{
		{Name: "acme/api", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}, WorkerTools: []string{"go", "make"}},
		{Name: "acme/web", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}},
		{Name: "acme/local", NeverUseWorkers: true, WorkerTools: []string{"cargo"}},
	}}
	got := workers.ToolsOf(cfg, nil)
	want := []workers.RepoTools{{Repo: "acme/api", Tools: []string{"go", "make"}}}
	if len(got) != 1 || got[0].Repo != want[0].Repo || !slices.Equal(got[0].Tools, want[0].Tools) {
		t.Errorf("ToolsOf = %+v, want %+v", got, want)
	}
}

// A check is stale once a repo's tools list changed.
func TestMonitorCheckIsStaleWhenToolsChange(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	tools := []workers.RepoTools{{Repo: "acme/api", Tools: []string{"go"}}}
	m := &workers.Monitor{SSH: f.ssh(), Tools: func() []workers.RepoTools { return tools }}
	m.Check(context.Background(), "mini")
	if m.Stale("mini") {
		t.Error("stale right after its check")
	}
	tools = []workers.RepoTools{{Repo: "acme/api", Tools: []string{"go", "make"}}}
	if !m.Stale("mini") {
		t.Error("not stale once the tools changed")
	}
}
