package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

var aliceCloud = testharness.CloudAccount{Login: "alice", ID: 1234, Relay: true, RelayHostname: "alice.relay.example"}

// cloudRig is a server whose Code Factory Cloud is a fake: the Mac's console (loopback, the local token) and a LAN
// device (the remote token) in front of it.
type cloudRig struct {
	fake        *testharness.Cloud
	dir         string
	srv         *server.Server
	local, lan  http.Handler
	localToken  string
	remoteToken string
}

func startCloud(t *testing.T) *cloudRig {
	t.Helper()
	testharness.Parallel(t)
	rig := &cloudRig{fake: testharness.StartCloud(t, aliceCloud), dir: t.TempDir(), localToken: strings.Repeat("a", 64)}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"repos": [], "remote": `+string(rig.fake.CloudConfig())+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := server.ReadRemoteToken(rig.dir)
	if err != nil {
		t.Fatal(err)
	}
	rig.remoteToken = string(tok)
	s := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rig.localToken)})
	s.CloudDir = rig.dir
	rig.srv, rig.local = s, s
	rig.lan = s.RemoteHandler(&server.RemoteGuard{Port: 7391, Dir: rig.dir,
		Hosts: func() []string { return []string{"192.168.1.10"} }})
	return rig
}

// mac is the Mac's console calling the API.
func (rig *cloudRig) mac(method, path string) (int, server.CloudStatus) {
	r := httptestRequest(method, path, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+rig.localToken)
	w := serve(rig.local, r)
	var st server.CloudStatus
	_ = json.Unmarshal(w.Body.Bytes(), &st)
	return w.Code, st
}

// device is a tablet on the LAN calling the API with the remote token.
func (rig *cloudRig) device(method, path string) int {
	r := httptestRequest(method, path, lanHost)
	r.RemoteAddr = "192.168.1.20:50000"
	r.Header.Set("Origin", "http://"+lanHost)
	r.Header.Set("Authorization", "Bearer "+rig.remoteToken)
	return serve(rig.lan, r).Code
}

// waitStatus polls GET /api/cloud, as Settings does, until ok.
func (rig *cloudRig) waitStatus(t *testing.T, ok func(server.CloudStatus) bool) server.CloudStatus {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		code, st := rig.mac("GET", "/api/cloud")
		if code != http.StatusOK {
			t.Fatalf("GET /api/cloud: %d", code)
		}
		if ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("waited for the status, last %+v", st)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Sign in from Settings: the user code and GitHub's page, pending, then signed in with the account's login and relay
// flag, and the token kept owner-only.
func TestCloudSignInFromSettings(t *testing.T) {
	rig := startCloud(t)
	code, st := rig.mac("GET", "/api/cloud")
	if code != http.StatusOK || st.SignedIn || st.SignIn != nil || st.AccountPage != rig.fake.URL+"/account" {
		t.Fatalf("before: %d %+v", code, st)
	}
	code, st = rig.mac("POST", "/api/cloud/sign-in")
	if code != http.StatusOK || st.SignIn == nil || st.SignIn.State != "pending" || st.SignIn.UserCode != "WDJB-MJHT" ||
		st.SignIn.VerificationURI != "https://github.com/login/device" {
		t.Fatalf("sign-in: %d %+v", code, st)
	}
	st = rig.waitStatus(t, func(st server.CloudStatus) bool { return st.SignedIn })
	if st.SignIn != nil || st.Account == nil || st.Account.App == nil || st.Account.App.Installed {
		t.Fatalf("signed in: %+v", st)
	}
	a := *st.Account
	a.App = nil
	if a != (server.CloudAccount{Login: "alice", ID: 1234, Relay: true, RelayHostname: "alice.relay.example"}) {
		t.Errorf("signed in: %+v", a)
	}
	fi, err := os.Stat(filepath.Join(rig.dir, cloud.TokenFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("token file: %v %v", fi, err)
	}
}

// Denied and expired sign-ins say so, and leave no token.
func TestCloudSignInDeniedOrExpired(t *testing.T) {
	for state, knob := range map[string]func(*testharness.Cloud){"denied": (*testharness.Cloud).DenySignIn, "expired": (*testharness.Cloud).ExpireSignIn} {
		rig := startCloud(t)
		knob(rig.fake)
		if code, _ := rig.mac("POST", "/api/cloud/sign-in"); code != http.StatusOK {
			t.Fatalf("%s: %d", state, code)
		}
		st := rig.waitStatus(t, func(st server.CloudStatus) bool { return st.SignIn != nil && st.SignIn.State != "pending" })
		if st.SignIn.State != state || st.SignIn.Error == "" || st.SignedIn {
			t.Errorf("%s: %+v", state, st.SignIn)
		}
		if _, err := os.Stat(filepath.Join(rig.dir, cloud.TokenFile)); err == nil {
			t.Errorf("%s: a token was kept", state)
		}
	}
}

// Sign out revokes the token at Code Factory Cloud and removes the file.
func TestCloudSignOutFromSettings(t *testing.T) {
	rig := startCloud(t)
	rig.fake.SignInAfter(0)
	rig.mac("POST", "/api/cloud/sign-in")
	rig.waitStatus(t, func(st server.CloudStatus) bool { return st.SignedIn })
	code, st := rig.mac("POST", "/api/cloud/sign-out")
	if code != http.StatusOK || st.SignedIn {
		t.Errorf("sign out: %d %+v", code, st)
	}
	if live := rig.fake.LiveTokens(); len(live) != 0 {
		t.Errorf("live tokens %v", live)
	}
	if _, err := os.Stat(filepath.Join(rig.dir, cloud.TokenFile)); err == nil {
		t.Error("the token file is still there")
	}
}

// A remote device can't see or work the Mac's Code Factory Cloud sign-in.
func TestRemoteDeviceRefusedCloudSignIn(t *testing.T) {
	rig := startCloud(t)
	for _, c := range []struct{ method, path string }{{"GET", "/api/cloud"}, {"POST", "/api/cloud/sign-in"}, {"POST", "/api/cloud/sign-out"}} {
		if code := rig.device(c.method, c.path); code != http.StatusForbidden {
			t.Errorf("%s %s from a device: %d", c.method, c.path, code)
		}
	}
	if r := rig.fake.Requests(); len(r) != 0 {
		t.Errorf("requests %+v", r)
	}
}

// A remote device's state has the account page's address while the Mac is signed in, and nothing else of the account;
// the Mac's own state never has it.
func TestRemoteDeviceGetsTheAccountPage(t *testing.T) {
	rig := startCloud(t)
	rig.fake.SignInAfter(0)
	state := func(h http.Handler, host, from, token string) (string, string) {
		t.Helper()
		r := httptestRequest("GET", "/api/state", host)
		r.RemoteAddr = from
		r.Header.Set("Authorization", "Bearer "+token)
		w := serve(h, r)
		var st struct{ Remote server.RemoteStatus }
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK {
			t.Fatalf("GET /api/state: %d, %v", w.Code, err)
		}
		return st.Remote.CloudAccountPage, w.Body.String()
	}
	device := func() (string, string) { return state(rig.lan, lanHost, "192.168.1.20:50000", rig.remoteToken) }
	if page, _ := device(); page != "" {
		t.Errorf("signed out: %q", page)
	}
	rig.mac("POST", "/api/cloud/sign-in")
	want := rig.waitStatus(t, func(st server.CloudStatus) bool { return st.SignedIn }).AccountPage
	page, body := device()
	if page != want || want == "" {
		t.Errorf("signed in: %q, want %q", page, want)
	}
	if strings.Contains(body, aliceCloud.Login) {
		t.Errorf("the device's state names the account: %s", body)
	}
	if page, _ := state(rig.local, "127.0.0.1:7390", "127.0.0.1:50000", rig.localToken); page != "" {
		t.Errorf("the Mac's own: %q", page)
	}
	rig.mac("POST", "/api/cloud/sign-out")
	if page, _ := device(); page != "" {
		t.Errorf("signed out again: %q", page)
	}
}

// With no Code Factory Cloud token, starting the app and using the console (the Mac's, its Settings included) makes no
// request to Code Factory Cloud. Then a sign-in from the console's Settings reaches it, end to end.
func TestNoCloudRequestWithoutAToken(t *testing.T) {
	fake := testharness.StartCloud(t, aliceCloud)
	fake.SignInAfter(0)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/app", Folder: t.TempDir()}},
		Remote: fake.CloudConfig()})
	var st map[string]any
	s.GetJSON("/api/state", &st)
	s.GetJSON("/api/remote-access", &st)
	var cs server.CloudStatus
	s.GetJSON("/api/cloud", &cs)
	if cs.SignedIn || cs.AccountPage != fake.URL+"/account" || cs.MacName != testharness.MacName {
		t.Errorf("cloud %+v", cs)
	}
	if r := fake.Requests(); len(r) != 0 {
		t.Fatalf("requests without a token: %+v", r)
	}

	if code, b := s.Post("/api/cloud/sign-in", ""); code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", code, b)
	}
	if body := fake.Requests()[0].Body; !strings.Contains(body, `{"name":"`+testharness.MacName+`"}`) {
		t.Errorf("the sign-in sent %s", body)
	}
	deadline := time.Now().Add(15 * time.Second)
	for s.GetJSON("/api/cloud", &cs); !cs.SignedIn; s.GetJSON("/api/cloud", &cs) {
		if time.Now().After(deadline) {
			t.Fatalf("not signed in: %+v", cs)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if cs.Account == nil || cs.Account.Login != "alice" || !cs.Account.Relay {
		t.Errorf("signed in: %+v", cs)
	}
}

// Signed out, the section says what a sign-in would call this Mac, asking nothing of Code Factory Cloud. A sign-in
// sends that name, and goes on showing the one it sent though the Mac is renamed meanwhile. Signed in, no name shows.
func TestCloudShowsTheMacsName(t *testing.T) {
	rig := startCloud(t)
	rig.fake.SignInAfter(2)
	var name atomic.Value
	name.Store("Zoë’s <b>Mac</b> & Büro")
	rig.srv.MacName = func(context.Context) string { return name.Load().(string) }
	if _, st := rig.mac("GET", "/api/cloud"); st.MacName != "Zoë’s <b>Mac</b> & Büro" {
		t.Errorf("signed out: %+v", st)
	}
	if r := rig.fake.Requests(); len(r) != 0 {
		t.Fatalf("showing the name made requests: %+v", r)
	}
	name.Store("Sam's Mac mini")
	_, st := rig.mac("POST", "/api/cloud/sign-in")
	name.Store("Renamed")
	if st.MacName != "Sam's Mac mini" {
		t.Errorf("sign-in: %+v", st)
	}
	var sent struct{ Name string }
	if err := json.Unmarshal([]byte(rig.fake.Requests()[0].Body), &sent); err != nil || sent.Name != "Sam's Mac mini" {
		t.Errorf("it sent %q, %v", rig.fake.Requests()[0].Body, err)
	}
	if _, st := rig.mac("GET", "/api/cloud"); st.SignIn == nil || st.MacName != "Sam's Mac mini" {
		t.Errorf("pending, renamed: %+v", st)
	}
	if st := rig.waitStatus(t, func(st server.CloudStatus) bool { return st.SignedIn }); st.MacName != "" {
		t.Errorf("signed in: %+v", st)
	}
	if _, st := rig.mac("POST", "/api/cloud/sign-out"); st.MacName != "Renamed" {
		t.Errorf("signed out again: %+v", st)
	}
}

// A sign-in that sent no name shows none while it is pending, even when the name can be read by then; and it finishes.
func TestCloudSignInWithoutAName(t *testing.T) {
	rig := startCloud(t)
	rig.fake.SignInAfter(2)
	var name atomic.Value
	name.Store("")
	rig.srv.MacName = func(context.Context) string { return name.Load().(string) }
	if _, st := rig.mac("GET", "/api/cloud"); st.MacName != "" {
		t.Errorf("signed out: %+v", st)
	}
	rig.mac("POST", "/api/cloud/sign-in")
	name.Store("Sam's Mac mini")
	if body := strings.TrimSpace(rig.fake.Requests()[0].Body); body != "{}" {
		t.Errorf("it sent %s", body)
	}
	if _, st := rig.mac("GET", "/api/cloud"); st.SignIn == nil || st.MacName != "" {
		t.Errorf("pending: %+v", st)
	}
	rig.waitStatus(t, func(st server.CloudStatus) bool { return st.SignedIn })
}
