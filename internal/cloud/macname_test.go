package cloud_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The Mac's name is its computer name, trimmed; its hostname when that can't be read or is empty; else none.
func TestMacName(t *testing.T) {
	t.Parallel()
	is := func(name string, err error) func() (string, error) {
		return func() (string, error) { return name, err }
	}
	unreadable := errors.New("unreadable")
	for _, tc := range []struct {
		what               string
		computer, hostname func() (string, error)
		want               string
	}{
		{"the computer name", is("Zoë's Mac mini\n", nil), is("mini.example", nil), "Zoë's Mac mini"},
		{"unreadable", is("", unreadable), is("mini.example", nil), "mini.example"},
		{"an error with output", is("ComputerName: not set\n", unreadable), is(" mini.example ", nil), "mini.example"},
		{"empty", is(" \n", nil), is("mini.example", nil), "mini.example"},
		{"neither", is("", unreadable), is("", unreadable), ""},
		{"both empty", is("", nil), is(" ", nil), ""},
	} {
		name := cloud.NameFrom(func(context.Context) (string, error) { return tc.computer() }, tc.hostname)
		if got := name(context.Background()); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.what, got, tc.want)
		}
	}
}

// A computer name that never comes is given up on soon, for the hostname.
func TestMacNameDoesNotWait(t *testing.T) {
	t.Parallel()
	name := cloud.NameFrom(func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}, func() (string, error) { return "mini.example", nil })
	start := time.Now()
	if got := name(context.Background()); got != "mini.example" {
		t.Errorf("%q", got)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
}

// A sign-in sends the Mac's name as it is, and says which it sent; with none, the request is {} and the sign-in
// finishes all the same.
func TestSignInSendsTheMacsName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Sam's Mac mini", "Zoë’s <b>Büro</b> & 書斎", ""} {
		fake := testharness.StartCloud(t, alice)
		fake.SignInAfter(0)
		c := &cloud.Client{Address: fake.URL, Dir: t.TempDir(), MacName: func(context.Context) string { return name }}
		s, err := c.StartSignIn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if s.MacName != name {
			t.Errorf("the sign-in says it sent %q, want %q", s.MacName, name)
		}
		if _, err := c.FinishSignIn(context.Background(), s); err != nil {
			t.Errorf("%q: %v", name, err)
		}
		body := fake.Requests()[0].Body
		if name == "" {
			if strings.TrimSpace(body) != "{}" {
				t.Errorf("without a name it sent %s", body)
			}
			continue
		}
		var sent map[string]string
		if err := json.Unmarshal([]byte(body), &sent); err != nil || len(sent) != 1 || sent["name"] != name {
			t.Errorf("it sent %s (%v), want the name %q", body, err, name)
		}
	}
}

// What goes in the log never names a Mac: the relay's refusal names the one that holds the relay hostname. Anything
// else is logged as it is.
func TestLogText(t *testing.T) {
	t.Parallel()
	inUse := &cloud.Error{Code: cloud.CodeHostnameInUse, Message: "Your relay hostname is in use by Sam's Mac mini: turn it off there."}
	err := errors.Join(errors.New("the LAN level: port taken"), fmt.Errorf("the Relay level: %w", inUse))
	got := cloud.LogText(err)
	if strings.Contains(got, "Sam") || !strings.Contains(got, "in use by another Mac") || !strings.Contains(got, "port taken") || !strings.Contains(got, "the Relay level: ") {
		t.Errorf("%q", got)
	}
	if got := cloud.LogText(errors.New("port taken")); got != "port taken" {
		t.Errorf("%q", got)
	}
}
