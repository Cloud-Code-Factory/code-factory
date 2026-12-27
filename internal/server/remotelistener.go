package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
)

// RemoteListener is the second listener, for remote access (ADR 0003): Apply starts, moves or stops it to match the
// config's remote block. Each level listens on its own port: the LAN level over plain HTTP, the Internet level over
// TLS only. Both serve Server behind a RemoteGuard of their own; the loopback listener never changes.
type RemoteListener struct {
	Server *Server
	Dir    string // the remote token's folder, beside the local token; the Internet level's certificate cache in it
	// Bind is the address it listens on, without the port: "" is every interface, the guard admitting only LAN
	// peers by LAN names (the addresses change as the network does, so it doesn't bind them one by one). The Internet
	// level with trustForwardedFor listens on loopback whatever it is.
	Bind   string
	Notify notify.Notifier // the new-device notification
	// BindRetry is how long Apply keeps trying the levels' ports while something has them (the old listener still
	// closing, a second process starting), both levels at once, so a whole Apply waits about this long at most; 0 is
	// DefaultBindRetry.
	BindRetry time.Duration
	// IdleTimeout is how long a level's listener keeps a connection that is idle between requests before closing it;
	// 0 is DefaultIdleTimeout. A live terminal's WebSocket is no longer a request, so it isn't idle in this sense.
	IdleTimeout time.Duration
	// RelayRoots are the CAs the relay's own certificate is verified against when the Relay level dials it; nil: the
	// system's. A test's fake relay sets its own.
	RelayRoots *x509.CertPool
	// Now is the clock the relay certificate's validity and renewal are judged by; nil: time.Now.
	Now func() time.Time
	// RelayRetry and RelayRetryMax are how long the Relay level waits before dialing the relay again, at first and at
	// most, doubling in between; RelayCheck is how often it checks the account's relay hostname and the certificate's
	// expiry while the tunnel is open. 0 is DefaultRelayRetry, DefaultRelayRetryMax and DefaultRelayCheck. Set them
	// before the level starts.
	RelayRetry, RelayRetryMax, RelayCheck time.Duration

	signIns SignIns // what its guards remember of addresses, kept across Apply

	// turn is held through an Apply, a Retry or a Close, binds and their retries included; mu guards only the fields
	// below, so Level, Links and Err never wait on a port.
	turn   sync.Mutex
	mu     sync.Mutex
	cancel context.CancelFunc // ends the running Apply's bind retries, so Close doesn't wait them out; nil: none runs
	// closing counts the Closes under way: a start that took its turn before Close asked (cancellable) begins already
	// ended, since its cancel func wasn't there yet for Close to call.
	closing int
	want    config.Remote // the block last applied: Retry brings up its levels that didn't start
	applied config.Remote // what listens now, a level that didn't start off in it; zero: nothing
	err     string        // why a level didn't start; "" when all did
	// lanLeft and internetLeft are the addresses a level that started left out (::1 without IPv6), as Notice says them.
	lanLeft, internetLeft []string
	lan                   *levelServer
	internet              *levelServer
	relay                 *relayUp // the Relay level (remoterelay.go)
	// tunnel is the certificate the Internet level listening serves a tunnel, when code-factory makes it (tunnelcert.go);
	// tunnelNotice says a new CA was made for it, "" when none was.
	tunnel       *tunnelCert
	tunnelNotice string
	// relayStatus is the Relay level's one status; relayErr why it last didn't start, relayTries how many times in a
	// row, and relayRetryAt when Retry may try it again.
	relayStatus  RelayStatus
	relayErr     error
	relayTries   int
	relayRetryAt time.Time

	retryTurn func() // a test's: called by Retry once it holds turn (OnRetryTurn)
}

// DefaultBindRetry is how long Apply keeps trying a port in use.
const DefaultBindRetry = 5 * time.Second

// DefaultIdleTimeout is how long the remote listener keeps a connection idle between requests, so idle connections
// from the Internet don't pile up.
const DefaultIdleTimeout = 2 * time.Minute

// maxRemoteHeaderBytes caps a request's headers at the remote listener; past it the answer is 431.
const maxRemoteHeaderBytes = 64 << 10

