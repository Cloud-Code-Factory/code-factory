package workers_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// checks is what the settings of acme/api, listing tools, say, from the last checks on, by worker.
func checks(on map[string]workers.Readiness, tools ...string) *workers.ToolChecks {
	var found []workers.ToolsOn
	for _, alias := range slices.Sorted(func(yield func(string) bool) {
		for a := range on {
			if !yield(a) {
				return
			}
		}
	}) {
		found = append(found, workers.ToolsFound(alias, on[alias]))
	}
	return workers.ToolChecksOf(found, "acme/api", tools)
}

// A tool needs a command of the operator's on a worker that lacks it and where the install plan would have none for it: a
// Mac lacks ways Linux has. One that is only the operator's to run, as sudo asks for a password, needs none.
func TestWhichToolsNeedACommand(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	needs := workers.RepoTools{Repo: "acme/api", Tools: []string{"go", "gofmt", "make", "jq", "cf-test", "just", "docker"},
		Installs: map[string]string{"jq": "get jq", "just": "get just"}}
	check := func(alias string) workers.Readiness { return f.ssh().Check(t.Context(), alias, accounts, needs) }
	f.worker("linux", "Linux", "x86_64", 4)
	f.tool("linux", "apt-get", "exit 0")
	f.tool("linux", "sudo", "exit 1")
	f.tool("linux", "cf-test", "exit 0")
	f.worker("mac", "Darwin", "arm64", 4)
	f.tool("mac", "brew", "exit 0")
	f.worker("other", "Linux", "x86_64", 4) // no package manager Code Factory knows
	linux, mac, other := check("linux"), check("mac"), check("other")
	for name, c := range map[string]struct {
		on   map[string]workers.Readiness
		want map[string][]string
	}{
		"Linux alone":       {map[string]workers.Readiness{"linux": linux}, map[string][]string{"just": {"linux"}}},
		"with a Mac":        {map[string]workers.Readiness{"linux": linux, "mac": mac}, map[string][]string{"make": {"mac"}, "cf-test": {"mac"}, "just": {"linux", "mac"}}},
		"no known packages": {map[string]workers.Readiness{"other": other}, map[string][]string{"make": {"other"}, "jq": {"other"}, "cf-test": {"other"}, "just": {"other"}}},
	} {
		got := checks(c.on, needs.Tools...)
		for _, tool := range needs.Tools {
			if tc, ok := got.Tools[tool]; !ok || !slices.Equal(tc.NeedsCommand, c.want[tool]) || tc.NotChecked != nil {
				t.Errorf("%s: %s is %+v (%v), want a command needed on %q", name, tool, tc, ok, c.want[tool])
			}
		}
	}
}

// Nor does gofmt where a good Go is there without it on the PATH, whether or not the repo lists go too.
func TestGofmtBesideAGoNeedsNoCommand(t *testing.T) {
	f := newFakeSSH(t)
	f.worker("box", "Linux", "aarch64", 4)
	f.tool("box", "go", "echo go version go1.27.0 linux/arm64")
	for _, tools := range [][]string{{"go", "gofmt"}, {"gofmt"}} {
		r := f.ssh().Check(t.Context(), "box", accounts, workers.RepoTools{Repo: "acme/api", Go: "1.27.0", Tools: tools})
		if got := checks(map[string]workers.Readiness{"box": r}, tools...).Tools["gofmt"]; got.NeedsCommand != nil {
			t.Errorf("listing %q: a command needed on %q", tools, got.NeedsCommand)
		}
		if got := lines(workers.Setup{Last: &r}.Plan()); !slices.Equal(got, []string{"gofmt: " + workers.LinkGofmt}) {
			t.Errorf("listing %q: the plan is %q", tools, got)
		}
	}
}

