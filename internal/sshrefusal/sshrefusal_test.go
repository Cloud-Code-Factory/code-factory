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