// Apply makes the remote listener match r: nothing listens beyond loopback while it is off. Running jobs and the
// loopback listener are never touched. A level that listens and whose config r doesn't change keeps running (the
// relay tunnel stays open when only the LAN level stops, say); the others stop and start again. A level that can't
// start (the port taken, no hostname, no certificate) stays off, the error saying why; the other one starts all the
// same. A port in use is tried again for BindRetry first, and a level that still didn't start is tried again by Retry.
func (l *RemoteListener) Apply(r config.Remote) error {
	l.turn.Lock()
	defer l.turn.Unlock()
	ctx, cancel := l.cancellable()
	defer cancel()
	l.mu.Lock()
	same := reflect.DeepEqual(r, l.applied) && l.runningLocked() == r.On()
	if !same {
		l.closeChangedLocked(r)
	} else {
		// Everything r asks for already listens (a level that didn't start is one r now turns off): Retry must not
		// bring back a level of the block applied before.
		l.err = ""
	}
	l.want = r
	l.mu.Unlock()
	if same {
		return nil
	}
	err := l.start(ctx, r, false)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = ""
	if err != nil {
		l.err = err.Error()
	}
	return err
}

// given is whether r is the block last applied, whether or not its levels all started.
func (l *RemoteListener) given(r config.Remote) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return reflect.DeepEqual(r, l.want)
}

// Retry starts again the levels of the block last applied that didn't start, one try at each port, leaving a level
// that is up alone. It logs only when the reason changes or the level comes up, so a port that stays taken isn't
// logged on every try. RemoteSwitch.Sync calls it on each Watch tick while Err isn't empty.
func (l *RemoteListener) Retry() {
	l.turn.Lock()
	defer l.turn.Unlock()
	if l.retryTurn != nil {
		l.retryTurn()
	}
	l.mu.Lock()
	r, prev := l.want, l.err
	l.mu.Unlock()
	if prev == "" || !r.On() {
		return
	}
	// The Relay level's start may wait on Code Factory Cloud and the relay: Close ends it rather than wait it out.
	ctx, cancel := l.cancellable()
	defer cancel()
	err := l.start(ctx, r, true)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = ""
	if err != nil {
		l.err = err.Error()
	}
	switch {
	case l.err == "":
		slog.Info("remote access: every level is up now", "level", l.applied.Level())
	case l.err != prev:
		slog.Error("remote access: a level still didn't start", "error", cloud.LogText(err))
	}
}

// cancellable is a context Close ends, for a start made with l.turn held (Apply, Retry, restartRelay); cancel clears
// it. A Close that came while the start held its turn but before this has ended it already.
func (l *RemoteListener) cancellable() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	l.mu.Lock()
	if l.closing > 0 {
		cancel()
	}
	l.cancel = cancel
	l.mu.Unlock()
	return ctx, func() {
		l.mu.Lock()
		l.cancel = nil
		l.mu.Unlock()
		cancel()
	}
}

// Err is why a level didn't start at the last Apply or Retry (the port in use, a bad certificate); "" when all did.
func (l *RemoteListener) Err() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

// Notice says what a level that started still needs known: the addresses it left out (::1 on a Mac without IPv6), so a
// tunnel pointed at one of them isn't refused with nothing to say why, and a new CA the tunnel must be restarted for;
// "" when there is nothing.
func (l *RemoteListener) Notice() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	notes := append(append([]string(nil), l.lanLeft...), l.internetLeft...)
	if l.tunnel != nil && l.tunnelNotice != "" {
		notes = append(notes, l.tunnelNotice)
	}
	return strings.Join(notes, "; ")
}

