package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/relay"
)

// The Relay level (ADR 0012): the console reached at the account's relay hostname through Code Factory's relay. The
// Mac dials the relay tunnel out, so no port opens here; the relay routes each device by SNI and never decrypts, TLS
// ending on the Mac with a key that never leaves it. Its streams are served as any level's connections (ServeLevel),
// behind a guard by the relay hostname alone, each naming its device's address from its PROXY header.
//
// Once up it keeps itself up: it dials the relay again with backoff after the tunnel drops, and at once after
// the Mac wakes; it asks for new tunnel credentials when the token has expired, renews the certificate within
// relay.RenewBefore of its expiry, and starts again at a new relay hostname when the account's changes. It reports one
// status (RelayStatus) through all of it. The other levels, the loopback console and running jobs are never touched.

// relaySetupTimeout bounds turning the Relay level on: the account, the certificate and the tunnel; and each try at
// dialing it again.
const relaySetupTimeout = 30 * time.Second

// The Relay level's defaults: how long it waits before dialing the relay again, at first and at most, and how often it
// checks the account's hostname and the certificate's expiry while it runs.
const (
	DefaultRelayRetry    = time.Second
	DefaultRelayRetryMax = 2 * time.Minute
	DefaultRelayCheck    = time.Hour
)

// sleepCheck is how often the Relay level looks at the wall clock for a jump that says the Mac slept.
const sleepCheck = 5 * time.Second

// RelayStatusFile is where the running code-factory keeps the Relay level's status, in code-factory's folder, for
// `code-factory remote status` (ReadRelayStatus).
const RelayStatusFile = "relay-status.json"

// relayUp is the Relay level while it is on: its server, the listener the server takes the relay's device connections
// from (whichever tunnel is open), and what it keeps the tunnel open with.
type relayUp struct {
	l        *RemoteListener
	srv      *levelServer
	conns    *relayConns
	hostname string
	client   *cloud.Client
	key      *ecdsa.PrivateKey
	cert     atomic.Pointer[tls.Certificate]

	stop context.CancelFunc
	ctx  context.Context
	wake chan struct{}

	mu     sync.Mutex
	tunnel *relay.Tunnel // the tunnel open now; nil while reconnecting
	creds  cloud.Tunnel  // the tunnel credentials last given
}

// close stops the Relay level: its server and live terminals, then its tunnel, which they close through, and its
// keeping them up. It waits a moment at most (term.CloseOver), so it may be called with the listener's mu held.
func (u *relayUp) close() {
	u.stop()
	_ = u.srv.Close()
	u.mu.Lock()
	if u.tunnel != nil {
		_ = u.tunnel.Close()
	}
	u.mu.Unlock()
}

// serveRelay starts the Relay level: the account's relay hostname, the relay key (made the first time) and a
// certificate for it (asked for when there is none, the hostname changed, or it is within relay.RenewBefore of
// expiry), then the tunnel. Any step that fails keeps the level off, the error saying why, Code Factory Cloud's
// reason included (cloud.Error). The caller starts keeping it up (run) once it holds it.
func (l *RemoteListener) serveRelay(ctx context.Context, r config.Remote) (*relayUp, error) {
	ctx, cancel := context.WithTimeout(ctx, relaySetupTimeout)
	defer cancel()
	u := &relayUp{l: l, client: &cloud.Client{Address: r.Relay.Cloud(), Dir: l.Dir}, wake: make(chan struct{}, 1)}
	a, err := u.client.RelayAccount(ctx)
	if err != nil {
		return nil, err
	}
	u.hostname = a.RelayHostname
	if u.key, err = relay.Key(l.Dir); err != nil {
		return nil, fmt.Errorf("the relay key: %w", err)
	}
	if cert, ok := relay.Certificate(l.Dir, u.key, u.hostname, l.now()); ok {
		u.cert.Store(&cert)
	} else if err := u.newCertificate(ctx); err != nil {
		return nil, err
	}
	if u.creds, err = u.client.TunnelCredentials(ctx); err != nil {
		return nil, err
	}
	tun, err := relay.Dial(ctx, u.creds, l.RelayRoots)
	if err != nil {
		return nil, err
	}
	host := u.hostname
	tc := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if !strings.EqualFold(hi.ServerName, host) {
			return nil, errors.New("not the relay hostname")
		}
		return u.cert.Load(), nil
	}}
	g := l.guard(r, 443, host)
	// The relay hands the Mac each device's own address in a PROXY header: X-Forwarded-For is never trusted here,
	// whatever the Internet section says.
	g.Relay, g.TrustForwardedFor = true, false
	u.conns = &relayConns{conns: make(chan net.Conn), done: make(chan struct{})}
	u.srv = l.ServeLevel("Relay", u.conns, g, tc)
	u.tunnel = tun
	u.ctx, u.stop = context.WithCancel(context.Background())
	slog.Info("remote access: the Relay level is up", "hostname", host)
	return u, nil
}

