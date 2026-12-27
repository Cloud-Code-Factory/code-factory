package server

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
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
