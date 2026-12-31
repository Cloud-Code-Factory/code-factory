package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A blank or triage Claude terminal with a prompt on its screen, or whose turn ended on a plain-text question, waits on you, as a job does: Needs you and one
// notification, seen by the screen check alone, since these terminals run without the job hooks.

type waitsState struct {
	Repos []struct {
		SlotsHeld int             `json:"slotsHeld"`
		Auto      bool            `json:"auto"`
		Estimate  json.RawMessage `json:"estimate"`
		Triage    []struct {
			Number   int    `json:"number"`
			Terminal string `json:"terminal"`
			NeedsYou bool   `json:"needsYou"`
		} `json:"triage"`
	} `json:"repos"`
	Jobs      []job `json:"jobs"`
	Terminals []struct {
		ID          string `json:"id"`
		Waiting     string `json:"waiting"`
		WaitKind    string `json:"waitKind"`
		WaitSince   string `json:"waitSince"`
		Unreachable string `json:"unreachable"`
	} `json:"terminals"`
	NeedsYou []terminalWait  `json:"needsYou"`
	Estimate json.RawMessage `json:"estimate"`
}

type terminalWait struct {
	Job      string `json:"job"`
	Terminal string `json:"terminal"`
	Name     string `json:"name"`
	Repo     string `json:"repo"`
	Why      string `json:"why"`
	Since    string `json:"since"`
	WaitKind string `json:"waitKind"`
	Note     string `json:"note"`
}

func waitsNow(t *testing.T, s *testharness.Server) waitsState {
	t.Helper()
	var st waitsState
	s.StateNow(&st)
	return st
}

// waitsFor waits for terminal id's entry in Needs you.
func waitsFor(t *testing.T, s *testharness.Server, id string) terminalWait {
	t.Helper()
	var got terminalWait
	s.WaitFor("the terminal in needs you", func() bool {
		ns := waitsNow(t, s).NeedsYou
		i := slices.IndexFunc(ns, func(n terminalWait) bool { return n.Terminal == id })
		if i >= 0 {
			got = ns[i]
		}
		return i >= 0
	})
	return got
}

func nothingWaits(t *testing.T, s *testharness.Server) {
	t.Helper()
	s.WaitFor("nothing in needs you", func() bool { return len(waitsNow(t, s).NeedsYou) == 0 })
}

// A triage terminal and a plain one, on the Mac and on a worker, each wait on you at every screen a job does, with one
// notification a wait, and stop once it is answered.
func TestAClaudeTerminalWithAPromptNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	for _, c := range []struct{ name, extra, where string }{
		{"plain", ``, "the Mac"},
		{"triage", `,"issue":9`, "the Mac"},
		{"on a worker", `,"issue":9,"worker":"cf-test"`, "cf-test"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s *testharness.Server
			typeInto := func(name, line string) { s.TypeInto(name, line) }
			if strings.Contains(c.extra, "worker") {
				s, _ = onWorker(t, testharness.Options{})
				installSkills(t, filepath.Join(s.Home, ".claude"), "triage")
				typeInto = func(name, line string) { s.TypeIntoWorker(name, line) }
			} else {
				s, _ = widgets(t, testharness.Options{})
			}
			bt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude"`+c.extra+`}`)
			s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
			for i, w := range []struct{ cue, kind, why, note string }{
				{"!ask-quiet", "screen", "a prompt on its screen", ""},
				{"!question", "screen", "a question on its screen", ""},
				{"!plain Want me to open a pull request?", "screen", "a question in its last message", ""},
				{"!trust", "trust", "term-" + bt.ID[:4], "whole repository"},
				{"!first-run", "setup", "first-run setup", c.where},
			} {
				typeInto(bt.Name, w.cue)
				n := waitsFor(t, s, bt.ID)
				if n.Job != "" || n.Name != bt.Name || n.Repo != "acme/widgets" || n.Since == "" || n.WaitKind != w.kind ||
					!strings.Contains(n.Why, w.why) || !strings.Contains(n.Note, w.note) || strings.Contains(n.Note, "job's") {
					t.Errorf("%s: needs you %+v", w.cue, n)
				}
				if ts := waitsNow(t, s).Terminals; len(ts) != 1 || ts[0].Waiting != n.Why || ts[0].WaitKind != w.kind || ts[0].WaitSince != n.Since {
					t.Errorf("%s: terminals %+v", w.cue, ts)
				}
				s.WaitFor("its notification", func() bool { return len(s.Notifications()) == i+1 })
				if got := strings.Join(s.Notifications()[i], " "); !strings.Contains(got, bt.Name+" needs you") || !strings.Contains(got, w.why) {
					t.Errorf("%s: notification %q", w.cue, got)
				}
				typeInto(bt.Name, "1")
				nothingWaits(t, s)
			}
			if n := len(s.Notifications()); n != 5 {
				t.Errorf("%d notifications for 5 waits: %q", n, s.Notifications())
			}
		})
	}
}

