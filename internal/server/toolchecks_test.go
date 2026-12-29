package server

import (
	"reflect"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// lastChecks are workers' last checks. Any call but Last panics: a worker is checked, and a sleeping one woken.
type lastChecks struct {
	WorkerChecker
	last map[string]workers.Readiness
}

func (l lastChecks) Last(alias string) (workers.Readiness, bool) {
	r, ok := l.last[alias]
	return r, ok
}

// What a repo's workers have of its tools is what their last checks found, an asleep Sprite's too, and asks nothing of
// any. A cloud worker counts only while the repo may use one.
func TestToolChecksAskNoWorker(t *testing.T) {
	s := New(&config.Config{Workers: []config.Worker{{Alias: "sprite"}, {Alias: "new"}, {Alias: "cloud", Cloud: &config.CloudWorker{}}}}, nil, nil)
	s.Workers = lastChecks{last: map[string]workers.Readiness{
		"sprite": {Status: workers.Asleep, LastStatus: workers.Ready, OS: "linux", Arch: "amd64", Tools: map[string]bool{"just": false}, Common: map[string]bool{"make": true}},
		"cloud":  {Status: workers.Ready, OS: "linux", Arch: "amd64", Tools: map[string]bool{"just": false}, Common: map[string]bool{"make": true}},
	}}
	repo := config.Repo{Name: "acme/web", WorkerTools: []string{"just"}}
	for appMissing, lack := range map[bool][]string{true: {"sprite"}, false: {"sprite", "cloud"}} {
		want := &workers.ToolChecks{Have: []string{}, Tools: map[string]workers.ToolCheck{
			"just": {NeedsCommand: lack, NotChecked: []string{"new"}}, "make": {NotChecked: []string{"new"}}}}
		if got := toolChecks(s.toolsOnWorkers(), repo, appMissing); !reflect.DeepEqual(got, want) {
			t.Errorf("app missing %v: %+v, want %+v", appMissing, got, want)
		}
	}
}
