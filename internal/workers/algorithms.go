package workers

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// algorithms are what a connection to a worker negotiated, as ssh names them.
type algorithms struct {
	kex, hostKey string
	ciphers      []string // from the worker and to it
}

// algorithmsTimeout bounds the connection algorithms makes.
const algorithmsTimeout = 20 * time.Second

// algorithms reads what a connection to the worker negotiates, from ssh -v; false when it can't be read. It makes a
// connection of its own: a command on the shared one negotiates nothing, so it shows nothing. Never part of Check,
// which every job's start runs.
func (s SSH) algorithms(ctx context.Context, alias string) (algorithms, bool) {
	if s.blocked(ctx, alias) != nil {
		return algorithms{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, algorithmsTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.bin(), append(append([]string{"-v"}, s.args(alias, "")...), "true")...)
	stderr := &firstPart{n: 1 << 20}
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	// Only a connection that got through: behind a ProxyJump, one that failed may show the jump host's algorithms
	// alone. Output past what is kept may lack the worker's too.
	if IsUnreachable(err) || ctx.Err() != nil || cmd.ProcessState == nil || stderr.buf.Len() >= stderr.n {
		return algorithms{}, false
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay) {
		return algorithms{}, false
	}
	return parseAlgorithms(stderr.String())
}

// kexLine is a line of ssh -v's that names a negotiated algorithm. The names are only of the characters ssh's have, as
// what the worker prints ends up in the same output.
var kexLine = regexp.MustCompile(`^debug1: kex: (algorithm|host key algorithm|server->client cipher|client->server cipher): ([A-Za-z0-9@._+-]+)(?:\s|$)`)

// parseAlgorithms reads the last connection's algorithms in ssh -v's output: with ProxyJump the jump host's come first,
// then the worker's. False when it names none.
func parseAlgorithms(out string) (algorithms, bool) {
	var a algorithms
	found := false
	for line := range strings.Lines(out) {
		m := kexLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		found = true
		switch m[1] {
		case "algorithm": // each connection's first
			a = algorithms{kex: m[2]}
		case "host key algorithm":
			a.hostKey = m[2]
		default:
			a.ciphers = append(a.ciphers, m[2])
		}
	}
	return a, found
}

// problem says which of a are outdated on the connection to the worker alias, and how to fix it; false when none is. A
// name it doesn't know isn't. It is more lenient than ssh, which warns of any key exchange that isn't post-quantum:
// many servers still in support have none.
func (a algorithms) problem(alias string) (Problem, bool) {
	var what, settings []string
	if strings.HasPrefix(a.kex, "diffie-hellman-") {
		what, settings = append(what, "key exchange ("+a.kex+")"), append(settings, "KexAlgorithms")
	}
	switch strings.TrimSuffix(a.hostKey, "-cert-v01@openssh.com") {
	case "ssh-dss", "ssh-rsa": // ssh-rsa signs with SHA-1; an RSA key's current signatures are rsa-sha2-*
		what, settings = append(what, "host key algorithm ("+a.hostKey+")"), append(settings, "HostKeyAlgorithms")
	}
	var cbc []string
	for _, c := range a.ciphers {
		if strings.HasSuffix(c, "-cbc") && !slices.Contains(cbc, c) {
			cbc = append(cbc, c)
		}
	}
	if len(cbc) > 0 {
		what, settings = append(what, "cipher ("+strings.Join(cbc, ", ")+")"), append(settings, "Ciphers")
	}
	if len(what) == 0 {
		return Problem{}, false
	}
	them := "it"
	if len(what) > 1 || len(cbc) > 1 {
		them = "them"
	}
	uses := make([]string, len(what))
	for i, w := range what {
		uses[i] = "an outdated " + w
	}
	return Problem{Kind: ProblemEncryption, Outdated: what,
		Text: fmt.Sprintf("The SSH connection to %s uses %s. Update the SSH server on %s, or check ~/.ssh/config for a %s setting that forces %s.",
			alias, list(uses, "and"), alias, list(settings, "or"), them)}, true
}

// list is items as a sentence lists them: "a", "a and b", "a, b and c", with word before the last.
func list(items []string, word string) string {
	n := len(items) - 1
	if n < 1 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:n], ", ") + " " + word + " " + items[n]
}
