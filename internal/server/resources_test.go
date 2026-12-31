package server_test

import (
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

type use struct {
	CPU    *float64 `json:"cpuPercent"` // none until a second reading
	Memory int64    `json:"memoryBytes"`
}

type resourcesState struct {
	Machine *struct {
		CPUPercent  *float64 `json:"cpuPercent"`
		MemoryUsed  int64    `json:"memoryUsedBytes"`
		MemoryTotal int64    `json:"memoryTotalBytes"`
		Pressure    string   `json:"pressure"`
	} `json:"machine"`
	Jobs []struct {
		ID        string `json:"id"`
		Resources *use   `json:"resources"`
	} `json:"jobs"`
	Terminals []struct {
		ID        string `json:"id"`
		Resources *use   `json:"resources"`
	} `json:"terminals"`
}

func resourcesNow(s *testharness.Server) resourcesState {
	var st resourcesState
	s.GetJSON("/api/state", &st)
	return st
}

// A blank terminal's figures are its pane's whole process tree: a process started under its shell raises its CPU,
// read from the CPU time the tree used between two polls.
func TestBlankTerminalResourceUseCountsItsChildren(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "shell")
	s.WaitFor("the terminal's figures", func() bool {
		st := resourcesNow(s)
		return len(st.Terminals) == 1 && st.Terminals[0].Resources != nil && st.Terminals[0].Resources.Memory > 0
	})
	s.TypeInto(bt.Name, "yes > /dev/null")
	// How much of a core the child gets depends on what else the machine runs, but its shell, waiting for it, uses none:
	// so any CPU will do that goes on for longer than the shell takes to start it. Not on polls in a row: Linux's ps gives
	// CPU time in whole seconds, so a child with less than a core to itself shows none on some.
	busy := 0
	s.WaitFor("the child's CPU in the terminal's figure", func() bool {
		time.Sleep(1100 * time.Millisecond) // a tree's CPU is read over at least a second
		st := resourcesNow(s)
		if len(st.Terminals) == 1 && st.Terminals[0].Resources != nil && st.Terminals[0].Resources.CPU != nil &&
			*st.Terminals[0].Resources.CPU > 1 {
			busy++
		}
		return busy == 3
	})
}

// A running job has its session's figures; once stopped, it has none, not zeros.
func TestJobResourceUseOnlyWhileItsSessionRuns(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	s.WaitFor("the job's figures", func() bool {
		st := resourcesNow(s)
		return len(st.Jobs) == 1 && st.Jobs[0].Resources != nil && st.Jobs[0].Resources.Memory > 0
	})
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.WaitFor("the stopped job's figures gone", func() bool {
		st := resourcesNow(s)
		return len(st.Jobs) == 1 && st.Jobs[0].Resources == nil
	})
}

// The machine's figures: memory at once, CPU from the second poll (it needs two readings). macOS only.
func TestMachineResourceUse(t *testing.T) {
	testharness.Parallel(t)
	if runtime.GOOS != "darwin" {
		t.Skip("machine figures are read on macOS only")
	}
	s, _ := widgets(t, testharness.Options{})
	st := resourcesNow(s)
	if st.Machine == nil || st.Machine.MemoryTotal <= 0 || st.Machine.MemoryUsed <= 0 || st.Machine.Pressure == "" {
		t.Fatalf("machine: %+v", st.Machine)
	}
	s.WaitFor("a machine CPU figure", func() bool {
		m := resourcesNow(s).Machine
		return m != nil && m.CPUPercent != nil && *m.CPUPercent >= 0 && *m.CPUPercent <= 100
	})
}

// The machine's figures are in the state before any config is loaded too: the header shows them on the setup screen.
// macOS only.
func TestMachineResourceUseWithNoConfig(t *testing.T) {
	testharness.Parallel(t)
	if runtime.GOOS != "darwin" {
		t.Skip("machine figures are read on macOS only")
	}
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	if m := resourcesNow(s).Machine; m == nil || m.MemoryTotal <= 0 {
		t.Fatalf("machine with no config: %+v", m)
	}
}

// A worker's figures, read over its connection: its machine's CPU and memory in the state's workerMachines, and
// a job on it has its session's figures, as one on the Mac does. The fake worker runs here, on macOS or Linux.
func TestAWorkersResourceUse(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	type workerState struct {
		WorkerMachines []struct {
			Worker  string `json:"worker"`
			Machine *struct {
				CPUPercent  *float64 `json:"cpuPercent"`
				MemoryUsed  int64    `json:"memoryUsedBytes"`
				MemoryTotal int64    `json:"memoryTotalBytes"`
				Pressure    string   `json:"pressure"`
			} `json:"machine"`
		} `json:"workerMachines"`
	}
	s.WaitFor("the worker's figures, CPU included", func() bool {
		var st workerState
		s.GetJSON("/api/state", &st)
		if len(st.WorkerMachines) != 1 || st.WorkerMachines[0].Worker != "cf-test" {
			return false
		}
		m := st.WorkerMachines[0].Machine
		return m != nil && m.MemoryTotal > 0 && m.MemoryUsed > 0 && m.Pressure != "" && m.CPUPercent != nil
	})
	s.WaitFor("the worker job's figures", func() bool {
		for _, sj := range resourcesNow(s).Jobs {
			if sj.ID == j.ID {
				return sj.Resources != nil && sj.Resources.Memory > 0
			}
		}
		return false
	})
}