// start starts the levels r turns on that don't listen yet, l.turn held: at Apply, after closeChangedLocked, the ones
// whose config changed. The
// levels start side by side, so their bind retries share one BindRetry. quiet is Retry's: one try at each port, its
// failures left to Retry to log; otherwise a port in use is tried again for BindRetry, or until ctx ends (Close).
func (l *RemoteListener) start(ctx context.Context, r config.Remote, quiet bool) error {
	if !r.On() {
		return nil
	}
	if _, err := ReadRemoteToken(l.Dir); err != nil {
		return err
	}
	l.mu.Lock()
	lanUp, internetUp, relayIsUp := l.lan != nil, l.internet != nil, l.relay != nil
	l.mu.Unlock()
	var lan, internet *levelServer
	var tunnel *tunnelCert
	var rel *relayUp
	var lanErr, internetErr, relayErr error
	var lanLeft, internetLeft []string
	var wg sync.WaitGroup
	if r.LAN.Enabled && !lanUp {
		wg.Go(func() {
			lan, lanLeft, lanErr = l.serve(ctx, "LAN", []string{l.Bind}, r.LAN.Port, l.guard(r, r.LAN.Port, ""), nil, quiet)
		})
	}
	if r.Internet.Enabled && !internetUp {
		wg.Go(func() {
			internet, tunnel, internetLeft, internetErr = l.serveInternet(ctx, r, quiet)
			if internetErr != nil && !quiet {
				slog.Error("remote access: the Internet level didn't start", "error", internetErr.Error())
			}
		})
	}
	l.mu.Lock()
	relayWait := quiet && time.Now().Before(l.relayRetryAt) // backing off: Retry is called every few seconds
	if r.Relay.Enabled {
		relayErr = l.relayErr
	}
	l.mu.Unlock()
	if r.Relay.Enabled && !relayIsUp && !relayWait {
		relayErr = nil
		wg.Go(func() {
			rel, relayErr = l.serveRelay(ctx, r)
			if relayErr != nil {
				relayErr = fmt.Errorf("remote access, the Relay level: %w", relayErr)
				if !quiet {
					slog.Error("remote access: the Relay level didn't start", "error", cloud.LogText(relayErr))
				}
			}
		})
	}
	wg.Wait()
	errs := []error{lanErr, internetErr, relayErr}
	l.mu.Lock()
	defer l.mu.Unlock()
	if lan != nil {
		l.lan, l.lanLeft = lan, lanLeft
	}
	if internet != nil {
		l.internet, l.tunnel, l.internetLeft = internet, tunnel, internetLeft
	}
	if rel != nil {
		l.relay, l.relayErr, l.relayTries, l.relayRetryAt = rel, nil, 0, time.Time{}
		l.setRelayStatusLocked(RelayStatus{State: RelayConnected, Hostname: rel.hostname})
		go rel.run()
	} else if r.Relay.Enabled && relayErr != nil && relayErr != l.relayErr {
		l.relayErr = relayErr
		l.relayRetryAt = time.Now().Add(l.relayBackoff(l.relayTries))
		l.relayTries++
		l.setRelayStatusLocked(relayStatusFor(relayErr, ""))
	}
	if lan != nil || internet != nil || rel != nil {
		applied := r
		applied.LAN.Enabled = r.LAN.Enabled && l.lan != nil
		applied.Internet.Enabled = r.Internet.Enabled && l.internet != nil
		applied.Relay.Enabled = r.Relay.Enabled && l.relay != nil
		l.applied = applied
		slog.Info("remote access is on", "level", applied.Level(), "allowTerminal", r.AllowTerminal)
	}
	return errors.Join(errs...)
}

// serveInternet starts the Internet level: TLS only, by r.Internet.Hostname only, with its cert files, else behind a
// tunnel the certificate code-factory signs itself (tunnel, nil otherwise), else a Let's Encrypt one. left are the
// addresses it left out (serve).
func (l *RemoteListener) serveInternet(ctx context.Context, r config.Remote, quiet bool) (srv *levelServer, tunnel *tunnelCert, left []string, err error) {
	in := r.Internet
	if madeByCodeFactory(in) {
		tunnel = &tunnelCert{dir: l.Dir, hostname: in.Hostname, now: l.now, onNewCA: l.newTunnelCA}
	}
	tc, err := internetTLS(l.Dir, in, tunnel)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("remote access, the Internet level: %w", err)
	}
	// The guard holds to the public port, the one in the device's address; the listener takes the one the router
	// forwards it to.
	srv, left, err = l.serve(ctx, "Internet", l.internetBind(in), in.Listen(), l.publicGuard(r), tc, quiet)
	if errors.Is(err, syscall.EADDRINUSE) {
		err = fmt.Errorf("%w (something else on the Mac has port %d: have the router forward port %d to a free "+
			"port here, and set that as the port on the Mac)", err, in.Listen(), in.Port)
	}
	if errors.Is(err, syscall.EACCES) && in.TrustForwardedFor && in.Listen() < 1024 {
		err = fmt.Errorf("%w (behind a tunnel, macOS doesn't let Code Factory listen on a port below 1024: set the port on "+
			"the Mac to a free one, such as 8443, and point the tunnel at it)", err)
	}
	return srv, tunnel, left, err
}

