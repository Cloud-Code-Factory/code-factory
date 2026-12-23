package notify_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
)

// A click opens the console: at the job a notification is about (the page's #/job/<id>, after the token), or the
// console itself.
func TestClickURL(t *testing.T) {
	const console = "http://127.0.0.1:7390/#token=abc123"
	for _, c := range []struct {
		name string
		at   notify.Target
		want string
	}{
		{"the console", notify.Target{}, console},
		{"a job", notify.Target{Job: "code-factory-issues-98"}, console + "&/job/code-factory-issues-98"},
		{"a job id with characters to escape", notify.Target{Job: "a b/c&d#e"}, console + "&/job/a%20b%2Fc%26d%23e"},
		{"a blank terminal, as the page keys its window", notify.Target{Terminal: "abcd1234"}, console + "&/job/term%3Aabcd1234"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.at.URL(console); got != c.want {
				t.Errorf("URL = %q, want %q", got, c.want)
			}
		})
	}
}

// A console link without a token in its fragment still gets the job's route.
func TestClickURLWithoutToken(t *testing.T) {
	if got, want := (notify.Target{Job: "j1"}).URL("http://127.0.0.1:7390/"), "http://127.0.0.1:7390/#/job/j1"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}

// Outside an app bundle (go test, code-factory from a terminal) notifications go through osascript.
func TestForAppOutsideABundleIsOSAScript(t *testing.T) {
	if _, ok := notify.ForApp(func(notify.Target) {}).(notify.OSAScript); !ok {
		t.Errorf("ForApp outside a bundle isn't the osascript notifier")
	}
}

// A tap on a push notification opens the installed console at a path of its own origin: the job's window, or the
// console.
func TestTargetPath(t *testing.T) {
	if got := (notify.Target{}).Path(); got != "/" {
		t.Errorf("the console: %q", got)
	}
	if got, want := (notify.Target{Job: "a b/c"}).Path(), "/#/job/a%20b%2Fc"; got != want {
		t.Errorf("a job: %q, want %q", got, want)
	}
	if got, want := (notify.Target{Terminal: "abcd1234"}).Path(), "/#/job/term%3Aabcd1234"; got != want {
		t.Errorf("a blank terminal: %q, want %q", got, want)
	}
}

type recorder struct {
	mu    sync.Mutex
	calls []string
	err   error
	block chan struct{}
}

func (r *recorder) Notify(_ context.Context, title, body string, at notify.Target) error {
	if r.block != nil {
		<-r.block
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, title+"|"+body+"|"+at.Job)
	return r.err
}

func (r *recorder) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// Every notification goes to the Mac and to every other channel; one that fails or hangs never delays or fails the
// Mac's.
func TestFanoutNeverWaitsOnTheOthers(t *testing.T) {
	mac := &recorder{}
	hung := &recorder{block: make(chan struct{})}
	failing := &recorder{err: errors.New("push service down")}
	n := notify.Fanout{Primary: mac, Others: []notify.Notifier{hung, failing}}
	done := make(chan error, 1)
	go func() { done <- n.Notify(context.Background(), "j needs you", "why", notify.Target{Job: "j"}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Notify: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the Mac's notification waited on a hung channel")
	}
	if got := mac.seen(); len(got) != 1 || got[0] != "j needs you|why|j" {
		t.Errorf("the Mac got %v", got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(failing.seen()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := failing.seen(); len(got) != 1 || got[0] != "j needs you|why|j" {
		t.Errorf("the other channel got %v", got)
	}
	close(hung.block)
}

// The Mac's own failure is still Notify's.
func TestFanoutReportsTheMacsError(t *testing.T) {
	n := notify.Fanout{Primary: &recorder{err: errors.New("off")}}
	if err := n.Notify(context.Background(), "t", "b", notify.Target{}); err == nil {
		t.Error("the Mac's error was lost")
	}
}
