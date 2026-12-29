package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Gh runs gh on the Mac with args and returns what it prints, on a failure too; a failure says what gh said on stderr. After
// one for want of a sign-in, the login gh is signed in as is looked up again.
func Gh(ctx context.Context, args ...string) ([]byte, error) {
	out, err := runGh(ctx, args...)
	if isRefused(err) {
		mac.login.expire()
	}
	return out, err
}

// ghSignedOut is gh's exit code when the call needs a sign-in and there is none.
const ghSignedOut = 4

func runGh(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		exitErr, ok := errors.AsType[*exec.ExitError](err)
		if !ok {
			return nil, fmt.Errorf("gh: %w", err)
		}
		signedOut := exitErr.ExitCode() == ghSignedOut
		return out, &callError{name: callName(args), says: msg, signedOut: signedOut,
			refused: signedOut || strings.Contains(msg, "HTTP 401")}
	}
	return out, nil
}

// callError is a call to GitHub that failed, by gh or over HTTP, in gh's words either way.
type callError struct {
	name      string // the call, as callName has it
	says      string
	signedOut bool  // gh has no sign-in
	refused   bool  // for want of a sign-in GitHub takes: gh has none, or GitHub refused it
	cause     error // why GitHub couldn't be asked; nil when it answered
}

func (e *callError) Error() string {
	if e.signedOut {
		return "gh isn't signed in to GitHub on the Mac.\n" + e.says
	}
	return "gh " + e.name + ": " + e.says
}

func (e *callError) Unwrap() error { return e.cause }

func isRefused(err error) bool {
	e, ok := errors.AsType[*callError](err)
	return ok && e.refused
}

// callName is how an error names a gh call: its first two arguments that aren't flags (gh api and its path, without
// the query string), so the panel says which repo and which read failed.
func callName(args []string) string {
	var name []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		a, _, _ = strings.Cut(a, "?")
		if name = append(name, a); len(name) == 2 {
			break
		}
	}
	return strings.Join(name, " ")
}
