package tmux

import (
	"strings"
	"testing"
)

// A finished line that says background agents still run: the screen reads idle, but the turn isn't over.
func TestAgentsRunning(t *testing.T) {
	for screen, want := range map[string]bool{
		"✻ Cogitated for 1m 52s · done 11:15 AM · 1 still running\n──────\n❯ \n": true,
		"✻ Worked for 3s · 2 still running\n\n> \n":                              true,
		// The merge skill waits on CI and the Claude review in background shells.
		"✻ Worked for 3s · done 11:15 AM · 2 shells still running\n──────\n❯ \n": true,
		"✻ Worked for 3s · 1 shell still running\n\n> \n":                        true,
		"✻ Worked for 3s · 1 agent, 2 shells still running\n\n> \n":              true,
		"✻ Worked for 3s · 1 agent · 1 shell still running\n\n> \n":              true,
		"✻ Worked for 3s · 1 agent and 2 shells still running\n\n> \n":           true,
		"✻ Worked for 3s · 2 background shells still running\n\n> \n":            true,
		"✻ Worked for 3s · 1 background agent, 1 shell still running\n\n> \n":    true,
		// So is any other type of task, one not known yet too.
		"✻ Baked for 0s · done 4:33 PM · 1 shell, 1 monitor still running\n\n❯ \n":            true,
		"✻ Baked for 0s · done 4:33 PM · 1 monitor still running\n\n❯ \n":                     true,
		"✻ Baked for 0s · 2 monitors still running\n\n❯ \n":                                   true,
		"✻ Worked for 3s · 1 agent, 2 cloud gizmos, and 1 local_widget still running\n\n❯ \n": true,
		// Text that isn't a list of counts isn't background work.
		"✻ Worked for 3s · tests still running\n\n> \n":                  false,
		"✻ Worked for 3s · 1 shell, tests still running\n\n> \n":         false,
		"✻ Worked for 3s · 3 of the tests are still running\n\n> \n":     false,
		"✻ Worked for 3s · 3 files changed, tests still running\n\n> \n": false,
		"✻ Churned for 54s · done 11:11 AM\n──────\n❯ \n":                false,
		"some output\n> ": false,
		// Only the last finished line counts: the agents ended and a later turn finished.
		"✻ Worked for 3s · 1 still running\nagents done\n✻ Churned for 9s · done 11:20 AM\n❯ \n": false,
		// On a narrow pane Claude Code wraps the finished line itself, onto indented lines that capture-pane -J doesn't
		// join: the whole line counts, wherever it breaks.
		"✻ Cogitated for 1m 23s · done 9:06 PM · 1 shell still\n  running\n\n❯ \n":            true,
		"✻ Cogitated for 1m 23s · done 9:06 PM · 1 shell\n  still running\n──────\n❯ \n":      true,
		"✻ Cogitated for 1m 23s · done 9:06 PM ·\n  1 shell still running\n\n> \n":            true,
		"✻ Cogitated for 1m 23s · done 9:06 PM\n  · 2 shells still running\n\n> \n":           true,
		"✻ Worked for 3s · done 11:15 AM · 1\n  agent, 2 shells still running\n\n> \n":        true,
		"✻ Worked for 3s · done 11:15 AM · 1 agent,\n  2 shells still\n  running\n\n> \n":     true,
		"✻ Worked for 3s · done\n  11:15 AM · 1 agent and\n  2 shells\n  still running\n❯ \n": true,
		"✻ Worked for 3s · done 11:15 AM · 1 still\n  running\n\n> \n":                        true,
		"✻ Worked for 3s · done 11:15 AM · 1\n  still running\n\n> \n":                        true,
		"✻ Baked for 0s · done 4:33 PM · 1 shell, 1\n  monitor still running\n\n❯ \n":         true,
		"✻ Baked for 0s · done 4:33 PM · 2 monitors\n  still running\n\n❯ \n":                 true,
		// A wrapped finished line that doesn't end still running.
		"✻ Cogitated for 1m 23s · done\n  9:06 PM\n\n❯ \n":                     false,
		"✻ Worked for 3s · 3 files changed,\n  tests still running\n\n> \n":    false,
		"✻ Worked for 3s · 3 files\n  changed, tests still\n  running\n\n> \n": false,
		// Lines after the finished line that aren't its continuation: the prompt, the input box's rule, a status bar.
		"✻ Worked for 3s · done 11:15 AM\n\n  1 shell still running\n> \n":                  false,
		"✻ Worked for 3s · done 11:15 AM\n> · 1 still running\n":                            false,
		"✻ Worked for 3s · done 11:15 AM\n❯ · 1 still running\n":                            false,
		"✻ Worked for 3s · done 11:15 AM\n──────\n  · 1 shell still running\n":              false,
		"✻ Worked for 3s · done 11:15 AM\n│ · 1 shell still running\n":                      false,
		"✻ Worked for 3s · done 11:15 AM\n──────\n❯ \n──────\n  · 2 shells still running\n": false,
	} {
		if got := agentsRunning(screen); got != want {
			t.Errorf("agentsRunning(%q) = %v, want %v", screen, got, want)
		}
	}
}

