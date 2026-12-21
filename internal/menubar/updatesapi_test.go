package menubar

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/update"
)

// otherCodeFactory is another code-factory's server, its update check answering latest (or failing while *failing),
// its brew upgrade recorded in *upgraded; it returns the console's link, token included.
func otherCodeFactory(t *testing.T, current, latest string, failing *bool, upgraded chan struct{}) string {
	t.Helper()
	token := strings.Repeat("c", 64)
	ts := httptest.NewUnstartedServer(nil)
	port := ts.Listener.Addr().(*net.TCPAddr).Port
	h := server.New(config.Empty(filepath.Join(t.TempDir(), "config.json")), os.DirFS(t.TempDir()),
		&server.Guard{Port: port, Token: []byte(token)})
	h.SetConfigStatus(server.ConfigStatus{Status: server.ConfigMissing})
	h.Version = current
	h.Updates = &update.Checker{Current: current, GH: func(context.Context, string, ...string) ([]byte, error) {
		if *failing {
			return []byte("gh: not signed in"), errors.New("exit status 4")
		}
		return []byte(`{"tagName":"` + latest + `","url":"https://example.test/` + latest + `"}`), nil
	}}
	h.Upgrader = &update.Updater{Brew: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "update" {
			return nil, nil
		}
		close(upgraded)
		return []byte("upgraded"), nil
	}}
	h.Updatable = true
	ts.Config.Handler = h
	ts.Start()
	t.Cleanup(ts.Close)
	return fmt.Sprintf("http://127.0.0.1:%d/#token=%s", port, token)
}

// When another code-factory runs, the menu checks and upgrades through its API, with its token.
func TestUpdatesThroughTheAPI(t *testing.T) {
	failing := false
	upgraded := make(chan struct{})
	u := UpdatesThrough(otherCodeFactory(t, "v0.1.0", "v0.2.0", &failing, upgraded), "v0.1.0")
	if got := u.Last(); got.Current != "v0.1.0" || got.Newer {
		t.Fatalf("before a check: %+v", got)
	}
	info, err := u.Check()
	if err != nil || !info.Newer || info.Latest != "v0.2.0" || !info.Updatable || info.URL != "https://example.test/v0.2.0" {
		t.Fatalf("Check: %+v, %v", info, err)
	}
	if got := u.Last(); got != info {
		t.Fatalf("Last after the check: %+v, want %+v", got, info)
	}
	failing = true
	if _, err := u.Check(); err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("a failed check: %v", err)
	}
	if err := u.Upgrade(); err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	select {
	case <-upgraded:
	case <-time.After(5 * time.Second):
		t.Fatal("the other code-factory never ran brew upgrade")
	}
}

// Another code-factory that doesn't answer: Last keeps what it last said, and Check says why.
func TestUpdatesThroughTheAPIWhenItIsGone(t *testing.T) {
	u := UpdatesThrough("http://127.0.0.1:1/#token=x", "v0.1.0")
	if got := u.Last(); got.Current != "v0.1.0" {
		t.Fatalf("Last: %+v", got)
	}
	if _, err := u.Check(); err == nil {
		t.Fatal("Check worked against nothing")
	}
	if err := u.Upgrade(); err == nil {
		t.Fatal("Upgrade worked against nothing")
	}
}

// Another code-factory that hangs: Last never waits on it (the menu reads it on the click loop), it answers what it
// last knew and asks again in the background.
func TestUpdatesThroughTheAPIWhenItHangs(t *testing.T) {
	release := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		_, _ = w.Write([]byte(`{"current":"v0.1.0","latest":"v0.2.0","newer":true}`))
	}))
	t.Cleanup(ts.Close)
	t.Cleanup(func() { close(release) })
	u := UpdatesThrough(ts.URL+"/#token=x", "v0.1.0")
	done := make(chan UpdateInfo)
	go func() { done <- u.Last(); done <- u.Last() }()
	for range 2 {
		select {
		case got := <-done:
			if got.Current != "v0.1.0" || got.Newer {
				t.Fatalf("Last: %+v", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Last waited on a code-factory that hangs")
		}
	}
}

// Last's background read lands: the next Last has it.
func TestUpdatesThroughTheAPIReadsInTheBackground(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"current":"v0.1.0","latest":"v0.2.0","newer":true}`))
	}))
	t.Cleanup(ts.Close)
	u := UpdatesThrough(ts.URL+"/#token=x", "v0.1.0")
	u.Last()
	deadline := time.Now().Add(5 * time.Second)
	for !u.Last().Newer {
		if time.Now().After(deadline) {
			t.Fatal("Last never picked up the background read")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
