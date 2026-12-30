package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// unreachableSays is why GitHub couldn't be asked, as gh says it.
func unreachableSays(err error) string {
	if e, ok := errors.AsType[*net.DNSError](err); ok {
		return "error connecting to " + e.Name + "\ncheck your internet connection or https://githubstatus.com"
	}
	return err.Error()
}

var ssoURL = regexp.MustCompile(`\burl=([^;]+)`)

// failureSays is what GitHub says in an answer that is a failure, as gh api prints it on stderr.
func failureSays(a answer) string {
	says := messageOf(a.body)
	if says == "" {
		says = fmt.Sprintf("HTTP %d", a.status)
	} else {
		says = fmt.Sprintf("%s (HTTP %d)", says, a.status)
	}
	says = "gh: " + says
	if scope := missingScope(a); scope != "" {
		says += fmt.Sprintf("\ngh: This API operation needs the %q scope. To request it, run:  gh auth refresh -s %[1]s", scope)
	}
	if m := ssoURL.FindStringSubmatch(a.header.Get("X-GitHub-SSO")); m != nil {
		says += "\nAuthorize in your web browser: " + m[1]
	}
	return says
}

func messageOf(body []byte) string {
	var answer struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &answer) // a proxy's page isn't JSON: the status is all there is to say
	return answer.Message
}

// missingScope is the first scope the call takes that the token hasn't got, "" when GitHub doesn't say (a token without
// scopes, such as a fine-grained one) or it has them all.
func missingScope(a answer) string {
	has := a.header.Get("X-Oauth-Scopes")
	if a.status < 400 || a.status > 499 || a.status == 422 || has == "" {
		return ""
	}
	got := map[string]bool{"": true}
	for s := range strings.SplitSeq(has, ",") {
		s = strings.TrimSpace(s)
		got[s] = true
		// A scope covers those under it.
		var under []string
		if s == "repo" {
			under = []string{"repo:status", "repo_deployment", "public_repo", "repo:invite", "security_events"}
		} else if s == "user" {
			under = []string{"read:user", "user:email", "user:follow"}
		} else if of, ok := strings.CutPrefix(s, "admin:"); ok {
			under = []string{"read:" + of, "write:" + of}
		} else if of, ok := strings.CutPrefix(s, "write:"); ok {
			under = []string{"read:" + of}
		}
		for _, u := range under {
			got[u] = true
		}
	}
	for s := range strings.SplitSeq(a.header.Get("X-Accepted-Oauth-Scopes"), ",") {
		if s = strings.TrimSpace(s); !got[s] {
			return s
		}
	}
	return ""
}

// printable is a JSON answer with the control characters a terminal would act on written out (^[ for escape), as gh prints
// it: anyone can put one in an issue's title.
func printable(body []byte) []byte {
	out := make([]byte, 0, len(body))
	for i := 0; i < len(body); {
		if body[i] == '\\' && i+1 < len(body) {
			if body[i+1] == 'u' && i+6 <= len(body) {
				if n, err := strconv.ParseUint(string(body[i+2:i+6]), 16, 16); err == nil && acts(rune(n)) {
					out = append(out, caret(rune(n))...)
					i += 6
					continue
				}
			}
			out = append(out, body[i], body[i+1])
			i += 2
			continue
		}
		r, size := utf8.DecodeRune(body[i:])
		if acts(r) {
			out = append(out, caret(r)...)
		} else {
			out = append(out, body[i:i+size]...)
		}
		i += size
	}
	return out
}

// acts says whether a terminal may act on r: a control character but tab, newline, vertical tab and return.
func acts(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\r':
		return false
	}
	return r < 0x20 || r >= 0x80 && r < 0xa0
}

// caret is a control character written out, inside a JSON string.
func caret(r rune) string {
	c := string('@' + r%0x40%0x20)
	if c == `\` {
		c = `\\`
	}
	return "^" + c
}
