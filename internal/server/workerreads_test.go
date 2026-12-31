package server_test

import (
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// While reads of what a worker's jobs do keep failing though it answers, its card has a warning with why; it goes once
// they work.
func TestAWorkerWhoseReadsKeepFailingSaysSo(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	startOnWorker(t, s)
	warned := func() bool {
		var v struct {
			Workers []struct {
				Readiness *struct {
					Status   string `json:"status"`
					Problems []struct {
						Kind   string `json:"kind"`
						Blocks bool   `json:"blocks"`
						Error  string `json:"error"`
					} `json:"problems"`
				} `json:"readiness"`
			} `json:"workers"`
		}
		s.GetJSON("/api/workers", &v)
		for _, w := range v.Workers {
			if w.Readiness == nil {
				continue
			}
			for _, p := range w.Readiness.Problems {
				if p.Kind == "reads" {
					if p.Blocks || w.Readiness.Status != "ready" || !strings.Contains(p.Error, "No space left on device") {
						t.Errorf("the worker is %s, with %+v", w.Readiness.Status, p)
					}
					return true
				}
			}
		}
		return false
	}
	if warned() {
		t.Error("a warning while its reads work")
	}
	s.WorkerReadsFail(true)
	s.WaitFor("the worker to say its jobs can't be read", warned)
	s.WorkerReadsFail(false)
	s.WaitFor("the warning to go", func() bool { return !warned() })
}
