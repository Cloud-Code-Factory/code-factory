package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
)

// Notifier is the devices' push notifications as a notify.Notifier: each notification goes to every device whose
// passkey signs in at the Internet level and turned them on. Only while the Internet level listens (Hostname not "").
// A subscription the push service says is gone is dropped. Devices are sent to a few at once, each send with its own
// timeout, so a slow push service doesn't hold up the others' (the Mac's never waits on any: notify.Fanout).
type Notifier struct {
	Sender   *Sender
	Devices  *passkey.Store
	Hostname func() string // the Internet level's hostname while it listens, without the port; "" when it doesn't
	// SendTimeout is how long one device's send may take; zero is sendTimeout.
	SendTimeout time.Duration
}

// Message is a push's payload, which the service worker (web/public/sw.js) shows: URL is where a tap goes, a path on
// the console's own origin.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
}

const (
	// maxTitle and maxBody are how much of a notification's title and body a push carries, in bytes: well under a
	// push's 4 KiB, before JSON's escaping.
	maxTitle = 200
	maxBody  = 1000
	// sendTimeout is how long one device's send may take.
	sendTimeout = 10 * time.Second
	// sendsAtOnce is how many devices are sent to at once.
	sendsAtOnce = 4
)

func (n *Notifier) Notify(ctx context.Context, title, body string, at notify.Target) error {
	host := ""
	if n.Hostname != nil {
		host = n.Hostname()
	}
	devices := n.Devices.PushDevices(host)
	if len(devices) == 0 {
		return nil
	}
	payload, err := fit(Message{Title: title, Body: body, URL: at.Path()})
	if err != nil {
		return err
	}
	s := *n.Sender
	if s.Subject == "" {
		s.Subject = "https://" + host
	}
	timeout := n.SendTimeout
	if timeout == 0 {
		timeout = sendTimeout
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
		pool = make(chan struct{}, sendsAtOnce)
	)
	fail := func(err error) {
		mu.Lock()
		errs = append(errs, err)
		mu.Unlock()
	}
	for _, d := range devices {
		pool <- struct{}{}
		wg.Go(func() {
			defer func() { <-pool }()
			sctx, cancel := context.WithTimeout(ctx, timeout)
			err := s.Send(sctx, d.Subscription, payload)
			cancel()
			if errors.Is(err, ErrGone) {
				slog.Info("push notifications: a device's subscription is gone, dropped", "passkey", d.Passkey)
				if derr := n.Devices.DropPush(d.Passkey, d.Subscription.Endpoint); derr != nil {
					fail(derr)
				}
				return
			}
			if err != nil {
				fail(err)
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// fit is m as a push's payload, its title and body cut (each ending "…") until the JSON fits MaxPayload: JSON can
// escape a byte as six.
func fit(m Message) ([]byte, error) {
	m.Title, m.Body = cut(m.Title, maxTitle), cut(m.Body, maxBody)
	for {
		b, err := json.Marshal(m)
		if err != nil || len(b) <= MaxPayload {
			return b, err
		}
		switch {
		case m.Body != "":
			m.Body = cut(m.Body, len(m.Body)*3/4)
		case m.Title != "":
			m.Title = cut(m.Title, len(m.Title)*3/4)
		default:
			return nil, fmt.Errorf("a push of %d bytes with no title or body is over %d", len(b), MaxPayload)
		}
	}
}

// cut is s in at most n bytes, ending "…" when it was longer (or "" when n leaves no room), on a rune's boundary.
func cut(s string, n int) string {
	const ellipsis = "…"
	if len(s) <= n {
		return s
	}
	if n <= len(ellipsis) {
		return ""
	}
	return strings.ToValidUTF8(s[:n-len(ellipsis)], "") + ellipsis
}
