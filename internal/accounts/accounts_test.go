package accounts_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
)

// windowsAt is usage windows at these percentages, in Windows' order, none past its reset.
func windowsAt(pct ...float64) []accounts.Window {
	var out []accounts.Window
	for i, p := range pct {
		out = append(out, accounts.Window{Name: accounts.Windows[i], UsedPercentage: p, ResetsAt: time.Now().Add(time.Hour)})
	}
	return out
}

// An account is capped once either window reaches its own cap, and the reason names that cap.
func TestCappedUsesTheAccountsOwnCap(t *testing.T) {
	for _, c := range []struct {
		cap    int
		usage  []float64
		capped bool
	}{
		{85, []float64{84, 10}, false},
		{85, []float64{10, 85}, true},
		{50, []float64{50, 0}, true},
		{50, []float64{49.9, 49}, false},
		{100, []float64{99, 99}, false},
		{100, []float64{100, 0}, true},
	} {
		s := accounts.Status{Name: "work", UsageCap: c.cap, Usage: windowsAt(c.usage...)}
		reason, capped := s.Capped()
		if capped != c.capped {
			t.Errorf("cap %d usage %v: capped %v, want %v", c.cap, c.usage, capped, c.capped)
		}
		if capped && !strings.Contains(reason, "the cap is "+strconv.Itoa(c.cap)+"%") {
			t.Errorf("cap %d: reason %q doesn't name the cap", c.cap, reason)
		}
	}
}

// An account with no cap set has the default, 70%.
func TestCappedDefaultsToSeventy(t *testing.T) {
	if _, capped := (accounts.Status{Usage: windowsAt(69, 0)}).Capped(); capped {
		t.Error("capped at 69% with the default cap")
	}
	reason, capped := (accounts.Status{Usage: windowsAt(70, 0)}).Capped()
	if !capped || !strings.Contains(reason, "the cap is 70%") {
		t.Errorf("at 70%%: %q %v", reason, capped)
	}
}

// The cap's reason says when the window was last reported, so an old reading can be spotted, and when it resets.
func TestCappedSaysWhenTheReadingWasTaken(t *testing.T) {
	at := time.Date(2026, 12, 19, 14, 53, 0, 0, time.Local)
	s := accounts.Status{Usage: []accounts.Window{{Name: "seven_day", UsedPercentage: 71, ResetsAt: at.Add(9*time.Hour + 7*time.Minute), At: at}}}
	reason, capped := s.Capped()
	if !capped || !strings.Contains(reason, "is at 71% as of Dec 19 2:53 PM (the cap is 70%; it resets Dec 20 12:00 AM)") {
		t.Errorf("reason %q, capped %v", reason, capped)
	}
}

// An ended login points to the console's Sign in, never to a command to run.
func TestLoginEndedPointsToSignIn(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for name, st := range map[string]accounts.Status{
		"signed out": {Name: "work", ConfigDir: "/home/me/.claude-work", Checked: now},
		"ended": {Name: "work", ConfigDir: "/home/me/.claude-work", Checked: now, LoggedIn: true,
			LoginEnds: now.Add(-time.Hour)},
		"default signed out": {Checked: now},
	} {
		why, ended := st.LoginEnded(now)
		if !ended {
			t.Fatalf("%s: not ended", name)
		}
		if !strings.Contains(why, "Sign in") || strings.Contains(why, "/login") || strings.Contains(why, "CLAUDE_CONFIG_DIR") {
			t.Errorf("%s: %q, want it to point to Sign in, with no command", name, why)
		}
		if name == "ended" && !strings.Contains(why, "login ended 2026-12-18 11:00 AM UTC:") {
			t.Errorf("%q doesn't say when the login ended", why)
		}
	}
}

// An account signed in by something other than claude.ai is offered Sign in, but its login hasn't ended, so Auto
// doesn't pause for it.
func TestAnotherLoginMethodOffersSignInWithoutEndingTheLogin(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	st := accounts.Status{Name: "work", ConfigDir: "/home/me/.claude-work", Checked: now, LoggedIn: true, Method: "api_key"}
	if _, ended := st.LoginEnded(now); ended {
		t.Error("LoginEnded: true, want false: Auto doesn't pause for the login method")
	}
	why, need := st.SignInNeeded(now)
	if !need || !strings.Contains(why, "Sign in") || !strings.Contains(why, "api_key") {
		t.Errorf("SignInNeeded: %q, %v, want Sign in offered for api_key", why, need)
	}
	st.Method = "claude.ai"
	if why, need := st.SignInNeeded(now); need {
		t.Errorf("claude.ai login: SignInNeeded %q, want none", why)
	}
}

// A settings.json's status line counts only as a command of type command that isn't blank, as written.
func TestStatusLineIn(t *testing.T) {
	for in, want := range map[string]string{
		`{"statusLine":{"type":"command","command":"~/.claude/x.sh --a"}}`: "~/.claude/x.sh --a",
		`{"statusLine":{"type":"static","command":"echo no"}}`:             "",
		`{"statusLine":{"type":"command","command":"  "}}`:                 "",
		`{"model":"opus"}`: "",
		`not json`:         "",
		``:                 "",
	} {
		if got := accounts.StatusLineIn([]byte(in)); got != want {
			t.Errorf("StatusLineIn(%s) = %q, want %q", in, got, want)
		}
	}
}