// Another repo's install command serves a tool here too, so none is asked for; where others give different ones, none runs.
// The repo's own is left out of it.
func TestAnotherReposCommandServes(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	needs := func(repo, command string) workers.RepoTools {
		n := workers.RepoTools{Repo: repo, Tools: []string{"just"}}
		if command != "" {
			n.Installs = map[string]string{"just": command}
		}
		return n
	}
	for name, c := range map[string]struct {
		needs []workers.RepoTools
		want  []string
	}{
		"nobody's":                              {[]workers.RepoTools{needs("acme/api", ""), needs("acme/web", "")}, []string{"box"}},
		"its own":                               {[]workers.RepoTools{needs("acme/api", "a"), needs("acme/web", "")}, []string{"box"}},
		"another's":                             {[]workers.RepoTools{needs("acme/api", ""), needs("acme/web", "b")}, nil},
		"both, different":                       {[]workers.RepoTools{needs("acme/api", "a"), needs("acme/web", "b")}, nil},
		"two others' same":                      {[]workers.RepoTools{needs("acme/api", ""), needs("acme/web", "b"), needs("acme/app", "b")}, nil},
		"its own differs from two others' same": {[]workers.RepoTools{needs("acme/api", "a"), needs("acme/web", "b"), needs("acme/app", "b")}, nil},
		"others differ":                         {[]workers.RepoTools{needs("acme/api", ""), needs("acme/web", "b"), needs("acme/app", "c")}, nil},
	} {
		r := f.ssh().Check(t.Context(), "box", accounts, c.needs...)
		if got := checks(map[string]workers.Readiness{"box": r}, "just").Tools["just"].NeedsCommand; !slices.Equal(got, c.want) {
			t.Errorf("%s: a command needed on %q, want %q", name, got, c.want)
		}
	}
}

// Where other repos give different commands for a tool, the plan runs none, not even Code Factory's own: the settings name
// those repos, and ask for no command, as one more wouldn't run either.
func TestOtherReposCommandsDiffer(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	r := f.ssh().Check(t.Context(), "box", accounts,
		workers.RepoTools{Repo: "acme/api", Tools: []string{"just", "go"}, Installs: map[string]string{"just": "a"}},
		workers.RepoTools{Repo: "acme/web", Tools: []string{"just", "go"}, Installs: map[string]string{"just": "b", "go": "b"}},
		workers.RepoTools{Repo: "acme/app", Tools: []string{"just", "go"}, Installs: map[string]string{"just": "c", "go": "c"}})
	got := checks(map[string]workers.Readiness{"box": r}, "just", "go")
	for _, tool := range []string{"just", "go"} {
		if c := got.Tools[tool]; !slices.Equal(c.Differ, []string{"acme/web", "acme/app"}) || c.NeedsCommand != nil {
			t.Errorf("%s: %+v, want only acme/web and acme/app to differ", tool, c)
		}
	}
}

// Every check looks for Go and the common commands, for the settings alone: one missing that no repo lists changes nothing
// else. What a worker was never looked at for is not checked, never lacking.
func TestCommonToolsOnlyInform(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "curl", "exit 0")
	f.tool("box", "make", "exit 0")
	f.tool("box", "go", "exit 0")
	f.worker("mini", "Darwin", "arm64", 4)
	f.tool("mini", "make", "exit 0")
	box, mini := f.ssh().Check(t.Context(), "box", accounts), f.ssh().Check(t.Context(), "mini", accounts)
	if box.Status != workers.Ready || len(box.Problems) != 0 || len(box.Warnings) != 0 || box.Tools != nil || box.Lacks([]string{"jq"}) != nil ||
		(workers.Setup{Last: &box}).Plan() != nil {
		t.Errorf("the common tools the worker lacks count: %+v", box)
	}
	if got := checks(map[string]workers.Readiness{"box": box}).Have; !reflect.DeepEqual(got, []string{"curl", "go", "make"}) {
		t.Errorf("one worker has %q", got)
	}
	both := map[string]workers.Readiness{"box": box, "mini": mini}
	if got := checks(both).Have; !reflect.DeepEqual(got, []string{"make"}) {
		t.Errorf("both workers have %q", got)
	}
	both["new"] = workers.Readiness{}
	got := checks(both, "just")
	if len(got.Have) != 0 || !reflect.DeepEqual(got.Tools["just"], workers.ToolCheck{NotChecked: []string{"box", "mini", "new"}}) ||
		!reflect.DeepEqual(got.Tools["make"], workers.ToolCheck{NotChecked: []string{"new"}}) {
		t.Errorf("with a worker never checked: %+v", got)
	}
	if checks(nil, "just") != nil {
		t.Error("checks with no worker")
	}
}

// Another repo's own tool isn't named among those the workers have, but one typed here has its answer.
func TestAnotherReposTool(t *testing.T) {
	t.Parallel()
	r := workers.Readiness{OS: "linux", Arch: "amd64", Tools: map[string]bool{"just": true, "cargo": false}}
	got := checks(map[string]workers.Readiness{"box": r})
	if len(got.Have) != 0 || !reflect.DeepEqual(got.Tools, map[string]workers.ToolCheck{"just": {}, "cargo": {NeedsCommand: []string{"box"}}}) {
		t.Errorf("%+v", got)
	}
}
