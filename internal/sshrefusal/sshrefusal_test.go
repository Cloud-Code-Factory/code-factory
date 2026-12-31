package sshrefusal

import (
	"strings"
	"testing"
)

func TestOnlySSHsOwnRefusalIsOne(t *testing.T) {
	for name, c := range map[string]struct{ stdout, stderr, reason string }{
		"the rate limit":           {"", "SSH session rejected: rate_limited\n", "rate_limited"},
		"another reason":           {"", "SSH session rejected: too many sessions\r\n", "too many sessions"},
		"after a warning of ssh's": {"", "Warning: added the host key\nSSH session rejected: rate_limited\n", "rate_limited"},
		"with a terminal":          {"", "SSH session rejected: rate_limited\r\nShared connection to box closed.\r\n", "rate_limited"},
		"none given":               {"", "SSH session rejected:\n", "no reason given"},
		"a long one":               {"", "SSH session rejected: " + strings.Repeat("x", 200), strings.Repeat("x", maxReason)},
		"a command that printed":   {"SSH session rejected: rate_limited\n", "", ""},
		"one that printed more":    {"out", "SSH session rejected: rate_limited\n", ""},
		"within a line":            {"", "grep: SSH session rejected: rate_limited\n", ""},
		"not the last word":        {"", "SSH session rejected: rate_limited\nno such file\n", ""},
		"nothing":                  {"", "", ""},
	} {
		got, ok := In(c.stdout, c.stderr)
		if ok != (c.reason != "") || got.Reason != c.reason {
			t.Errorf("%s: %q %v, want %q", name, got.Reason, ok, c.reason)
		}
	}
}

// Begins holds for a refusal however little of it has come, and for nothing a terminal draws.
func TestWhatMayBeARefusalsStart(t *testing.T) {
	for said, want := range map[string]bool{
		"": true, "SSH sess": true, "\r\nSSH session rejected: rate_limited\r\n": true,
		"\x1b[?1049h": false, "SSH keys": false, "S \x1b[H": false,
	} {
		if got := Begins(said); got != want {
			t.Errorf("Begins(%q) = %v", said, got)
		}
	}
}

const flySpent = "This Sprite reached its spend limit of $2.00 for December 2026, so it is stopped. To start it now, an org admin " +
	"can raise the limit above this month's spend, or remove the limit. Otherwise, it can start again on January 1."

// Fly's answer for a Sprite stopped at its spend limit is one too, with its words whole; nothing else much like it is.
func TestASpriteStoppedAtItsSpendLimit(t *testing.T) {
	said := "SSH exec failed: " + flySpent
	for name, c := range map[string]struct {
		stdout, stderr string
		is             bool
	}{
		"Fly's answer":             {"", said + "\n", true},
		"after a warning of ssh's": {"", "Warning: added the host key\n" + said + "\n", true},
		"with a terminal":          {"", said + "\r\nConnection to sprites.dev closed.\r\n", true},
		"a command that printed":   {"out\n", said + "\n", false},
		"on stdout":                {said + "\n", "", false},
		"within a line":            {"", "deploy: " + said + "\n", false},
		"not the last word":        {"", said + "\ngiving up\n", false},
		"without ssh's start":      {"", flySpent + "\n", false},
		"another exec failure":     {"", "SSH exec failed: no such file\n", false},
		"similar words":            {"", "SSH exec failed: This Sprite is near its spend limit\n", false},
	} {
		got, ok := In(c.stdout, c.stderr)
		if ok != c.is || got.SpendLimit != c.is || c.is && got.Reason != flySpent {
			t.Errorf("%s: %+v %v, want %v", name, got, ok, c.is)
		}
	}
	if !Begins("SSH exec failed: This Spr") || !Begins(said) || Begins("SSH exec failed: no such file") {
		t.Error("Begins doesn't tell Fly's answer from another")
	}
}