// loopbackBind are the addresses the Internet level listens on when it trusts X-Forwarded-For: only a tunnel or
// proxy on this machine can reach it then, so nobody else can send it the header.
var loopbackBind = []string{"127.0.0.1", "::1"}

// internetBind are the addresses the Internet level listens on: loopback with TrustForwardedFor, else Bind.
func (l *RemoteListener) internetBind(in config.Internet) []string {
	if in.TrustForwardedFor {
		return loopbackBind
	}
	return []string{l.Bind}
}

// publicGuard is the public level's RemoteGuard (publichost.go): by its hostname, on the port in a device's address.
func (l *RemoteListener) publicGuard(r config.Remote) *RemoteGuard {
	hostname, port, _ := publicLevel(r)
	return l.guard(r, port, hostname)
}

// guard is a level's RemoteGuard, on port, by hostname at the public level ("": the LAN level). Each Apply builds
// new ones, sharing the listener's SignIns.
func (l *RemoteListener) guard(r config.Remote, port int, hostname string) *RemoteGuard {
	return &RemoteGuard{Port: port, Hostname: hostname, Dir: l.Dir, AllowTerminal: r.AllowTerminal, Notify: l.Notify,
		SignIns: &l.signIns, TrustForwardedFor: hostname != "" && r.Internet.Enabled && r.Internet.TrustForwardedFor}
}

// serve listens on port at each of hosts behind g, over TLS with tc (nil: plain HTTP). While the port is in use it
// tries again for BindRetry or until ctx ends, unless quiet: then it tries once and logs no failure (start). A host
// after the first that can't be listened on for any other reason (::1 on a Mac without IPv6) is left out, and said in
// left, which Notice shows.
func (l *RemoteListener) serve(ctx context.Context, level string, hosts []string, port int, g *RemoteGuard, tc *tls.Config, quiet bool) (*levelServer, []string, error) {
	wait := l.BindRetry
	if wait <= 0 {
		wait = DefaultBindRetry
	}
	if quiet {
		wait = 0
	}
	var lns []net.Listener
	var addrs, left []string
	for i, h := range hosts {
		addr := net.JoinHostPort(h, strconv.Itoa(port))
		ln, err := listenRetrying(ctx, addr, wait)
		if err != nil && i > 0 && !errors.Is(err, syscall.EADDRINUSE) {
			slog.Warn("remote access: the "+level+" listener left out an address", "address", addr, "error", err.Error())
			left = append(left, fmt.Sprintf("the %s level doesn't listen on %s (%v): point a tunnel at %s instead",
				level, addr, err, net.JoinHostPort(hosts[0], strconv.Itoa(port))))
			continue
		}
		if err != nil {
			for _, ln := range lns {
				_ = ln.Close()
			}
			if !quiet {
				slog.Error("remote access: the "+level+" listener didn't start", "address", addr, "error", err.Error())
			}
			return nil, nil, fmt.Errorf("remote access, the %s level: %w", level, err)
		}
		lns, addrs = append(lns, ln), append(addrs, addr)
	}
	srv := l.serveOn(level, lns, g, tc)
	slog.Info("remote access: the "+level+" level listens", "address", strings.Join(addrs, " "))
	return srv, left, nil
}

// ServeLevel serves a level from ln, a listener handed in rather than a port the remote listener opens itself (a
// relay tunnel's streams, say): each connection it accepts goes through g, over TLS with tc (nil: plain HTTP), to the
// console, as the LAN and Internet levels' do. A connection that is a DeviceConn names its device's address itself.
// Closing the server it returns closes ln and the level's live terminals.
func (l *RemoteListener) ServeLevel(level string, ln net.Listener, g *RemoteGuard, tc *tls.Config) *levelServer {
	return l.serveOn(level, []net.Listener{ln}, g, tc)
}

