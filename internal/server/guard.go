package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Guard admits requests on the loopback listener. Only the console page, loaded from Code Factory's own loopback
// address and holding the local token, may use the API; the page and its files load without the token, since the
// link Code Factory prints carries the token in its fragment.
type Guard struct {
	// Port is the port the loopback listener is on.
	Port int
	// Token is the local token, which the page sends with each API call. Empty: no API call is admitted.
	Token []byte
}

// Admit decides whether r may reach the server: 0 and "" when it may, else the HTTP status to refuse with and a
// reason a person can read. The checks run in a fixed order and the first refusal wins.
func (g *Guard) Admit(r *http.Request) (int, string) {
	if ip, ok := peerAddr(r.RemoteAddr); !ok || !ip.IsLoopback() {
		return http.StatusForbidden, "this request didn't come from this Mac"
	}
	if !g.ownHost(r.Host) {
		return http.StatusForbidden, "this request isn't addressed to Code Factory's loopback address"
	}
	origin := r.Header.Get("Origin")
	if origin != "" && !g.ownOrigin(origin) {
		return http.StatusForbidden, "only Code Factory's own page may use this"
	}
	if r.URL.Path == "/remote-link" || r.URL.Path == "/display-link" {
		// Opened in a new tab from the console, so the token can only come in the query.
		if g.matches(r.URL.Query().Get("token")) {
			return 0, ""
		}
		if r.URL.Path == "/display-link" {
			return http.StatusUnauthorized, "no token, or the wrong one: open the display link from the console's Settings › Remote access"
		}
		return http.StatusUnauthorized, "no token, or the wrong one: open the remote link from the console's Remote chip"
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return 0, ""
	}
	// A browser always sends an Origin with a change or a WebSocket; a request without one isn't from the page.
	if origin == "" && (r.Method != http.MethodGet || opensTerminal(r)) {
		return http.StatusForbidden, "only Code Factory's own page may use this"
	}
	if !g.matches(bearer(r)) {
		return http.StatusUnauthorized, "no token, or the wrong one: open the link Code Factory printed when it started"
	}
	return 0, ""
}

// opensTerminal is whether r asks for a terminal's WebSocket, which a browser sends with an Origin though it is a GET.
func opensTerminal(r *http.Request) bool {
	return r.URL.Path == "/api/term" || r.URL.Path == firstRunPath
}

// loopbackNames are the names a request may address the loopback listener by, before ":<port>".
var loopbackNames = []string{"127.0.0.1", "localhost", "[::1]"}

// ownHost is whether host is exactly one of the loopback names with this listener's port. Matching the whole
// Host defends against DNS rebinding: another site's name that resolves to 127.0.0.1 doesn't pass.
func (g *Guard) ownHost(host string) bool {
	port := ":" + strconv.Itoa(g.Port)
	for _, name := range loopbackNames {
		if host == name+port {
			return true
		}
	}
	return false
}

// ownOrigin is whether origin is the page's own: http:// and then an address ownHost takes, with nothing after it.
func (g *Guard) ownOrigin(origin string) bool {
	rest, ok := strings.CutPrefix(origin, "http://")
	return ok && g.ownHost(rest)
}

// matches is whether candidate is the local token, compared in constant time. An empty local token matches nothing.
func (g *Guard) matches(candidate string) bool {
	return len(g.Token) > 0 && subtle.ConstantTimeCompare([]byte(candidate), g.Token) == 1
}

// bearer is the token r carries, "" when none: from an "Authorization: Bearer <t>" header, or else from a
// "token.<t>" WebSocket subprotocol, since a browser's WebSocket can't set headers.
func bearer(r *http.Request) string {
	if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(t)
	}
	for _, value := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, entry := range strings.Split(value, ",") {
			if t, ok := strings.CutPrefix(strings.TrimSpace(entry), "token."); ok {
				return t
			}
		}
	}
	return ""
}

// peerAddr is the IP address in a request's RemoteAddr, with any port taken off and an IPv4-mapped IPv6 address
// given as IPv4; false when there is no address in it.
func peerAddr(remoteAddr string) (netip.Addr, bool) {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip.Unmap(), true
}

// CheckListen refuses a listen address that isn't a loopback IP address: the loopback listener must never be
// reachable from another machine. A name, even localhost, is refused, since it could resolve elsewhere.
func CheckListen(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip, err := netip.ParseAddr(host); err != nil || !ip.IsLoopback() {
		return fmt.Errorf("-listen %s: Code Factory listens on a loopback address only, such as 127.0.0.1:7390", addr)
	}
	return nil
}

// ReadToken is the local token, kept in dir's token file and made the first time.
func ReadToken(dir string) ([]byte, error) {
	return readTokenFile(dir, "token")
}

// tokenText is what a token file must hold, apart from surrounding whitespace.
var tokenText = regexp.MustCompile(`^[0-9a-f]{32,128}$`)

// readTokenFile is the token in dir/name, made and written there when the file doesn't exist yet. A file that
// doesn't hold a token is an error, and is left as it is.
func readTokenFile(dir, name string) ([]byte, error) {
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return writeTokenFile(dir, name)
	}
	if err != nil {
		return nil, err
	}
	return parseToken(path, data)
}

// parseToken is the token data, read from path, holds; an error when it isn't one.
func parseToken(path string, data []byte) ([]byte, error) {
	token := []byte(strings.TrimSpace(string(data)))
	if !tokenText.Match(token) {
		return nil, fmt.Errorf("%s isn't a token: remove the file and start Code Factory again", path)
	}
	return token, nil
}

// writeTokenFile makes a new token and puts it in dir/name, replacing any file there, readable by its owner only.
// The file is written beside its final name and renamed into place, so a reader sees the whole old token or the
// whole new one.
func writeTokenFile(dir, name string) ([]byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := []byte(hex.EncodeToString(raw))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(dir, "."+name+"-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(append(token, '\n')); err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return nil, err
	}
	keep = true
	return token, nil
}
