package workers

import (
	"context"
	"errors"
	"net"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
)

// The token in a cloud worker's certificate is revoked when the account's access to cloud workers ends, and nothing here
// is told. The host still lets such a certificate sign in, then closes the connection, so a command's own failure doesn't
// say whether it ran. So the connection is made and tried before a command is sent, with one that does nothing: that one
// may be run again with a new certificate, and the command itself never is.

// cloudOpenTimeout bounds each try of a connection; the caller may wait less.
const cloudOpenTimeout = 90 * time.Second

// opening is a cloud worker's connection being made, for every command waiting for it. err is set before done closes.
type opening struct {
	done chan struct{}
	err  error
}

// closure is how a cloud worker whose host closed its connection is held back from one new certificate after another, until
// a connection to it is good.
type closure struct {
	at   time.Time     // when it last got one
	wait time.Duration // how long after that it gets no other
}

// closedSilently is why a try failed when ssh doesn't say: the host took its session, then closed the connection, which only the
// shared connection's own process, in the background by then, was told.
const closedSilently = "the host closed the connection"

// closedOnce matches what ssh says when the host closes a connection it let in, or refuses the certificate: what a revoked
// token can cause. A host that closes one before that (kex_exchange_identification) says nothing of the token.
var closedOnce = regexp.MustCompile(`(?m)^(Connection to .* closed by remote host|Shared connection to .* closed|` +
	`Failed to connect to new control master|Read from remote host .*|client_loop: send disconnect: .*|` +
	`mux_client_request_(session|alive): (read from master failed|write packet|send fds failed).*|.*Permission denied \(.*\))\.?\s*$`)

// letIn matches what ssh says, at LogLevel VERBOSE, once the host let it in: a connection that ends after that was closed by
// the host, whatever else ssh or the host printed, such as a banner.
var letIn = regexp.MustCompile(`(?m)^Authenticated to .*$`)

// asides matches what ssh says at LogLevel VERBOSE that is no failure.
var asides = regexp.MustCompile(`(?m)^(Authenticated to .*|Transferred: sent .*|Bytes per second: sent .*|` +
	`Warning: Permanently added .* to the list of known hosts\.)\s*$`)

// Connect is nil once a command may be sent to a cloud worker: there is a certificate (Ready), and a shared connection made
// with it that ran a command. When the host closes the connection as it does for a revoked token, it gets another
// certificate, once, and tries again. Otherwise it is why not, as ssh or Code Factory Cloud says it. It is SSH.Certify. Commands
// that come together share one try, which goes on for the others when ctx ends.
func (c *CloudCerts) Connect(ctx context.Context, alias string) error {
	if err := c.Ready(ctx, alias); err != nil {
		return err
	}
	ctl := c.SSH.readyControlDir()
	up := ctl != "" && listening(ctx, c.SSH.controlPath(alias, ctl))
	c.openMu.Lock()
	o := c.opening[alias]
	if o == nil && up {
		c.openMu.Unlock()
		return nil
	}
	// One still being tried listens too, but its host may be about to close it: this waits for the try.
	if o == nil {
		o = &opening{done: make(chan struct{})}
		if c.opening == nil {
			c.opening = map[string]*opening{}
		}
		c.opening[alias] = o
		go func() {
			o.err = c.open(alias)
			c.openMu.Lock()
			delete(c.opening, alias)
			c.openMu.Unlock()
			close(o.done)
		}()
	}
	c.openMu.Unlock()
	select {
	case <-o.done:
		return o.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// listening is whether a shared connection has the socket at path. It asks nothing of the worker.
func listening(ctx context.Context, path string) bool {
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", path)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// open makes and tries alias's connection, and once more with another certificate if the host closed it.
func (c *CloudCerts) open(alias string) error {
	used := fileID(cloudCertPath(c.key()))
	closed, err := c.SSH.tryConnection(alias)
	if closed {
		renewed, why := c.another(alias, used)
		if why != nil {
			return why
		}
		if renewed {
			_, err = c.SSH.tryConnection(alias)
		}
	}
	if err == nil {
		c.openMu.Lock()
		delete(c.closed, alias) // c.replaced still keeps the next from coming at once
		c.openMu.Unlock()
	}
	return err
}

// another gets a certificate in place of the one named used (fileID), whose connection to alias the host closed. It is true
// when there is another now, which a command to another cloud worker, or the CLI, may have got meanwhile, and false when
// it is too soon for one or none could be got. The error is why cloud workers can't be used at all.
func (c *CloudCerts) another(alias, used string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.openMu.Lock()
	was := c.closed[alias] // only alias's own opening, which this is, changes it
	c.openMu.Unlock()
	now := c.now()
	if _, ok := c.current(); ok {
		if fileID(cloudCertPath(c.key())) != used {
			return true, nil
		}
		// Time before was.at is no measure: the clock was set back since.
		within := func(at time.Time, wait time.Duration) bool { since := now.Sub(at); return since >= 0 && since < wait }
		if within(was.at, was.wait) || within(c.replaced, cloudCertRetry) {
			return false, nil
		}
	}
	if err := c.tryWithin(context.Background(), cloudCertRetryNone); err != nil {
		if why := c.refused(); why != "" {
			return false, errors.New(why)
		}
		return false, nil // logged; what ssh said is why the worker can't be reached
	}
	c.replaced = now
	c.openMu.Lock()
	defer c.openMu.Unlock()
	if c.closed == nil {
		c.closed = map[string]closure{}
	}
	c.closed[alias] = closure{at: now, wait: min(max(cloudCertRetry, 2*was.wait), cloudCertRetryMax)}
	return true, nil
}

// tryConnection makes alias's shared connection, unless there is one, and runs a command on it that does nothing. The error
// is what ssh said when it didn't get through or the worker refused the session. Any other failure is left for the command
// that comes next to meet. closed is whether the host closed the connection as it does for a revoked token.
func (s SSH) tryConnection(alias string) (closed bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), cloudOpenTimeout)
	defer cancel()
	cmd := s.cmd(ctx, alias, "exit 0", false, s.readyControlDir())
	// First, so it is over the operator's own: ssh then says whether it was let in (letIn), and what failed.
	cmd.Args = slices.Insert(cmd.Args, 1, "-o", "LogLevel=VERBOSE")
	stderr := &firstPart{n: 64 << 10}
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second // the shared connection may hold its output open
	err = cmd.Run()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return false, nil
	}
	if ctx.Err() != nil {
		return false, errors.New("no answer in time")
	}
	said := strings.TrimSpace(asides.ReplaceAllString(stderr.String(), ""))
	if _, refused := sshrefusal.In("", said); refused {
		return false, errors.New(said)
	}
	if !IsUnreachable(err) {
		return false, nil
	}
	closed = closedOnce.MatchString(said)
	if !closed && letIn.MatchString(stderr.String()) {
		closed, said = true, strings.TrimSpace(said+"\n"+closedSilently)
	}
	if said == "" {
		said = err.Error()
	}
	return closed, errors.New(said)
}