// newCertificate asks Code Factory Cloud for a certificate for the relay hostname, from a request made with the relay
// key, and serves it from now on once it passes relay.CheckCertificate; it is kept for the next start.
func (u *relayUp) newCertificate(ctx context.Context) error {
	csr, err := relay.CertificateRequest(u.key, u.hostname)
	if err != nil {
		return err
	}
	chain, err := u.client.RelayCertificate(ctx, csr)
	if err != nil {
		return err
	}
	cert, err := relay.CheckCertificate(chain, u.key, u.hostname, u.l.now())
	if err != nil {
		return err
	}
	if err := relay.SaveCertificate(u.l.Dir, chain); err != nil {
		return err
	}
	u.cert.Store(&cert)
	return nil
}

// run keeps the Relay level up until it is closed: while the tunnel is open it checks the account and the certificate
// every RelayCheck; once the tunnel drops it dials again with backoff, sooner when the Mac wakes. A new relay
// hostname starts the level again (restartRelay).
func (u *relayUp) run() {
	l := u.l
	go u.watchSleep()
	check := time.NewTicker(l.relayCheck())
	defer check.Stop()
	u.mu.Lock()
	tun := u.tunnel
	u.mu.Unlock()
	for {
		go u.pump(tun)
		l.setRelayStatus(u, RelayStatus{State: RelayConnected, Hostname: u.hostname})
		var lastErr error
	open:
		for {
			select {
			case <-u.ctx.Done():
				return
			case <-tun.Done():
				lastErr = errors.New("the relay tunnel dropped")
				break open
			case <-check.C:
				if u.check() {
					return
				}
			case <-u.wake:
				if err := tun.Ping(10 * time.Second); err != nil {
					lastErr = fmt.Errorf("the relay tunnel didn't survive the Mac's sleep: %w", err)
					break open
				}
			}
		}
		u.setTunnel(nil)
		slog.Warn("remote access: the Relay level reconnects", "error", lastErr.Error())
		for attempt := 0; ; attempt++ {
			l.setRelayStatus(u, relayStatusFor(lastErr, u.hostname))
			if !u.pause(l.relayBackoff(attempt)) {
				return
			}
			var restart bool
			tun, restart, lastErr = u.connect()
			if restart {
				return
			}
			if lastErr == nil {
				break
			}
		}
		u.setTunnel(tun)
		slog.Info("remote access: the Relay level reconnected", "hostname", u.hostname)
	}
}

func (u *relayUp) setTunnel(t *relay.Tunnel) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if t != nil && u.ctx.Err() != nil { // closed meanwhile
		_ = t.Close()
		return
	}
	u.tunnel = t
}

// pause waits d, or less when the Mac wakes; false once the level is closed.
func (u *relayUp) pause(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-u.ctx.Done():
		return false
	case <-t.C:
	case <-u.wake:
	}
	return true
}

