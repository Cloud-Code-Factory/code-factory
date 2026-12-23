package server

import (
	"context"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

type readyWorkers struct{}

func (readyWorkers) Test(context.Context, string) workers.Readiness {
	return workers.Readiness{Status: workers.Ready}
}
func (readyWorkers) Check(context.Context, string) workers.Readiness {
	return workers.Readiness{Status: workers.Ready}
}
func (readyWorkers) Last(string) (workers.Readiness, bool) {
	return workers.Readiness{Status: workers.Ready}, true
}
func (readyWorkers) Forget(string) {}

const linuxFigures = "os Linux\ncpu  100 0 100 800 0 0 0 0\nMemTotal: 4000000 kB\nMemAvailable: 3000000 kB\n"

// A state read never waits on a worker: a hung worker holds up only its own background sample, and the read
// serves each worker's last sample, the one that answered at once.
func TestAHungWorkerDoesntDelayTheStateRead(t *testing.T) {
	testharness.Parallel(t)
	cfg := &config.Config{Workers: []config.Worker{{Alias: "quick", SessionsAtOnce: 1}, {Alias: "hung", SessionsAtOnce: 1}}}
	s := New(cfg, nil, nil)
	s.Workers = readyWorkers{}
	release := make(chan struct{})
	defer close(release)
	s.WorkerResources = &resources.Remotes{Run: func(ctx context.Context, alias, _ string) ([]byte, error) {
		if alias == "hung" {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil, ctx.Err()
		}
		return []byte(linuxFigures), nil
	}}
	go s.SampleWorkers(context.Background())

	deadline := time.Now().Add(2 * time.Second)
	for {
		start := time.Now()
		var st State
		s.workerUse(&st)
		if d := time.Since(start); d > 100*time.Millisecond {
			t.Fatalf("the state read took %v with a hung worker", d)
		}
		if len(st.WorkerMachines) == 1 {
			w := st.WorkerMachines[0]
			if w.Worker != "quick" || w.Machine == nil || w.Machine.MemoryTotal != 4000000*1024 || w.Sampled == "" {
				t.Fatalf("served %+v", w)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no sample of the quick worker served: %+v", st.WorkerMachines)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
