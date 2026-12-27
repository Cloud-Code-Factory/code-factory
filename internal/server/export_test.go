package server

import (
	"net"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// SetLoopbackBind swaps the addresses the Internet level listens on with trustForwardedFor, for a test that needs one
// of them to fail as ::1 does on a Mac without IPv6; the returned func puts them back.
func SetLoopbackBind(hosts []string) (restore func()) {
	old := loopbackBind
	loopbackBind = hosts
	return func() { loopbackBind = old }
}

// Routes are the server's routes, each pattern with its rule's name, as handle registered them.
func Routes(s *Server) map[string]string {
	out := map[string]string{}
	for pattern, rl := range s.rules {
		out[pattern] = rl.String()
	}
	return out
}

// CountListens counts the ports the remote listener opens until restore: a test that uses it must not be parallel.
func CountListens() (count func() int, restore func()) {
	var mu sync.Mutex
	n := 0
	old := listenTCP
	listenTCP = func(network, addr string) (net.Listener, error) {
		mu.Lock()
		n++
		mu.Unlock()
		return old(network, addr)
	}
	return func() int { mu.Lock(); defer mu.Unlock(); return n }, func() { listenTCP = old }
}

// OnRetryTurn has l's Retry call f once it holds the remote listener's turn, before it starts anything: a test pauses
// it there.
func OnRetryTurn(l *RemoteListener, f func()) { l.retryTurn = f }

// StaleGitHubApp makes the account's App, as last read, too old to use without reading it again (appFresh).
func StaleGitHubApp(s *Server) {
	s.app.mu.Lock()
	defer s.app.mu.Unlock()
	s.app.at = s.app.at.Add(-2 * appFresh)
}

// AddAddressed and WriteSSHConfigNow are how a worker added by its address is saved, and how the ssh config is written.
func (s *Server) AddAddressed(wk config.Worker) error {
	return s.addAddressed(wk)
}
func (s *Server) WriteSSHConfigNow() error { return s.writeSSHConfig() }

// DimmedAt is whether the summary tells a wall display that asks at now to be dimmed.
func DimmedAt(s *Server, now time.Time) bool { return s.display(now, "").Dimmed }