// connect dials the relay again: the account first (a new relay hostname starts the level again, restart true), the
// certificate renewed when due, new tunnel credentials when the token expired or the relay refused it.
func (u *relayUp) connect() (tun *relay.Tunnel, restart bool, err error) {
	ctx, cancel := context.WithTimeout(u.ctx, relaySetupTimeout)
	defer cancel()
	if u.hostnameChanged(ctx) {
		return nil, true, nil
	}
	if err := u.renewIfDue(ctx); err != nil {
		slog.Error("remote access: renewing the relay certificate", "error", err.Error())
	}
	u.mu.Lock()
	creds := u.creds
	u.mu.Unlock()
	fresh := false
	if creds.Token == "" || !time.Now().Before(creds.Expires) {
		if creds, err = u.client.TunnelCredentials(ctx); err != nil {
			return nil, false, err
		}
		fresh = true
	}
	tun, err = relay.Dial(ctx, creds, u.l.RelayRoots)
	var refused *cloud.Error
	if err != nil && !fresh && errors.As(err, &refused) && refused.Code != cloud.CodeHostnameInUse {
		// The relay refused the token it was given before: it expired, or was revoked. New ones, once. Not while
		// another Mac holds the hostname: new ones would be refused the same.
		if creds, err = u.client.TunnelCredentials(ctx); err != nil {
			return nil, false, err
		}
		tun, err = relay.Dial(ctx, creds, u.l.RelayRoots)
	}
	u.mu.Lock()
	u.creds = creds
	u.mu.Unlock()
	return tun, false, err
}

// check is the periodic look at the account and the certificate while the tunnel is open: true when the relay
// hostname changed, and the level starts again there.
func (u *relayUp) check() bool {
	ctx, cancel := context.WithTimeout(u.ctx, relaySetupTimeout)
	defer cancel()
	if u.hostnameChanged(ctx) {
		return true
	}
	if err := u.renewIfDue(ctx); err != nil {
		slog.Error("remote access: renewing the relay certificate", "error", err.Error())
	}
	return false
}

// hostnameChanged is whether the account's relay hostname is no longer the one served; when it isn't, the level
// starts again (restartRelay) at the new one. An account that can't be read changes nothing here: the tunnel says why.
func (u *relayUp) hostnameChanged(ctx context.Context) bool {
	a, err := u.client.RelayAccount(ctx)
	if err != nil || strings.EqualFold(a.RelayHostname, u.hostname) {
		return false
	}
	slog.Info("remote access: the relay hostname changed, the Relay level starts again", "from", u.hostname, "to", a.RelayHostname)
	go u.l.restartRelay(u)
	return true
}

// renewIfDue asks for a new certificate when the one served is within relay.RenewBefore of its expiry.
func (u *relayUp) renewIfDue(ctx context.Context) error {
	if c := u.cert.Load(); c != nil && u.l.now().Before(c.Leaf.NotAfter.Add(-relay.RenewBefore)) {
		return nil
	}
	if err := u.newCertificate(ctx); err != nil {
		return err
	}
	slog.Info("remote access: the relay certificate was renewed", "hostname", u.hostname, "expires", u.cert.Load().Leaf.NotAfter)
	return nil
}

// pump hands tun's device connections to the level's server until tun closes.
func (u *relayUp) pump(tun *relay.Tunnel) {
	for {
		c, err := tun.Accept()
		if err != nil {
			return
		}
		select {
		case u.conns.conns <- c:
		case <-u.conns.done:
			c.Close()
			return
		}
	}
}

// watchSleep wakes the level when the wall clock jumps ahead of the time that passed: the Mac slept.
func (u *relayUp) watchSleep() {
	t := time.NewTicker(sleepCheck)
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-u.ctx.Done():
			return
		case now := <-t.C:
			if slept(last, now, sleepCheck) {
				slog.Info("remote access: the Mac woke, the Relay level checks its tunnel")
				u.wakeUp()
			}
			last = now
		}
	}
}

func (u *relayUp) wakeUp() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

// slept is whether the wall clock moved well past every between two ticks: the Mac slept between them, since a
// ticker's monotonic clock stops while it does.
func slept(last, now time.Time, every time.Duration) bool {
	return now.Round(0).Sub(last.Round(0)) > every+30*time.Second
}

// relayConns is the Relay level's listener: the device connections of whichever tunnel is open, so its server
// outlives a tunnel that drops.
type relayConns struct {
	conns chan net.Conn
	once  sync.Once
	done  chan struct{}
}

func (c *relayConns) Accept() (net.Conn, error) {
	select {
	case conn := <-c.conns:
		return conn, nil
	case <-c.done:
		return nil, net.ErrClosed
	}
}

func (c *relayConns) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

func (c *relayConns) Addr() net.Addr { return relayAddr{} }

