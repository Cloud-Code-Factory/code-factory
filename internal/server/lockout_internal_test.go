package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// The lockout's tables hold only what still counts: a holder's bad tokens are dropped once older than the window,
// and its block once it lapses, on a pass that runs as records are added, so they stay bounded by recent traffic.
func TestLockoutForgetsWhatNoLongerCounts(t *testing.T) {
	testharness.Parallel(t)
	dir := t.TempDir()
	if _, err := ReadRemoteToken(dir); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	g := &RemoteGuard{Port: 7391, Dir: dir, Hosts: func() []string { return []string{"192.168.1.10"} },
		Now: func() time.Time { return now }}
	h := New(&config.Config{}, os.DirFS(t.TempDir()), &Guard{Port: 7390, Token: []byte(strings.Repeat("a", 64))}).RemoteHandler(g)
	bad := func(addr string) int {
		r := httptest.NewRequest("GET", "/api/state", nil)
		r.Host = "192.168.1.10:7391"
		r.RemoteAddr = addr
		r.Header.Set("Origin", "http://192.168.1.10:7391")
		r.Header.Set("Authorization", "Bearer "+strings.Repeat("f", 64))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	sizes := func() (int, int) {
		m := g.signIns()
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.bad), len(m.blocked)
	}

	// One bad token each from many addresses, and one address blocked.
	for i := range 50 {
		bad(fmt.Sprintf("192.168.2.%d:5000", i))
	}
	for range 5 {
		bad("[fd00::1]:5000")
	}
	if b, k := sizes(); b != 50 || k != 1 {
		t.Fatalf("after the burst: %d holders with bad tokens, %d blocked; want 50, 1", b, k)
	}

	// A minute on, the bad tokens no longer count; the block still does.
	now = now.Add(time.Minute)
	bad("192.168.3.1:5000")
	if b, k := sizes(); b != 1 || k != 1 {
		t.Errorf("a minute on: %d holders with bad tokens, %d blocked; want 1, 1", b, k)
	}

	// Past the block, it is gone too.
	now = now.Add(15 * time.Minute)
	bad("192.168.3.2:5000")
	if b, k := sizes(); b != 1 || k != 0 {
		t.Errorf("past the block: %d holders with bad tokens, %d blocked; want 1, 0", b, k)
	}
	if code := bad("[fd00::2]:5000"); code != http.StatusUnauthorized {
		t.Errorf("the lapsed /64: %d, want 401", code)
	}
}

// The pass over the tables runs at most once a window, so a run of wrong tokens doesn't sweep them each time, while a
// holder's own bad tokens still stop counting once older than the window, between passes too.
func TestLockoutSweepsAtMostOnceAWindow(t *testing.T) {
	testharness.Parallel(t)
	var m SignIns
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	a, b := netip.MustParseAddr("192.168.2.1"), netip.MustParseAddr("192.168.2.2")
	m.badToken(b, now)
	for range badTokenLimit - 1 {
		m.badToken(a, now.Add(10*time.Second))
	}
	if !m.pruned.Equal(now) {
		t.Errorf("swept again within the window: last at %v, want %v", m.pruned, now)
	}
	m.badToken(b, now.Add(61*time.Second)) // a pass: a's tokens, 51s old, still count
	if !m.pruned.Equal(now.Add(61 * time.Second)) {
		t.Errorf("no pass a window on: last at %v", m.pruned)
	}
	at := now.Add(71 * time.Second) // a's tokens are 61s old now, though no pass has run since
	m.badToken(a, at)
	if m.isBlocked(a, at) {
		t.Error("a's bad tokens older than the window counted toward its block")
	}
}
