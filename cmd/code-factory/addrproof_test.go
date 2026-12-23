package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
)

// asked is what a listener on the console's address was sent, headers, address and body, so a test can look for the
// folder's token in it.
type asked struct {
	mu  sync.Mutex
	all strings.Builder
	n   int
}

func (a *asked) keep(r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n++
	a.all.WriteString(r.Method + " " + r.URL.String() + "\n")
	_ = r.Header.Write(&a.all)
	b, _ := io.ReadAll(r.Body)
	a.all.Write(b)
}

func folderToken(t *testing.T, dir string) string {
	t.Helper()
	tok, err := server.ReadToken(dir)
	if err != nil {
		t.Fatal(err)
	}
	return string(tok)
}

// The menu bar app started while another code-factory with its folder has the address opens that one's console.
func TestTheMenuUsesACodeFactoryWithItsFolder(t *testing.T) {
	dir := t.TempDir()
	token := folderToken(t, dir)
	ts := httptest.NewUnstartedServer(nil)
	addr := ts.Listener.Addr().(*net.TCPAddr)
	ts.Config.Handler = server.New(&config.Config{}, os.DirFS(t.TempDir()), &server.Guard{Port: addr.Port, Token: []byte(token)})
	ts.Start()
	defer ts.Close()

	st, err := runningAt(addr.String(), dir)
	if err != nil || !st.Running || st.URL != "http://"+addr.String()+"/#token="+token || st.Updates == nil {
		t.Fatalf("%+v, %v", st, err)
	}
	if err := st.Proven(); err != nil {
		t.Errorf("asked again: %v", err)
	}
	// Another folder's menu bar app gets nothing from it.
	if st, err := runningAt(addr.String(), t.TempDir()); err == nil || st.URL != "" {
		t.Fatalf("another folder's: %+v, %v", st, err)
	}
	// Once it quits, and another program takes the address, it is no longer proven.
	ts.Close()
	if err := st.Proven(); err == nil || !strings.Contains(err.Error(), "nothing is running") {
		t.Errorf("once it quit: %v", err)
	}
	ln, err := net.Listen("tcp", addr.String())
	if err != nil {
		t.Skip("the port went to another program")
	}
	other := &http.Server{Handler: http.NotFoundHandler()}
	defer other.Close()
	go func() { _ = other.Serve(ln) }()
	if err := st.Proven(); err == nil || !strings.Contains(err.Error(), "another program") {
		t.Errorf("another program there: %v", err)
	}
}

// Any other program on the address is never sent the token, and the menu says it is there, with no console to open.
func TestTheMenuSendsAnotherProgramNoToken(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"not found":      http.NotFound,
		"no JSON":        func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") },
		"an empty proof": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"proof":""}`) },
		"a made-up proof": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"proof":"`+strings.Repeat("ab", 32)+`"}`)
		},
		"an endless reply": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"proof":"`+strings.Repeat("a", 1<<20))
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			token := folderToken(t, dir)
			var got asked
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got.keep(r)
				answer(w, r)
			}))
			defer ts.Close()
			addr := ts.Listener.Addr().String()
			st, err := runningAt(addr, dir)
			if err == nil || !strings.Contains(err.Error(), "another program") || !strings.Contains(err.Error(), addr) {
				t.Errorf("the menu says %v", err)
			}
			if st.URL != "" || st.Running || st.Updates != nil {
				t.Errorf("the menu offers %+v", st)
			}
			got.mu.Lock()
			defer got.mu.Unlock()
			if got.n == 0 || strings.Contains(got.all.String(), token) {
				t.Errorf("%d requests, sent:\n%s", got.n, got.all.String())
			}
		})
	}
}

// A program that passes the challenge on to a code-factory at another address, and hands back its answer, proves
// nothing about its own.
func TestTheMenuRefusesAPassedOnProof(t *testing.T) {
	dir := t.TempDir()
	token := folderToken(t, dir)
	real := httptest.NewUnstartedServer(nil)
	port := real.Listener.Addr().(*net.TCPAddr).Port
	real.Config.Handler = server.New(&config.Config{}, os.DirFS(t.TempDir()), &server.Guard{Port: port, Token: []byte(token)})
	real.Start()
	defer real.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get(real.URL + r.URL.RequestURI())
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Errorf("the code-factory behind: %v %v", resp, err)
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(w, resp.Body)
	}))
	defer ts.Close()
	if st, err := runningAt(ts.Listener.Addr().String(), dir); err == nil || st.URL != "" {
		t.Errorf("%+v, %v", st, err)
	}
}