type relayAddr struct{}

func (relayAddr) Network() string { return "relay" }
func (relayAddr) String() string  { return "the relay tunnel" }

// relayStatusFor is the status after err: down with Code Factory Cloud's reason when it refuses the relay to this
// account, else reconnecting with err.
func relayStatusFor(err error, hostname string) RelayStatus {
	var ce *cloud.Error
	if errors.As(err, &ce) {
		switch ce.Code {
		case cloud.CodeSignedOut, cloud.CodeNoRelay, cloud.CodeLapsed, cloud.CodeHostnameOff:
			return RelayStatus{State: RelayDown, Error: ce.Message, Code: ce.Code, Hostname: hostname}
		}
	}
	return RelayStatus{State: RelayReconnecting, Error: err.Error(), Hostname: hostname}
}

// restartRelay starts the Relay level again in place of u, as at a new relay hostname; the other levels stay as they
// are. A start that fails is tried again by Retry.
func (l *RemoteListener) restartRelay(u *relayUp) {
	l.turn.Lock()
	defer l.turn.Unlock()
	l.mu.Lock()
	if l.relay != u {
		l.mu.Unlock()
		return
	}
	l.relay, l.applied.Relay.Enabled, l.relayRetryAt = nil, false, time.Time{}
	want := l.want
	l.mu.Unlock()
	u.close()
	ctx, cancel := l.cancellable()
	defer cancel()
	err := l.start(ctx, want, true)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = ""
	if err != nil {
		l.err = err.Error()
	}
}

// Wake tells the Relay level the Mac woke from sleep: it checks its tunnel, and dials the relay at once if it is
// reconnecting, whatever its backoff.
func (l *RemoteListener) Wake() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.relayRetryAt = time.Time{}
	if l.relay != nil {
		l.relay.wakeUp()
	}
}

// RelayStatus is the Relay level's one status (RelayStatus's State "" while it is off).
func (l *RemoteListener) RelayStatus() RelayStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.relayStatus
}

// setRelayStatus sets the status, when u is still the Relay level.
func (l *RemoteListener) setRelayStatus(u *relayUp, st RelayStatus) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.relay == u {
		l.setRelayStatusLocked(st)
	}
}

// setRelayStatusLocked sets the status, l.mu held, and keeps it in RelayStatusFile for `code-factory remote status`.
func (l *RemoteListener) setRelayStatusLocked(st RelayStatus) {
	if st == l.relayStatus {
		return
	}
	l.relayStatus = st
	if l.Dir == "" {
		return
	}
	path := filepath.Join(l.Dir, RelayStatusFile)
	if st.State == "" {
		_ = os.Remove(path)
		return
	}
	b, _ := json.Marshal(relayStatusFile{RelayStatus: st, PID: os.Getpid()})
	if err := writeOwnerOnly(l.Dir, RelayStatusFile, b); err != nil {
		slog.Warn("remote access: keeping the Relay level's status", "error", err.Error())
	}
}

type relayStatusFile struct {
	RelayStatus
	PID int `json:"pid"`
}

// ReadRelayStatus is the Relay level's status as the code-factory running from dir last kept it; ok false when none
// runs or its Relay level is off.
func ReadRelayStatus(dir string) (st RelayStatus, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, RelayStatusFile))
	if err != nil {
		return RelayStatus{}, false
	}
	var f relayStatusFile
	if json.Unmarshal(b, &f) != nil || f.PID <= 0 || f.State == "" {
		return RelayStatus{}, false
	}
	if err := syscall.Kill(f.PID, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return RelayStatus{}, false // it stopped without clearing it
	}
	return f.RelayStatus, true
}