// serveOn serves a level from lns, whatever opened them, behind g, over TLS with tc (nil: plain HTTP).
func (l *RemoteListener) serveOn(level string, lns []net.Listener, g *RemoteGuard, tc *tls.Config) *levelServer {
	idle := l.IdleTimeout
	if idle <= 0 {
		idle = DefaultIdleTimeout
	}
	// No ReadTimeout or WriteTimeout: they bound a whole request, and would cut off a live terminal's WebSocket and a
	// slow page's requests. The idle time only runs between requests.
	srv := &levelServer{guard: g, s: l.Server, Server: &http.Server{Handler: l.Server.RemoteHandler(g),
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: idle, MaxHeaderBytes: maxRemoteHeaderBytes, TLSConfig: tc,
		ConnContext: withDeviceAddr,
		// OPTIONS * goes to the guard like any request at the Relay level, so its answer has the level's headers too.
		DisableGeneralOptionsHandler: g.Relay}}
	for _, ln := range lns {
		go func() {
			var err error
			if tc != nil {
				err = srv.ServeTLS(ln, "", "")
			} else {
				err = srv.Serve(ln)
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("remote access: the "+level+" listener stopped", "error", err.Error())
			}
		}()
	}
	return srv
}

// listenTCP is how the remote listener opens a port: every level that opens one does it here. The Relay level never
// does.
var listenTCP = net.Listen

// listenRetrying listens on addr, trying again with a short backoff for up to wait while the address is in use, and
// giving up at once with the last "in use" when ctx ends (Close); any other error returns at once.
func listenRetrying(ctx context.Context, addr string, wait time.Duration) (net.Listener, error) {
	deadline := time.Now().Add(wait)
	pause := 25 * time.Millisecond
	for {
		ln, err := listenTCP("tcp", addr)
		if err == nil || !errors.Is(err, syscall.EADDRINUSE) || !time.Now().Before(deadline) {
			return ln, err
		}
		t := time.NewTimer(min(pause, time.Until(deadline)))
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, err
		case <-t.C:
		}
		pause = min(2*pause, 500*time.Millisecond)
	}
}

// Close stops the remote listener as code-factory quits, if it runs; Retry then has nothing to start. An Apply still trying a port in use
// gives up at once, so Close doesn't wait out its retries, and a Relay level's start waiting on Code Factory Cloud
// ends, even one whose turn came just before Close asked (cancellable).
func (l *RemoteListener) Close() {
	l.mu.Lock()
	l.closing++
	if l.cancel != nil {
		l.cancel()
	}
	l.mu.Unlock()
	l.turn.Lock()
	defer l.turn.Unlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closing--
	l.Server.quitting.Store(true)
	defer l.Server.quitting.Store(false)
	l.closeLocked()
}

func (l *RemoteListener) runningLocked() bool {
	return l.lan != nil || l.internet != nil || l.relay != nil
}

func (l *RemoteListener) closeLocked() {
	if l.runningLocked() {
		slog.Info("remote access is off")
	}
	for _, srv := range []*levelServer{l.lan, l.internet} {
		if srv != nil {
			_ = srv.Close()
		}
	}
	if l.relay != nil {
		l.relay.close()
	}
	l.tunnel = nil
	l.lan, l.internet, l.relay, l.applied, l.want, l.err, l.lanLeft, l.internetLeft = nil, nil, nil, config.Remote{}, config.Remote{}, "", nil, nil
	l.relayErr, l.relayTries, l.relayRetryAt = nil, 0, time.Time{}
	l.setRelayStatusLocked(RelayStatus{})
}

// closeChangedLocked stops the levels Apply(r) can't keep: one r turns off, or whose config r changes (its own section,
// or the live terminal, which every level's guard holds to). A level that listens and that r leaves as it is keeps
// running, so narrowing LAN + Relay to Relay closes only the LAN level and the relay tunnel stays open, even while
// Code Factory Cloud is down. With nothing kept it is closeLocked.
func (l *RemoteListener) closeChangedLocked(r config.Remote) {
	old := l.applied
	keepLAN := l.lan != nil && r.LAN.Enabled && lanConfig(r) == lanConfig(old)
	keepInternet := l.internet != nil && r.Internet.Enabled && internetConfig(r) == internetConfig(old)
	keepRelay := l.relay != nil && r.Relay.Enabled && relayConfig(r) == relayConfig(old)
	if !keepLAN && !keepInternet && !keepRelay {
		l.closeLocked()
		return
	}
	if !keepLAN && l.lan != nil {
		_ = l.lan.Close()
		slog.Info("remote access: the LAN level stopped")
	}
	if !keepInternet && l.internet != nil {
		_ = l.internet.Close()
		slog.Info("remote access: the Internet level stopped")
	}
	if !keepRelay {
		if l.relay != nil {
			l.relay.close()
			slog.Info("remote access: the Relay level stopped")
		}
		l.relay, l.relayErr, l.relayTries, l.relayRetryAt = nil, nil, 0, time.Time{}
		l.setRelayStatusLocked(RelayStatus{})
	}
	if !keepLAN {
		l.lan, l.lanLeft = nil, nil
	}
	if !keepInternet {
		l.internet, l.tunnel, l.internetLeft = nil, nil, nil
	}
	applied := r
	applied.LAN.Enabled, applied.Internet.Enabled, applied.Relay.Enabled = keepLAN, keepInternet, keepRelay
	l.applied, l.err = applied, ""
}