// A plain-text question waits until the screen no longer ends on it, across a restart with no second notification. A turn
// that ended any other way, or with background shells or a monitor still running, doesn't wait.
func TestAPlainQuestionWaitsUntilItIsGone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "claude")
	for _, line := range []string{"!plain Why did it fail? A limit, which I raised.", "!plain-shells Shall I merge it once CI passes?",
		"!plain-monitor Shall I merge it when the monitor reports?"} {
		s.TypeInto(bt.Name, line)
		_, msg, _ := strings.Cut(line, " ")
		s.WaitFor("the turn to end", func() bool { return strings.Contains(s.Screen(bt.Name), "⏺ "+msg) })
		time.Sleep(6 * testharness.ScreenCheck)
		if n := waitsNow(t, s).NeedsYou; len(n) != 0 || len(s.Notifications()) != 0 {
			t.Errorf("%s: needs you %+v, notifications %q", line, n, s.Notifications())
		}
	}
	s.TypeInto(bt.Name, "!plain Want me to open a pull request?")
	was := waitsFor(t, s, bt.ID)
	s.WaitFor("its notification", func() bool { return len(s.Notifications()) == 1 })
	s.Restart()
	time.Sleep(6 * testharness.ScreenCheck)
	if now := waitsFor(t, s, bt.ID); now != was {
		t.Errorf("after the restart: %+v, was %+v", now, was)
	}
	s.TypeInto(bt.Name, "!clear")
	nothingWaits(t, s)
	if n := s.Notifications(); len(n) != 1 {
		t.Errorf("notifications: %q", n)
	}
}

// The triage queue's row says its terminal waits.
func TestTheTriageRowSaysItsTerminalNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	s := triageRepo(t, testharness.Options{})
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","issue":9}`)
	row := func(needsYou bool) func() bool {
		return func() bool {
			for _, is := range waitsNow(t, s).Repos[0].Triage {
				if is.Number == 9 {
					return is.Terminal == bt.ID && is.NeedsYou == needsYou
				}
			}
			return false
		}
	}
	s.WaitFor("the triage row", row(false))
	s.TypeInto(bt.Name, "!question")
	s.WaitFor("the triage row to need you", row(true))
	s.TypeInto(bt.Name, "1")
	s.WaitFor("the triage row not to need you", row(false))
}

// A Claude terminal idle at its own prompt isn't waiting, nor is a shell, whatever it prints.
func TestAnIdleClaudeTerminalAndAShellNeverNeedYou(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	claude, shell := openBlank(t, s, "acme/widgets", "claude"), openBlank(t, s, "acme/widgets", "shell")
	s.TypeInto(claude.Name, "!stop Which of these do you want?")
	s.TypeInto(shell.Name, `clear; printf 'Do you want to proceed?\n❯ 1. Yes\n  2. No\nEnter to select\n'`)
	s.WaitFor("the shell to print it", func() bool { return strings.Contains(s.Screen(shell.Name), "\n❯ 1. Yes") })
	time.Sleep(6 * testharness.ScreenCheck)
	if st := waitsNow(t, s); len(st.NeedsYou) != 0 || len(st.Terminals) != 2 {
		t.Errorf("needs you: %+v, terminals %+v", st.NeedsYou, st.Terminals)
	}
	if n := s.Notifications(); len(n) != 0 {
		t.Errorf("notifications: %q", n)
	}
}

