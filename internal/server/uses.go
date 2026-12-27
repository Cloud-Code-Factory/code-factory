package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

// Use is how the module that runs this kind of thing on machines asks for one (uses.Uses.Begin), with a refusal in that
// kind's own words.
func (s *Server) Use(kind uses.Kind) func(machine string) (end func(), err error) {
	return func(machine string) (func(), error) {
		end, err := s.Uses.Begin(machine, kind)
		var why uses.InTheWay
		if errors.As(err, &why) {
			return nil, errors.New(refusedUse(kind, why))
		}
		return end, err
	}
}

// Ends is how each kind of use ends what it has on a worker that was removed (uses.Uses.End).
func (s *Server) Ends() uses.Ends {
	starts := func(kind uses.Kind) func(string) {
		return func(worker string) {
			if s.Jobs != nil {
				s.Jobs.EndStarts(kind, worker)
			}
		}
	}
	installs := func(m *install.Manager) func(string) {
		return func(worker string) {
			if m != nil {
				m.EndOn(worker)
			}
		}
	}
	return uses.Ends{
		uses.Job:      starts(uses.Job),
		uses.Terminal: starts(uses.Terminal),
		uses.CapacityTest: func(worker string) {
			if s.Capacity != nil {
				s.Capacity.EndOn(worker)
			}
		},
		uses.Install: installs(s.Installs),
		uses.Display: installs(s.Displays),
		uses.FirstRun: func(worker string) {
			if s.FirstRuns != nil {
				s.FirstRuns.EndOn(worker)
			}
		},
		// Its code would still sign the removed machine in.
		uses.SignIn: func(worker string) {
			var both sync.WaitGroup
			for _, m := range []*login.Manager{s.Logins, s.GitHubLogins} {
				if m != nil {
					both.Go(func() { m.CancelOn(worker) })
				}
			}
			both.Wait()
		},
	}
}

// notStarted answers a start that err refused: a 404 for a worker that isn't there (any more), a 503 when Code Factory is
// shutting down, and otherwise code.
func notStarted(w http.ResponseWriter, err error, code int) {
	switch {
	case errors.As(err, new(config.NotFound)):
		code = http.StatusNotFound
	case errors.Is(err, install.ErrClosed), errors.Is(err, capacity.ErrClosed), errors.Is(err, login.ErrClosed):
		code = http.StatusServiceUnavailable
	}
	httpError(w, code, err.Error())
}

// refusedUse says why a use of this kind can't begin, and when to try again.
func refusedUse(kind uses.Kind, why uses.InTheWay) string {
	if kind == uses.CapacityTest {
		return refusedTest(why)
	}
	if why.Kind != uses.CapacityTest {
		return why.Error()
	}
	switch kind {
	case uses.Install:
		return "a capacity test is running on " + why.Machine + ": install once it has ended"
	case uses.FirstRun:
		return "a capacity test is running on the worker: open this once it has ended"
	}
	return "a capacity test is running on " + why.Machine + ": try again once it has ended"
}

// refusedTest is refusedUse for a capacity test.
func refusedTest(why uses.InTheWay) string {
	name := "worker " + why.Machine
	if why.Machine == capacity.Mac {
		name = "the Mac"
	}
	if len(why.Open) > 0 {
		return fmt.Sprintf("%s is in use, so its capacity can't be tested now: %s", name, strings.Join(why.Open, ", "))
	}
	switch why.Kind {
	case uses.Job, uses.Terminal, uses.CapacityTest: // a test under way is rejoined, so this one is an earlier one's end
		return fmt.Sprintf("a job or a terminal is starting on %s, or an earlier capacity test is being cleaned up there: try again in a moment", name)
	case uses.Install:
		return "an install is under way on " + why.Machine + ": test it once that has ended"
	case uses.Display:
		return "its wall display is being set up or removed: test it once that has ended"
	case uses.FirstRun:
		return "a first-run terminal is open on " + why.Machine + ": test it once that is closed"
	}
	return why.Error()
}
