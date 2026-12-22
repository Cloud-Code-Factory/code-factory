// Package relay is the Mac's side of the relay tunnel (ADR 0012): it dials Code Factory's relay over TLS, presents
// the tunnel token, and accepts the device connections the relay opens over it as yamux streams, each naming its
// device in a PROXY v2 header. It also keeps the relay hostname's key and certificate (cert.go). What the control plane
// answers comes through internal/cloud; this package knows only the relay's wire.
//
// The tunnel, from the Mac's side:
//
//	TLS to the relay's address, verifying the relay's own certificate, ALPN ALPN
//	→ "TOKEN <tunnel token>\n"
//	← "OK\n", or "ERR <code> <message>\n" (the code one of cloud's)
//	then a yamux session, the relay opening one stream per device connection:
//	  a PROXY v2 header naming the device, then the device's raw TLS bytes for the relay hostname
package relay

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
)

// ALPN is the relay tunnel's protocol name in its TLS handshake.
const ALPN = "code-factory-relay/1"

// proxyHeaderTimeout is how long a stream has to send its PROXY header.
const proxyHeaderTimeout = 10 * time.Second

// Tunnel is the relay tunnel, as a net.Listener: each Accept is a device connection the relay passed on, a
// server.DeviceConn naming the device's address. Close closes the tunnel.
type Tunnel struct {
	conn    net.Conn
	session *yamux.Session
	conns   chan net.Conn

	closeOnce sync.Once
	done      chan struct{}
}

// Dial dials the relay at creds.Address over TLS, verifying its certificate against roots (nil: the system's), and
// presents creds.Token. The relay's refusal comes back as cloud's Error, its code one of cloud's.
func Dial(ctx context.Context, creds cloud.Tunnel, roots *x509.CertPool) (*Tunnel, error) {
	host, _, err := net.SplitHostPort(creds.Address)
	if err != nil {
		return nil, fmt.Errorf("the relay's address %q: %w", creds.Address, err)
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second},
		Config: &tls.Config{ServerName: host, RootCAs: roots, NextProtos: []string{ALPN}, MinVersion: tls.VersionTLS12}}
	c, err := d.DialContext(ctx, "tcp", creds.Address)
	if err != nil {
		return nil, fmt.Errorf("dialing the relay: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	} else {
		_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	}
	if _, err := io.WriteString(c, "TOKEN "+creds.Token+"\n"); err != nil {
		c.Close()
		return nil, fmt.Errorf("the relay: %w", err)
	}
	line, err := readLine(c)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("the relay didn't answer the tunnel token: %w", err)
	}
	line = strings.TrimSpace(line)
	if line != "OK" {
		c.Close()
		return nil, refusal(line)
	}
	_ = c.SetDeadline(time.Time{})
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard
	sess, err := yamux.Server(c, cfg)
	if err != nil {
		c.Close()
		return nil, err
	}
	t := &Tunnel{conn: c, session: sess, conns: make(chan net.Conn), done: make(chan struct{})}
	go t.accept()
	return t, nil
}

// accept takes the relay's streams, each read for its PROXY header apart, so a slow one holds up no other.
func (t *Tunnel) accept() {
	defer t.Close()
	for {
		s, err := t.session.AcceptStream()
		if err != nil {
			return
		}
		go func() {
			_ = s.SetReadDeadline(time.Now().Add(proxyHeaderTimeout))
			src, err := ReadProxyHeader(s)
			if err != nil {
				slog.Warn("remote access, the Relay level: a stream without a PROXY header, dropped", "error", err.Error())
				s.Close()
				return
			}
			_ = s.SetReadDeadline(time.Time{})
			select {
			case t.conns <- &deviceConn{Conn: s, addr: src.Addr()}:
			case <-t.done:
				s.Close()
			}
		}()
	}
}

// refusal is the error for the relay's answer line, not OK: an "ERR <code> <message>" is the contract's Error; any
// other answer (an HTTP server's, say) is a plain error saying what came back.
func refusal(line string) error {
	rest, ok := strings.CutPrefix(line, "ERR ")
	if !ok {
		return fmt.Errorf("the relay answered the tunnel token with %q", line)
	}
	code, msg, _ := strings.Cut(rest, " ")
	if msg == "" {
		msg = "The relay refused the tunnel: " + line
	}
	return &cloud.Error{Code: code, Message: msg}
}

// readLine reads up to a newline a byte at a time, so none of the yamux session after it is taken from c.
func readLine(c net.Conn) (string, error) {
	var b []byte
	one := make([]byte, 1)
	for len(b) < 1024 {
		if _, err := io.ReadFull(c, one); err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(b), nil
		}
		b = append(b, one[0])
	}
	return "", errors.New("the relay's answer is too long")
}

// Accept is the next device connection the relay passed on.
func (t *Tunnel) Accept() (net.Conn, error) {
	select {
	case c := <-t.conns:
		return c, nil
	case <-t.done:
		return nil, net.ErrClosed
	}
}

// Close closes the tunnel: the relay reaches the Mac no more.
func (t *Tunnel) Close() error {
	t.closeOnce.Do(func() {
		close(t.done)
		_ = t.session.Close()
		_ = t.conn.Close()
	})
	return nil
}

// Ping checks the tunnel still reaches the relay, waiting up to timeout for its answer: after the Mac sleeps, a tunnel
// can look open and reach nothing. One that doesn't answer is closed.
func (t *Tunnel) Ping(timeout time.Duration) error {
	errc := make(chan error, 1)
	go func() {
		_, err := t.session.Ping()
		errc <- err
	}()
	select {
	case err := <-errc:
		if err != nil {
			t.Close()
		}
		return err
	case <-time.After(timeout):
		t.Close()
		return errors.New("the relay didn't answer a ping")
	case <-t.done:
		return net.ErrClosed
	}
}

// Addr is the relay's address.
func (t *Tunnel) Addr() net.Addr { return t.conn.RemoteAddr() }

// Done is closed once the tunnel is: closed here, or dropped by the relay or the network.
func (t *Tunnel) Done() <-chan struct{} { return t.done }

// deviceConn is a stream the relay passed on, naming its device (server.DeviceConn).
type deviceConn struct {
	net.Conn
	addr netip.Addr
}

func (c *deviceConn) DeviceAddr() netip.Addr { return c.addr }

// Read is the stream's, a deadline passed told as a TCP connection tells it (os.ErrDeadlineExceeded). yamux's own error
// isn't temporary, which crypto/tls takes for the connection's end; net/http sets a deadline between two requests and
// before a WebSocket, so a device's connection would close after its first request.
func (c *deviceConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if errors.Is(err, yamux.ErrTimeout) {
		err = os.ErrDeadlineExceeded
	}
	return n, err
}