// lanConfig, internetConfig and relayConfig are what a running level of each kind was started with, from the block
// applied: a level whose config is the same in the next block keeps running across Apply (closeChangedLocked).
type levelConfig struct {
	LAN           config.LAN
	Internet      config.Internet
	Relay         config.Relay
	AllowTerminal bool
}

func lanConfig(r config.Remote) levelConfig {
	return levelConfig{LAN: r.LAN, AllowTerminal: r.AllowTerminal}
}

func internetConfig(r config.Remote) levelConfig {
	return levelConfig{Internet: r.Internet, AllowTerminal: r.AllowTerminal}
}

func relayConfig(r config.Remote) levelConfig {
	return levelConfig{Relay: r.Relay, AllowTerminal: r.AllowTerminal}
}

// Level is the level listening now, such as LAN; "" when nothing does.
func (l *RemoteListener) Level() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.runningLocked() {
		return ""
	}
	return l.applied.Level()
}

// lanLinkHost is the host a LAN link names: this machine's first LAN IPv4 address, else its .local name.
func lanLinkHost() string {
	for _, ip := range LANAddrs() {
		if ip.Is4() {
			return ip.String()
		}
	}
	return LocalHostName() + ".local"
}

// RemoteLink is one level's remote link: Level is config.LevelLAN, config.LevelInternet or config.LevelRelay.
type RemoteLink struct {
	Level string
	URL   string
}

// Links are the remote links of the levels listening, the LAN one first. The LAN level's is this machine's first LAN
// IPv4 address (else its .local name) and the LAN port, the remote token in the fragment, which a browser never sends
// to a server. The Internet level's is https by its hostname (and its port, unless 443) alone, since a passkey signs
// in there (ADR 0005). With both on there are both: the LAN link is still how a new LAN device signs in.
func (l *RemoteListener) Links() ([]RemoteLink, error) {
	l.mu.Lock()
	applied, on := l.applied, l.runningLocked()
	relayHost := ""
	if l.relay != nil {
		relayHost = l.relay.hostname
	}
	l.mu.Unlock()
	if !on {
		return nil, errors.New("remote access is off")
	}
	var links []RemoteLink
	if applied.LAN.Enabled {
		token, err := ReadRemoteToken(l.Dir)
		if err != nil {
			return nil, err
		}
		links = append(links, RemoteLink{Level: config.LevelLAN,
			URL: fmt.Sprintf("http://%s/#token=%s", net.JoinHostPort(lanLinkHost(), strconv.Itoa(applied.LAN.Port)), token)})
	}
	if applied.Internet.Enabled {
		links = append(links, RemoteLink{Level: config.LevelInternet, URL: "https://" + PublicAddress(applied)})
	}
	if relayHost != "" {
		links = append(links, RemoteLink{Level: config.LevelRelay, URL: "https://" + relayHost})
	}
	return links, nil
}

// PublicHost is the public level's address (where passkeys sign in) while it listens: the relay hostname while the
// Relay level is up, else the Internet level's (PublicAddress); "" when neither is. Passkeys, push notifications, Add a passkey's link and the Remote chip all take it from here.
func (l *RemoteListener) PublicHost() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.relay != nil {
		return publicHost(l.relay.hostname, 443)
	}
	if l.internet == nil {
		return ""
	}
	return PublicAddress(l.applied)
}

// PublicHostname is PublicHost without the port: the passkeys' RP ID, and the hostname push subscriptions are bound to.
func (l *RemoteListener) PublicHostname() string { return HostnameOf(l.PublicHost()) }

// InternetHost is PublicHost by its older name.
func (l *RemoteListener) InternetHost() string { return l.PublicHost() }