// Closing a waiting terminal takes it out of Needs you; so does its session ending, which the screen check sees with
// no page open to read the state (the menu bar's count goes by the state file).
func TestAWaitingTerminalThatEndsLeavesNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	a := openBlank(t, s, "acme/widgets", "claude")
	s.TypeInto(a.Name, "!ask-quiet")
	waitsFor(t, s, a.ID)
	if code, b := s.Post("/api/terminal/close", `{"id":"`+a.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if n := waitsNow(t, s).NeedsYou; len(n) != 0 {
		t.Errorf("closed, still in needs you: %+v", n)
	}

	b := openBlank(t, s, "acme/widgets", "claude")
	s.TypeInto(b.Name, "!ask-quiet")
	waitsFor(t, s, b.ID)
	if _, err := s.Tmux.Run(context.Background(), "kill-window", "-t", "=code-factory:"+b.Name); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the ended terminal to leave the state file", func() bool {
		f, err := os.ReadFile(filepath.Join(s.Dir, "state.json"))
		return err == nil && !strings.Contains(string(f), b.ID)
	})
	nothingWaits(t, s)
}

// A wait notified before a restart isn't notified again, and is as old as it was; the next one is.
func TestARestartDoesNotNotifyAWaitAgain(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "claude")
	s.TypeInto(bt.Name, "!ask-quiet")
	was := waitsFor(t, s, bt.ID)
	s.WaitFor("its notification", func() bool { return len(s.Notifications()) == 1 })
	s.Restart()
	time.Sleep(6 * testharness.ScreenCheck)
	if now := waitsFor(t, s, bt.ID); now != was {
		t.Errorf("after the restart: %+v, was %+v", now, was)
	}
	if n := s.Notifications(); len(n) != 1 {
		t.Errorf("notifications: %q", n)
	}
	s.TypeInto(bt.Name, "1")
	nothingWaits(t, s)
	s.TypeInto(bt.Name, "!ask-quiet")
	s.WaitFor("the next wait's notification", func() bool { return len(s.Notifications()) == 2 })
}

// While its worker can't be reached, a terminal's wait stays as last known, with no notification for the outage, and
// is read again once the worker is back.
func TestAWaitingTerminalOnADroppedWorkerKeepsItsWait(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	s.TypeIntoWorker(bt.Name, "!ask-quiet")
	was := waitsFor(t, s, bt.ID)
	s.WaitFor("its notification", func() bool { return len(s.Notifications()) == 1 })
	s.WorkerDown(true)
	s.WaitFor("its worker to show unreachable", func() bool {
		ts := waitsNow(t, s).Terminals
		return len(ts) == 1 && ts[0].Unreachable != ""
	})
	s.TypeIntoWorker(bt.Name, "1") // answered there meanwhile
	time.Sleep(6 * testharness.ScreenCheck)
	if now := waitsFor(t, s, bt.ID); now != was {
		t.Errorf("while its worker is away: %+v, was %+v", now, was)
	}
	s.WorkerDown(false)
	nothingWaits(t, s)
	if n := s.Notifications(); len(n) != 1 {
		t.Errorf("notifications: %q", n)
	}
}

// Jobs and terminals are one list, the longest waiting first, and a waiting terminal is still no job: no slot, no
// claim, and Auto and the finish estimates as they were.
func TestAWaitingTerminalIsListedWithJobsAndIsNotOne(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	bt := openBlank(t, s, "acme/widgets", "claude")
	before, writes := waitsNow(t, s), len(ghWrites(s))
	s.TypeInto(bt.Name, "!question")
	waitsFor(t, s, bt.ID)
	after := waitsNow(t, s)
	b, a := before.Repos[0], after.Repos[0]
	if a.SlotsHeld != b.SlotsHeld || a.Auto != b.Auto || string(a.Estimate) != string(b.Estimate) ||
		string(after.Estimate) != string(before.Estimate) || len(after.Jobs) != 1 || after.Jobs[0].Status != before.Jobs[0].Status {
		t.Errorf("before %+v\nafter %+v", before, after)
	}
	if n := len(ghWrites(s)); n != writes {
		t.Errorf("%d gh writes for a waiting terminal", n-writes)
	}
	time.Sleep(1100 * time.Millisecond) // the list's times are in seconds
	s.TypeInto(j.Name, "!ask-quiet")
	s.WaitFor("both in needs you, the terminal first", func() bool {
		n := waitsNow(t, s).NeedsYou
		return len(n) == 2 && n[0].Terminal == bt.ID && n[1].Job == j.ID && n[1].Terminal == ""
	})
}
