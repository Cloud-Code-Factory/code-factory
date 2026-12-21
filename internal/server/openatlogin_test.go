package server_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// wizardServer is a server in this process with no config file (the setup wizard), Open at login offered when
// openAtLogin is set.
func wizardServer(t *testing.T, openAtLogin *server.OpenAtLogin) *server.Server {
	t.Helper()
	cfg := config.Empty(filepath.Join(t.TempDir(), "config.json"))
	h := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(logToken)})
	h.SetConfigStatus(server.ConfigStatus{Status: server.ConfigMissing})
	h.OpenAtLogin = openAtLogin
	return h
}

func request(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	r.Host = "127.0.0.1:7390"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+logToken)
	r.Header.Set("Content-Type", "application/json")
	return serve(h, r)
}

func offersOpenAtLogin(t *testing.T, h http.Handler) bool {
	t.Helper()
	var st struct {
		OpenAtLogin bool `json:"openAtLogin"`
	}
	if err := json.Unmarshal(request(t, h, "GET", "/api/state", "").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st.OpenAtLogin
}

// fakeOpenAtLogin records what Finish setup did to the login item and the ask.
type fakeOpenAtLogin struct {
	set   []bool
	asked bool
	fail  error
}

func (f *fakeOpenAtLogin) hooks() *server.OpenAtLogin {
	return &server.OpenAtLogin{
		Set:   func(on bool) error { f.set = append(f.set, on); return f.fail },
		Asked: func() error { f.asked = true; return nil },
	}
}

// Inside the app, the wizard is offered Open at login, and Finish setup registers or unregisters the login item as
// the box says, and records that you were asked.
func TestFinishSetupSetsOpenAtLogin(t *testing.T) {
	testharness.Parallel(t)
	for _, on := range []bool{true, false} {
		f := &fakeOpenAtLogin{}
		h := wizardServer(t, f.hooks())
		if !offersOpenAtLogin(t, h) {
			t.Fatal("the app's wizard isn't offered Open at login")
		}
		folder := checkout(t, "git@github.com:acme/gears.git")
		body, _ := json.Marshal(map[string]any{"repo": map[string]any{"folder": folder}, "openAtLogin": on})
		if w := request(t, h, "POST", "/api/setup", string(body)); w.Code != 200 {
			t.Fatalf("finish: %d %s", w.Code, w.Body)
		}
		if len(f.set) != 1 || f.set[0] != on || !f.asked {
			t.Errorf("open at login %v: set %v, asked %v", on, f.set, f.asked)
		}
	}
}

// A login item that fails to register doesn't block Finish setup: the config is written, and the answer says why.
func TestFinishSetupCarriesOnWhenOpenAtLoginFails(t *testing.T) {
	testharness.Parallel(t)
	f := &fakeOpenAtLogin{fail: errors.New("not permitted")}
	h := wizardServer(t, f.hooks())
	folder := checkout(t, "git@github.com:acme/gears.git")
	w := request(t, h, "POST", "/api/setup", `{"repo":{"folder":"`+folder+`"},"openAtLogin":true}`)
	if w.Code != 200 {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
	var out struct {
		OpenAtLoginError string `json:"openAtLoginError"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || !strings.Contains(out.OpenAtLoginError, "not permitted") {
		t.Errorf("answer %s, want the login item's error", w.Body)
	}
	if h.ConfigStatus().Status != server.ConfigLoaded || !f.asked {
		t.Errorf("status %q, asked %v: want loaded and asked", h.ConfigStatus().Status, f.asked)
	}
}

// Outside the app (the code-factory CLI) the wizard isn't offered Open at login, and a Finish that sends it anyway
// registers nothing.
func TestOpenAtLoginIsNotOfferedOutsideTheApp(t *testing.T) {
	testharness.Parallel(t)
	h := wizardServer(t, nil)
	if offersOpenAtLogin(t, h) {
		t.Fatal("Open at login offered outside the app")
	}
	folder := checkout(t, "git@github.com:acme/gears.git")
	if w := request(t, h, "POST", "/api/setup", `{"repo":{"folder":"`+folder+`"},"openAtLogin":true}`); w.Code != 200 {
		t.Fatalf("finish: %d %s", w.Code, w.Body)
	}
}