// writeOwnerOnly writes b to dir/name, readable by the owner only: to a temporary file, then renamed. Its error names
// dir/name, never the temporary file, whose random name would make each try's error look like a new one to what logs
// only a changed one (RemoteListener.Retry, tunnelCert.refresh).
func writeOwnerOnly(dir, name string, b []byte) (err error) {
	path := filepath.Join(dir, name)
	defer func() {
		var pe *fs.PathError
		var le *os.LinkError
		if errors.As(err, &pe) {
			err = &fs.PathError{Op: "write", Path: path, Err: pe.Err}
		} else if errors.As(err, &le) {
			err = &fs.PathError{Op: "write", Path: path, Err: le.Err}
		}
	}()
	tmp, err := os.CreateTemp(dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (l *RemoteListener) relayCheck() time.Duration {
	if l.RelayCheck > 0 {
		return l.RelayCheck
	}
	return DefaultRelayCheck
}

// relayBackoff is how long the Relay level waits before its attempt-th try at the relay (from 0): doubling from
// RelayRetry up to RelayRetryMax, less up to a quarter at random so many Macs don't come back at once.
func (l *RemoteListener) relayBackoff(attempt int) time.Duration {
	lo, hi := l.RelayRetry, l.RelayRetryMax
	if lo <= 0 {
		lo = DefaultRelayRetry
	}
	if hi <= 0 {
		hi = DefaultRelayRetryMax
	}
	d := lo
	for range min(attempt, 30) {
		if d >= hi {
			break
		}
		d *= 2
	}
	d = min(d, hi)
	if q := int64(d / 4); q > 0 {
		d -= time.Duration(rand.Int64N(q))
	}
	return d
}

func (l *RemoteListener) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// relayAllowed is nil when the account this Mac is signed in to includes the relay; otherwise Code Factory Cloud's
// reason (cloud.CodeSignedOut, cloud.CodeNoRelay, ...), or config.ErrCloudUnavailable while it has no address. Signed
// out, it asks Code Factory Cloud nothing.
func (s RemoteSwitch) relayAllowed(ctx context.Context) error {
	relay := s.Cfg.RemoteAccess().Relay
	if !relay.CloudAvailable() {
		return config.ErrCloudUnavailable
	}
	c := &cloud.Client{Address: relay.Cloud(), Dir: s.dir()}
	_, err := c.RelayAccount(ctx)
	return err
}

// dir is code-factory's folder: Dir, else the listener's.
func (s RemoteSwitch) dir() string {
	if s.Dir == "" && s.Listener != nil {
		return s.Listener.Dir
	}
	return s.Dir
}

// Line is the status as one line, the one `code-factory remote status` prints and the menu bar shows; "" while the
// Relay level is off.
func (st RelayStatus) Line() string {
	switch st.State {
	case RelayConnected:
		return "The Relay level: connected, at https://" + st.Hostname
	case RelayReconnecting:
		return "The Relay level: reconnecting. The last error: " + st.Error
	case RelayDown:
		return "The Relay level: down. " + st.Error
	}
	return ""
}

// RelayStatus is the Relay level's one status: the listener's in the running code-factory (the menu bar, the
// console); in the CLI, the one the running code-factory keeps (ReadRelayStatus). State is "" while it is off.
func (s RemoteSwitch) RelayStatus() RelayStatus {
	if s.Listener != nil {
		return s.Listener.RelayStatus()
	}
	st, _ := ReadRelayStatus(s.dir())
	return st
}

// SetRelay turns the Relay level on or off, leaving the other levels as they are, and applies it to the remote
// listener (when this process has one; the CLI's change a running code-factory takes from the file). Turning it on is
// refused while the Internet level is on (they are alternatives), and, with Code Factory Cloud's reason, while this
// Mac is signed out or its account lacks the relay. Only this machine's own processes call it: the CLI and the menu
// bar (ADR 0003, ADR 0006), and signing out of Code Factory Cloud, which turns it off. Turning it off closes the
// tunnel; the loopback console and running jobs are never touched.
func (s RemoteSwitch) SetRelay(ctx context.Context, on bool) error {
	if on {
		if s.Cfg.RemoteAccess().Internet.Enabled {
			return config.Invalid{Msg: "remote access: the Internet level and the Relay level are alternatives: turn the Internet level off first"}
		}
		if err := s.relayAllowed(ctx); err != nil {
			return err
		}
	}
	if err := s.Cfg.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
		changed := cur.Relay.Enabled != on
		cur.Relay.Enabled = on
		return cur, changed, nil
	}); err != nil {
		return err
	}
	slog.Info("remote access: the Relay level was turned "+map[bool]string{true: "on", false: "off"}[on], "level", s.Cfg.RemoteAccess().Level())
	return s.apply()
}