func TestCleanText(t *testing.T) {
	for in, want := range map[string]string{
		"  line one\n\n  line two\r\nthree":        "line one line two three",
		"esc\x1b[2Jcleared":                        "esc[2Jcleared",
		"c1\u0085\u009bx":                          "c1x",
		"bidi \u202eevil\u202c ok":                 "bidi evil ok",
		"marks \u200e\u200f\u061c\u2066\u2069done": "marks done",
		"tab\there\x7f":                            "tab here",
		"café 🎉":                                   "café 🎉",
		"stop here;":                               "stop here;",
	} {
		if got, err := CleanText(in); err != nil || got != want {
			t.Errorf("CleanText(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", " \n\t ", "\x1b\x07", strings.Repeat("é", maxText+1)} {
		if got, err := CleanText(in); err == nil {
			t.Errorf("CleanText(%q) = %q, want an error", in, got)
		}
	}
	if _, err := CleanText(strings.Repeat("é", maxText)); err != nil {
		t.Errorf("the most text: %v", err)
	}
	if _, err := CleanText(strings.Repeat("é", maxText+1)); err == nil || !strings.Contains(err.Error(), "4000") {
		t.Errorf("too long: %v", err)
	}
}

func TestScreenState(t *testing.T) {
	filler := strings.Repeat("output\n", 25)
	rule := strings.Repeat("─", 40)
	for screen, want := range map[string]string{
		"":                      StateIdle,
		"some output\n\n❯ \n\n": StateIdle,
		// First-run setup, only at a line's start, and before the theme picker's menu.
		"Choose the text style that looks best with your terminal\n\n❯ 1. Dark mode\n  2. Light mode\n": StateFirstRun,
		"│ Select login method:\n│ ❯ 1. Claude account\n":                                               StateFirstRun,
		" Browser didn't open? Use the url below to sign in\n":                                          StateFirstRun,
		"Paste code here if prompted >\n":                                                               StateFirstRun,
		"Login successful. Press Enter to continue\n":                                                   StateFirstRun,
		"| Use Claude Code's terminal setup?\n❯ 1. Yes, use recommended settings\n":                     StateFirstRun,
		"⏺ The welcome flow ends at \"Select login method\" and then\n\n❯ \n":                           StateIdle,
		"Welcome to Claude Code v2.0.1\n\n❯ \n":                                                         StateIdle,
		// The folder-trust check, only at a line's start, and before the permission rule its option looks like.
		"Accessing workspace:\n\n/x/y\n\n❯ 1. Yes, I trust this folder\n  2. No, exit\n":               StateTrust,
		"│ ❯   1. Yes, I trust this folder\n":                                                          StateTrust,
		"  2. Yes, I trust this folder\n":                                                              StateTrust,
		"❯ 1.  Yes, I trust this folder\n  2.  No, exit\n":                                             StateTrust,
		"+\ttrustCheck = regexp.MustCompile(\"Accessing workspace|Yes, I trust this folder\")\n\n❯ \n": StateIdle,
		// Permission prompts, anywhere in the tail, before the menu rule.
		"Bash command\n\nDo you want to proceed?\n❯ 1. Yes\n  2. No\n": StatePermission,
		"Do you want to make this edit to x.go?\n":                     StatePermission,
		"Do you want to create y.go?\n":                                StatePermission,
		"Do you want to allow this fetch?\n":                           StatePermission,
		"  ❯ 1. Yes\n":                                                 StatePermission,
		// Choice menus.
		"Which one?\n\n❯ 2. Blue\n": StateInput,
		"Enter to select\n":         StateInput,
		"Type something.\n":         StateInput,
		"done\n❯ \n":                StateIdle,
		// What you typed isn't a menu while the input box is drawn, in it or sent above it; a prompt below the box, or
		// one whose own rule stands above its last option, still is.
		"⏺ ok\n" + rule + "\n❯ 1. rename the flag\n" + rule + "\n  ? for shortcuts\n":                               StateIdle,
		rule + "\n❯ 1. rename the flag\n  2. and the test\n" + rule + "\n":                                          StateIdle,
		"❯ 1. Yes, do you want to proceed?\n⏺ ok\n── a name " + rule + "\n❯ \n" + rule + "\n":                       StateIdle,
		"❯ 1. rename it\n── a name " + rule + "\n❯ \n" + rule + "\n":                                                StateIdle,
		"❯ 1. rename it\n✶ Beaming… (6s)\n" + rule + "\n❯ \n" + rule + "\n":                                         StateBusy,
		rule + "\n❯ /model\n" + rule + "\nSelect model\n❯ 1. Opus\n":                                                StateInput,
		"❯ 1. rename it\n" + rule + "\nWhich one?\n  1. Red\n" + rule + "\n❯ 2. Chat about this\n\nEsc to cancel\n": StateInput,
		// Working.
		"⏺ Reading\n\n✶ Flibbertigibbeting… (1m 59s · ↓ 9.3k tokens)\n\n❯ \n": StateBusy,
		"* Beaming… (6s · ↓ 366 tokens)\n":                                    StateBusy,
		"  ✻ Thinking…  (2h 1m)\n":                                            StateBusy,
		"thinking hard (esc to interrupt)\n":                                  StateBusy,
		"✻ Churned for 54s · done 11:11 AM\n\n❯ \n":                           StateIdle,
		"  ⎿  Read… (12 files)\n":                                             StateIdle,
		// The ellipsis follows a word, and only spaces come between it and the time.
		"- … (5m ago)\n":             StateIdle,
		"✶ … (1m 2s)\n":              StateIdle,
		"✶ Saving… done (6s)\n":      StateIdle,
		"✶ Saving… and more… (6s)\n": StateBusy,
		"✶Beaming… (6s)\n":           StateIdle,
		"  ⎿  Interrupted · What should Claude do instead?\n\n❯ \n": StateIdle,
		// A prompt or dialog scrolled above the last 25 lines doesn't count; at the 25th it does.
		"Do you want to proceed?\n❯ 1. Yes\n" + filler:                          StateIdle,
		"Accessing workspace:\n" + filler:                                       StateIdle,
		"Select login method\n" + filler:                                        StateIdle,
		"Do you want to proceed?\n" + strings.Repeat("output\n", 24):            StatePermission,
		"Do you want to proceed?\n" + strings.Repeat("output\n", 24) + "\n\n\n": StatePermission,
	} {
		if got := screenState(screen); got != want {
			t.Errorf("screenState(%q) = %q, want %q", screen, got, want)
		}
	}
}

func TestSendable(t *testing.T) {
	for state, want := range map[string]bool{
		StateIdle: true, StateBusy: true,
		StatePermission: false, StateInput: false, StateTrust: false, StateFirstRun: false,
		StateDead: false, StateGone: false, "": false, "weird": false,
	} {
		if got := sendable(state); got != want {
			t.Errorf("sendable(%q) = %v, want %v", state, got, want)
		}
	}
}
