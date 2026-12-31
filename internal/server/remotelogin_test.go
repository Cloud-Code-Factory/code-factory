package server_test

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A remote device signs an account in only when the live terminal is allowed (ADR 0009): a sign-in can switch an
// account to another Claude login, whose owner then sees its sessions through Remote Control.

// signInConfig is foldersConfig with the worker mini, where the default account (~/.claude there) is the repos'.
const signInConfig = `{
  "repos": [{"name": "acme/widgets", "folder": "/tmp", "account": "", "sessionsAtOnce": 1, "merge": "ask", "mayRunOnWorkers": true}],
  "accounts": [{"name": "work", "configDir": "/tmp/claude-work"}],
  "workers": [{"alias": "mini", "sessionsAtOnce": 1}]
}`

func startSignIn(t *testing.T, allowTerminal bool) *foldersRig {
	t.Helper()
	rig := startFoldersWith(t, allowTerminal, signInConfig)
	rig.h.Logins = &login.Manager{}
	t.Cleanup(rig.h.Logins.Close)
	return rig
}

// signInCall is one Sign in call, for a login here or on the worker mini.
type signInCall struct {
	name, method, path, body string
}

func signInCalls(worker string) []signInCall {
	dir, field, query := "/tmp/claude-work", "", ""
	if worker != "" {
		dir, field, query = "~/.claude", `"worker": "`+worker+`", `, "&worker="+worker
	}
	return []signInCall{
		{"start", "POST", "/api/login", `{` + field + `"configDir": "` + dir + `"}`},
		{"code", "POST", "/api/login/code", `{` + field + `"configDir": "` + dir + `", "code": "abc#def"}`},
		{"cancel", "POST", "/api/login/cancel", `{` + field + `"configDir": "` + dir + `"}`},
		{"state", "GET", "/api/login?configDir=" + url.QueryEscape(dir) + query, ""},
	}
}

// With the live terminal off, every Sign in call from a remote device gets the live terminal's refusal, at both
// levels, for a login here and on a worker, and nothing starts.
func TestRemoteSignInNeedsTheLiveTerminal(t *testing.T) {
	testharness.Parallel(t)
	for _, where := range remoteLevels {
		rig := startSignIn(t, false)
		for _, worker := range []string{"", "mini"} {
			for _, c := range signInCalls(worker) {
				code, msg := rig.do(where, c.method, c.path, c.body)
				if code != http.StatusForbidden || !strings.Contains(msg, "live terminal") {
					t.Errorf("%s, worker %q, %s: %d %s, want the live terminal's 403", where, worker, c.name, code, msg)
				}
			}
		}
		if st, ok := rig.h.Logins.State("/tmp/claude-work"); ok {
			t.Errorf("%s: a login started: %+v", where, st)
		}
	}
}

// With the live terminal allowed, a remote device reaches the sign-in of a configured account's folder, here and on
// a worker, as before. (Starting one runs claude; the code and cancel answers show the call got through.)
func TestRemoteSignInWithTheLiveTerminal(t *testing.T) {
	testharness.Parallel(t)
	for _, where := range remoteLevels {
		rig := startSignIn(t, true)
		for _, worker := range []string{"", "mini"} {
			want := map[string]int{"code": http.StatusConflict, "cancel": http.StatusOK, "state": http.StatusOK}
			for _, c := range signInCalls(worker) {
				if c.name == "start" {
					continue
				}
				if code, msg := rig.do(where, c.method, c.path, c.body); code != want[c.name] {
					t.Errorf("%s, worker %q, %s: %d %s, want %d", where, worker, c.name, code, msg, want[c.name])
				}
			}
		}
		if code, msg := rig.get(where, "/api/login?configDir="+url.QueryEscape("/tmp/claude-other")); code != http.StatusForbidden {
			t.Errorf("%s: a folder no account has: %d %s, want 403", where, code, msg)
		}
	}
}

// On the Mac, Sign in is as it was, whatever remote.allowTerminal says.
func TestTheMacStillSignsIn(t *testing.T) {
	testharness.Parallel(t)
	rig := startSignIn(t, false)
	for _, worker := range []string{"", "mini"} {
		want := map[string]int{"code": http.StatusConflict, "cancel": http.StatusOK, "state": http.StatusOK}
		for _, c := range signInCalls(worker) {
			if c.name == "start" {
				continue
			}
			if code, msg := rig.do("mac", c.method, c.path, c.body); code != want[c.name] {
				t.Errorf("worker %q, %s: %d %s, want %d", worker, c.name, code, msg, want[c.name])
			}
		}
	}
}

// Before setup, with no config loaded, a remote device signs in no folder, even with the live terminal allowed: it
// has no configured account. This machine's setup wizard still signs in any folder.
func TestRemoteSignInBeforeSetupIsRefused(t *testing.T) {
	testharness.Parallel(t)
	folder := filepath.Join(t.TempDir(), ".claude-work")
	path := "/api/login?configDir=" + url.QueryEscape(folder)
	for _, status := range []string{server.ConfigMissing, server.ConfigInvalid} {
		rm := startRemote(t, true)
		rm.server.Logins = &login.Manager{}
		rm.server.SetConfigStatus(server.ConfigStatus{Status: status})
		if code := serve(rm.lan, rm.request("GET", path)).Code; code != http.StatusForbidden {
			t.Errorf("config %s: a remote sign-in for a new folder got %d, want 403", status, code)
		}
		for _, dir := range []string{"", "~/.claude"} {
			p := "/api/login?configDir=" + url.QueryEscape(dir)
			if code := serve(rm.lan, rm.request("GET", p)).Code; code != http.StatusForbidden {
				t.Errorf("config %s: a remote sign-in for %q got %d, want 403", status, dir, code)
			}
		}
		mac := httptestRequest("GET", path, "127.0.0.1:7390")
		mac.RemoteAddr = "127.0.0.1:50000"
		mac.Header.Set("Authorization", "Bearer "+rm.localToken)
		if code := serve(rm.local, mac).Code; code != http.StatusOK {
			t.Errorf("config %s: the Mac's sign-in for a new folder got %d, want 200", status, code)
		}
	}
}
