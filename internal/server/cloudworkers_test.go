package server_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Cloud workers: added from Settings › Workers against a fake Code Factory Cloud, whose "Sprite" is a host
// the fake readiness check answers for.

var cloudWithWorkers = testharness.CloudAccount{Login: "alice", ID: 1234, Workers: true, WorkerLimit: 2}

type cloudWorkersRig struct {
	*workersRig
	fake *testharness.Cloud
	dir  string // code-factory's folder: the Code Factory Cloud token, the cloud-worker key, its own ssh config
	// sshHome is the operator's own ~/.ssh/config, which code-factory's ssh config includes and never writes.
	sshHome string
}

func startCloudWorkers(t *testing.T, account testharness.CloudAccount) *cloudWorkersRig {
	t.Helper()
	testharness.Parallel(t)
	fake := testharness.StartCloud(t, account)
	fake.SignInAfter(0)
	rig := &cloudWorkersRig{fake: fake, dir: t.TempDir(), workersRig: &workersRig{local: strings.Repeat("a", 64),
		path: filepath.Join(t.TempDir(), "config.json")}}
	rig.sshHome = filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(rig.sshHome, []byte("Host mini\n  HostName mini.local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig.path, []byte(`{"repos": [], "remote": `+string(fake.CloudConfig())+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	rig.store, err = cfstate.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	rig.checker = &fakeChecker{results: map[string]workers.Readiness{
		"forge": {Status: workers.Ready, OS: "linux", Arch: "amd64", CPUs: 8, Memory: 16 << 30},
	}}
	rig.h = server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rig.local)})
	rig.h.Uses = uses.New(window.InUseIn(rig.store), cfg.Worker)
	rig.h.Jobs = &jobs.Manager{Cfg: cfg, Store: rig.store, Uses: rig.h.Uses}
	rig.h.Workers = rig.checker
	rig.h.CloudDir = rig.dir
	rig.h.WriteSSHConfig = func() error {
		_, err := workers.WriteSSHConfig(rig.dir, rig.sshHome, workers.HostEntriesOf(cfg, rig.dir)...)
		return err
	}
	rig.remote = startRemote(t, true)
	rig.remote.server = rig.h
	rig.remote.lan = rig.h.RemoteHandler(rig.remote.guard)
	t.Cleanup(func() { rig.settle(t) })
	return rig
}

// settle waits for a cloud worker still Creating or Checking to finish: that wait saves the config, which would race
// with the removal of the test's folders. One a test leaves Creating for good saves nothing, so it stops waiting.
func (rig *cloudWorkersRig) settle(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		busy := false
		for _, w := range rig.cloudView(t, false).Workers {
			busy = busy || w.State == "creating" || w.State == "checking"
		}
		if !busy {
			return
		}
	}
}

// signIn signs this Mac in to the fake, from Settings, as the operator does.
func (rig *cloudWorkersRig) signIn(t *testing.T) {
	t.Helper()
	if resp := rig.do("POST", "/api/cloud/sign-in", ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("sign-in: %d", resp.StatusCode)
	}
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		var st server.CloudStatus
		_ = json.NewDecoder(rig.do("GET", "/api/cloud", "").Body).Decode(&st)
		if st.SignedIn {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("never signed in: %+v", st)
		}
	}
}

func (rig *cloudWorkersRig) addCloud(name string) (int, string) {
	resp := rig.do("POST", "/api/workers/cloud", `{"name": "`+name+`"}`)
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// cloudView is GET /api/workers with the cloud fields.
type cloudView struct {
	Cloud   *server.CloudWorkers `json:"cloud"`
	Workers []server.WorkerView  `json:"workers"`
}

func (rig *cloudWorkersRig) cloudView(t *testing.T, remote bool) cloudView {
	t.Helper()
	resp := rig.do("GET", "/api/workers", "")
	if remote {
		resp = rig.remoteDo("GET", "/api/workers", "")
	}
	var v cloudView
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// waitWorker polls GET /api/workers, as Settings does while a card is Creating or Checking, until ok.
func (rig *cloudWorkersRig) waitWorker(t *testing.T, name string, ok func(server.WorkerView) bool) server.WorkerView {
	t.Helper()
	var last server.WorkerView
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		for _, w := range rig.cloudView(t, false).Workers {
			if w.Alias == name {
				last = w
				if ok(w) {
					return w
				}
			}
		}
	}
	t.Fatalf("waited for %s, last %+v", name, last)
	return last
}

// Add cloud worker: the key is made once, owner-only, and only its public half reaches Code Factory Cloud; the
// worker's Host entry goes in code-factory's own ssh config, never ~/.ssh/config; it is saved as a cloud worker with
// its control plane ID, and its card goes Creating, Checking, then Ready.
func TestAddCloudWorker(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	if v := rig.cloudView(t, false); v.Cloud == nil || !v.Cloud.Included || v.Cloud.Limit != 2 {
		t.Fatalf("the Workers view's cloud: %+v", v.Cloud)
	}
	rig.fake.HoldWorkersCreating(true)
	code, body := rig.addCloud("forge")
	if code != http.StatusOK {
		t.Fatalf("add cloud worker: %d %s", code, body)
	}
	created := rig.fake.CloudWorkers()
	if len(created) != 1 || created[0].Name != "forge" {
		t.Fatalf("at the fake: %+v", created)
	}
	if w := rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return true }); w.State != "creating" || !w.Cloud {
		t.Errorf("while the control plane makes it: %+v", w)
	}
	rig.fake.HoldWorkersCreating(false)
	w := rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" && w.Readiness != nil })
	if w.Readiness.Status != workers.Ready {
		t.Errorf("after the check: %+v", w)
	}
	if got := rig.checker.checked(); len(got) == 0 || got[0] != "forge" {
		t.Errorf("checks %v", got)
	}

	// The key: owner-only, made once; only the public half went to the fake.
	key := filepath.Join(rig.dir, workers.CloudKeyName)
	fi, err := os.Stat(key)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the key: %v %v", fi, err)
	}
	priv, _ := os.ReadFile(key)
	pub, _ := os.ReadFile(key + ".pub")
	if created[0].PublicKey != strings.TrimSpace(string(pub)) || !strings.HasPrefix(created[0].PublicKey, "ssh-ed25519 ") {
		t.Errorf("public key sent %q, file %q", created[0].PublicKey, pub)
	}
	for _, r := range rig.fake.Requests() {
		if strings.Contains(r.Body, "PRIVATE KEY") || strings.Contains(r.Body, strings.TrimSpace(string(priv))) {
			t.Errorf("the private key reached Code Factory Cloud: %s %s", r.Method, r.Path)
		}
	}

	// Its alias in code-factory's own ssh config; the operator's file untouched.
	cf, err := os.ReadFile(filepath.Join(rig.dir, workers.SSHConfigName))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Host forge\n", "HostName sprites.dev", "User forge--default--", "IdentityFile \"" + key + "\"", "Include \"" + rig.sshHome + "\""} {
		if !strings.Contains(string(cf), want) {
			t.Errorf("code-factory's ssh config lacks %q:\n%s", want, cf)
		}
	}
	if b, _ := os.ReadFile(rig.sshHome); string(b) != "Host mini\n  HostName mini.local\n" {
		t.Errorf("~/.ssh/config was written: %q", b)
	}

	// Saved as a cloud worker with its control plane ID.
	cfg, _ := config.Load(rig.path)
	saved, ok := cfg.Worker("forge")
	if !ok || saved.Cloud == nil || saved.Cloud.ID != created[0].ID {
		t.Errorf("in the config: %+v", saved)
	}

	// A second one reuses the key.
	if code, body := rig.addCloud("anvil"); code != http.StatusOK {
		t.Fatalf("second: %d %s", code, body)
	}
	if again, _ := os.ReadFile(key); string(again) != string(priv) {
		t.Error("the key was made again")
	}
}

// Adding is refused, with Code Factory Cloud's reason, past the worker limit or when the account doesn't include
// workers; signed out it is refused too. Nothing goes in the config.
func TestAddCloudWorkerRefused(t *testing.T) {
	rig := startCloudWorkers(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	if code, body := rig.addCloud("forge"); code != http.StatusConflict || !strings.Contains(body, "signed in") {
		t.Errorf("signed out: %d %s", code, body)
	}
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("first: %d %s", code, body)
	}
	code, body := rig.addCloud("anvil")
	if code != http.StatusConflict || !strings.Contains(body, "limit") {
		t.Errorf("past the limit: %d %s", code, body)
	}
	refusals.Check(t, "cloudWorkerLimit", code, []byte(body))
	if code, body := rig.addCloud("forge"); code != http.StatusConflict {
		t.Errorf("a name taken: %d %s", code, body)
	}
	if code, body := rig.addCloud("Not a name!"); code != http.StatusBadRequest {
		t.Errorf("a bad name: %d %s", code, body)
	}
	rig.fake.SetAccount(testharness.CloudAccount{Login: "alice", ID: 1})
	if v := rig.cloudView(t, false); v.Cloud == nil || v.Cloud.Included {
		t.Errorf("the view without workers: %+v", v.Cloud)
	}
	if code, body := rig.addCloud("anvil"); code != http.StatusConflict || !strings.Contains(body, "include") {
		t.Errorf("without workers: %d %s", code, body)
	}
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 1 {
		t.Errorf("the config: %+v", cfg.WorkerList())
	}
}

// Remove is refused while the cloud worker has jobs or terminals; otherwise it is deleted at Code Factory Cloud, then
// its alias goes from code-factory's ssh config.
func TestRemoveCloudWorker(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" })
	j := cfstate.Job{ID: "j1", Repo: "acme/app", Name: "acme-app-7", Status: cfstate.Working, Worker: "forge"}
	if err := rig.store.Put(j); err != nil {
		t.Fatal(err)
	}
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("with a job: %d", resp.StatusCode)
	}
	if len(rig.fake.CloudWorkers()) != 1 {
		t.Error("deleted at Code Factory Cloud while it had a job")
	}
	j.Status = cfstate.Merged
	if err := rig.store.Put(j); err != nil {
		t.Fatal(err)
	}
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	if got := rig.fake.CloudWorkers(); len(got) != 0 {
		t.Errorf("still at the fake: %+v", got)
	}
	cf, _ := os.ReadFile(filepath.Join(rig.dir, workers.SSHConfigName))
	if strings.Contains(string(cf), "forge") {
		t.Errorf("its alias is still in code-factory's ssh config:\n%s", cf)
	}
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 0 {
		t.Errorf("the config: %+v", cfg.WorkerList())
	}
}

// Removing a cloud worker takes it out of the config before it is deleted at Code Factory Cloud, so no job can start
// on it meanwhile; a delete that fails there is refused with the reason, and puts it back in the config as it was.
func TestRemoveCloudWorkerLeavesTheConfigFirstAndComesBackIfTheDeleteFails(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" })
	cfg, _ := config.Load(rig.path)
	before, _ := cfg.Worker("forge")
	var inConfigAtDelete []bool
	rig.fake.OnDeleteWorker(func(string) error {
		cfg, _ := config.Load(rig.path)
		_, ok := cfg.Worker("forge")
		inConfigAtDelete = append(inConfigAtDelete, ok)
		_ = rig.h.WriteSSHConfigNow() // as adding another worker meanwhile does
		return errors.New("the control plane is having a moment")
	})
	resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`)
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK || !strings.Contains(string(b), "having a moment") {
		t.Errorf("a failed delete: %d %s", resp.StatusCode, b)
	}
	if len(inConfigAtDelete) != 1 || inConfigAtDelete[0] {
		t.Errorf("in the config as it was deleted at Code Factory Cloud: %v", inConfigAtDelete)
	}
	cfg, _ = config.Load(rig.path)
	if after, ok := cfg.Worker("forge"); !ok || after.Cloud == nil || after.Cloud.ID != before.Cloud.ID {
		t.Errorf("not put back: %+v", after)
	}
	if len(rig.fake.CloudWorkers()) != 1 {
		t.Error("gone at the fake")
	}
	if entry, _ := os.ReadFile(filepath.Join(rig.dir, workers.SSHConfigName)); !strings.Contains(string(entry), "Host forge\n") {
		t.Errorf("put back with no entry in the ssh config:\n%s", entry)
	}

	rig.fake.OnDeleteWorker(func(string) error {
		cfg, _ := config.Load(rig.path)
		_, ok := cfg.Worker("forge")
		inConfigAtDelete = append(inConfigAtDelete, ok)
		return nil
	})
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	if len(inConfigAtDelete) != 2 || inConfigAtDelete[1] {
		t.Errorf("in the config as it was deleted at Code Factory Cloud: %v", inConfigAtDelete)
	}
	if len(rig.fake.CloudWorkers()) != 0 {
		t.Error("still at the fake")
	}
}

// Nothing begins on a cloud worker while Code Factory Cloud deletes it. One it failed to delete can be used again, signed in
// to included.
func TestACloudWorkerThatCouldntBeDeletedCanBeUsedAgain(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" })
	kinds := []uses.Kind{uses.Job, uses.Terminal, uses.Install, uses.FirstRun, uses.SignIn}
	rig.fake.OnDeleteWorker(func(string) error {
		for _, k := range kinds {
			if _, err := rig.h.Use(k)("forge"); err == nil || err.Error() != "there is no worker forge" {
				t.Errorf("kind %d as it is deleted: %v", k, err)
			}
		}
		return errors.New("the control plane is having a moment")
	})
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode == http.StatusOK {
		t.Fatal("removed")
	}
	for _, k := range kinds {
		end, err := rig.h.Use(k)("forge")
		if err != nil {
			t.Errorf("kind %d once it is back: %v", k, err)
			continue
		}
		end()
	}
}

// A cloud worker removed while Code Factory Cloud still makes it, and added again under the same name, is the new
// one's: the first one's wait, which finds its worker gone, leaves the new card alone.
func TestAStaleWaitLeavesACloudWorkerAddedAgainAlone(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	rig.fake.HoldWorkersCreating(true)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("remove: %d %s", resp.StatusCode, b)
	}
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add again: %d %s", code, body)
	}
	// The first wait asks after its worker once a poll is over, and finds it gone.
	for end := time.Now().Add(2500 * time.Millisecond); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		for _, w := range rig.cloudView(t, false).Workers {
			if w.Alias == "forge" && w.State != "creating" {
				t.Fatalf("the new forge while it is made: %+v", w)
			}
		}
	}
	rig.fake.HoldWorkersCreating(false)
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" && w.Readiness != nil })
}

// A remote device sees a cloud worker but can't add or remove one, and isn't told about the account's workers.
func TestRemoteDeviceCantAddOrRemoveCloudWorkers(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	before := len(rig.fake.Requests())
	if resp := rig.remoteDo("POST", "/api/workers/cloud", `{"name": "anvil"}`); resp.StatusCode != http.StatusForbidden {
		t.Errorf("remote add: %d", resp.StatusCode)
	}
	if resp := rig.remoteDo("POST", "/api/worker/remove", `{"alias": "forge"}`); resp.StatusCode != http.StatusForbidden {
		t.Errorf("remote remove: %d", resp.StatusCode)
	}
	v := rig.cloudView(t, true)
	if v.Cloud != nil || len(v.Workers) != 1 || !v.Workers[0].Cloud {
		t.Errorf("remote view: %+v", v)
	}
	for _, r := range rig.fake.Requests()[before:] {
		if r.Method != "GET" {
			t.Errorf("a remote device reached Code Factory Cloud: %s %s", r.Method, r.Path)
		}
	}
	if len(rig.fake.CloudWorkers()) != 1 {
		t.Error("the worker went")
	}
}

// Adding is refused with Code Factory Cloud's reason when the spend cap is reached this month, as past the limit.
func TestAddCloudWorkerRefusedAtTheSpendCap(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	rig.fake.ReachSpendCap(true)
	if code, body := rig.addCloud("forge"); code != http.StatusConflict || !strings.Contains(body, "spend cap") {
		t.Errorf("at the spend cap: %d %s", code, body)
	}
	if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 0 {
		t.Errorf("the config: %+v", cfg.WorkerList())
	}
}

// A request that goes (the tab closed) once Code Factory Cloud has begun making the worker leaves no worker the Mac
// doesn't know: the create finishes and is saved.
func TestAddCloudWorkerOutlivesItsRequest(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rig.fake.Provision(func(name, _ string) (testharness.CloudWorkerHost, func(), error) {
		cancel()
		time.Sleep(200 * time.Millisecond)
		return testharness.CloudWorkerHost{Host: "sprites.dev", User: name}, nil, nil
	})
	r := httptestRequest("POST", "/api/workers/cloud", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+rig.local)
	r.Header.Set("Content-Type", "application/json")
	r.Body = ioNopCloser(`{"name": "forge"}`)
	serve(rig.h, r.WithContext(ctx))
	for deadline := time.Now().Add(5 * time.Second); len(rig.fake.CloudWorkers()) == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	made := len(rig.fake.CloudWorkers())
	cfg, _ := config.Load(rig.path)
	if kept := len(cfg.WorkerList()); made != kept || kept != 1 {
		t.Errorf("made at Code Factory Cloud %d, kept here %d", made, kept)
	}
}

// sshHost is an SSH server on loopback with a host key of its own, taking anyone and answering any command with exit
// status 0: its port, and its public key as an authorized_keys line.
func sshHost(t *testing.T) (port int, hostKey string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, reqs, err := nc.Accept()
					if err != nil {
						return
					}
					for r := range reqs {
						_ = r.Reply(true, nil)
						if r.Type == "exec" {
							_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
							ch.Close()
						}
					}
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
}

// A cloud worker whose host key Code Factory Cloud names is held to it: a host with another key is refused, on the
// first connection too. One with no named key connects as before, its key taken on the first connection.
func TestACloudWorkersNamedHostKeyIsPinned(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh")
	}
	port, key := sshHost(t)
	_, other := sshHost(t)
	for name, c := range map[string]struct {
		keys     []string
		creating bool // named only once the worker is ready
		connects bool
	}{
		"its key":                 {keys: []string{key}, connects: true},
		"its key among others":    {keys: []string{other, key + " its comment"}, connects: true},
		"another key":             {keys: []string{other}},
		"another key, once ready": {keys: []string{other}, creating: true},
		"no key named":            {connects: true},
	} {
		t.Run(name, func(t *testing.T) {
			rig := startCloudWorkers(t, cloudWithWorkers)
			rig.signIn(t)
			rig.fake.Provision(func(name, _ string) (testharness.CloudWorkerHost, func(), error) {
				h := testharness.CloudWorkerHost{Host: "127.0.0.1", User: name, Port: port}
				if !c.creating {
					h.HostKeys = c.keys
				}
				return h, nil, nil
			})
			rig.fake.HoldWorkersCreating(c.creating)
			if code, body := rig.addCloud("forge"); code != http.StatusOK {
				t.Fatalf("add: %d %s", code, body)
			}
			if c.creating {
				rig.fake.NameHostKeys("forge", c.keys)
				rig.fake.HoldWorkersCreating(false)
			}
			rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" && w.Readiness != nil })
			for _, when := range []string{"first", "second"} {
				out, err := exec.Command("ssh", "-F", filepath.Join(rig.dir, workers.SSHConfigName), "-o", "BatchMode=yes",
					"-o", "ConnectTimeout=10", "--", "forge", "true").CombinedOutput()
				if (err == nil) != c.connects {
					t.Errorf("the %s connection: %v, want connected %v\n%s", when, err, c.connects, out)
				}
				if err != nil && !strings.Contains(string(out), "Host key verification failed") {
					t.Errorf("the %s connection was refused for another reason: %s", when, out)
				}
			}
			if cfg, _ := config.Load(rig.path); cfg == nil || len(cfg.WorkerList()) != 1 || len(cfg.WorkerList()[0].Cloud.HostKeys) != len(c.keys) {
				t.Errorf("in the config: %+v", cfg.WorkerList())
			}
		})
	}
}

// While a cloud worker is made it is held, until its host keys are in the ssh config.
func TestACloudWorkerIsHeldUntilItsHostKeysAreSaved(t *testing.T) {
	_, key := sshHost(t)
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	rig.fake.Provision(func(name, _ string) (testharness.CloudWorkerHost, func(), error) {
		return testharness.CloudWorkerHost{Host: "sprites.dev", User: name}, nil, nil
	})
	rig.fake.HoldWorkersCreating(true)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	if !rig.h.HoldsWorker("forge") {
		t.Error("not held while it is made")
	}
	rig.fake.NameHostKeys("forge", []string{key})
	rig.fake.HoldWorkersCreating(false)
	rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "" && w.Readiness != nil })
	if rig.h.HoldsWorker("forge") {
		t.Error("still held once ready")
	}
	if b, _ := os.ReadFile(filepath.Join(rig.dir, workers.SSHConfigName)); !strings.Contains(string(b), "StrictHostKeyChecking yes") {
		t.Errorf("not held to its keys:\n%s", b)
	}
}

// A cloud worker still being made when Code Factory restarts is held by the new run too, which takes up the wait and
// pins the host keys named since.
func TestACloudWorkerStillBeingMadeIsTakenUpAfterARestart(t *testing.T) {
	_, key := sshHost(t)
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	rig.fake.Provision(func(name, _ string) (testharness.CloudWorkerHost, func(), error) {
		return testharness.CloudWorkerHost{Host: "sprites.dev", User: name}, nil, nil
	})
	rig.fake.HoldWorkersCreating(true)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}

	// The restart: a new server on the same config file and folder.
	path := filepath.Join(t.TempDir(), "config.json")
	saved, err := os.ReadFile(rig.path)
	if err == nil {
		err = os.WriteFile(path, saved, 0o600) // a copy: the first run's wait goes on in this process, and mustn't do the second's work
	}
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	next := server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rig.local)})
	next.Jobs = &jobs.Manager{Cfg: cfg, Store: rig.store}
	next.Workers = rig.checker
	next.CloudDir = rig.dir
	next.WriteSSHConfig = func() error { return nil }
	next.ResumeCloudWorkers()
	if !next.HoldsWorker("forge") {
		t.Error("not held after the restart")
	}
	rig.fake.NameHostKeys("forge", []string{key})
	rig.fake.HoldWorkersCreating(false)
	for deadline := time.Now().Add(15 * time.Second); next.HoldsWorker("forge"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still held once ready")
		}
	}
	wk, _ := cfg.Worker("forge")
	if wk.Cloud == nil || wk.Cloud.Creating || len(wk.Cloud.HostKeys) != 1 || wk.Cloud.HostKeys[0] != key {
		t.Errorf("saved as %+v, want its host key and no longer creating", wk.Cloud)
	}
	// Added with no sessions at once, it still gets the numbers suggested for its machine.
	for deadline := time.Now().Add(15 * time.Second); wk.SessionsAtOnce == 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("its numbers never followed its machine")
		}
		wk, _ = cfg.Worker("forge")
	}
	if wk.SessionsAtOnce != 2 || wk.ImplementersAtOnce != 4 {
		t.Errorf("%d sessions, %d implementers at once, want 2 and 4", wk.SessionsAtOnce, wk.ImplementersAtOnce)
	}
}

// A host key named once the worker is ready that isn't one fails its card with that reason, rather than being asked
// for again until the wait runs out, and the worker stays held.
func TestABrokenHostKeyNamedLaterFailsTheCard(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	rig.fake.Provision(func(name, _ string) (testharness.CloudWorkerHost, func(), error) {
		return testharness.CloudWorkerHost{Host: "sprites.dev", User: name}, nil, nil
	})
	rig.fake.HoldWorkersCreating(true)
	if code, body := rig.addCloud("forge"); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, body)
	}
	rig.fake.NameHostKeys("forge", []string{"hello"})
	rig.fake.HoldWorkersCreating(false)
	w := rig.waitWorker(t, "forge", func(w server.WorkerView) bool { return w.State == "failed" })
	if !strings.Contains(w.Error, "no usable host key") || !rig.h.HoldsWorker("forge") {
		t.Errorf("the card says %q, held %v", w.Error, rig.h.HoldsWorker("forge"))
	}
}

// A cloud worker whose ssh config entry couldn't be written is held: its alias would be another host's, or none.
func TestACloudWorkerWithNoSSHEntryIsHeld(t *testing.T) {
	rig := startCloudWorkers(t, cloudWithWorkers)
	rig.signIn(t)
	rig.h.WriteSSHConfig = func() error { return errors.New("disk full") }
	if code, body := rig.addCloud("forge"); code != http.StatusOK || !strings.Contains(body, "disk full") {
		t.Fatalf("add: %d %s", code, body)
	}
	if !rig.h.HoldsWorker("forge") {
		t.Error("not held")
	}
}

// A named host key that isn't one is refused with the worker, rather than left out, which would connect unchecked.
func TestACloudWorkerWithABrokenHostKeyIsRefused(t *testing.T) {
	_, key := sshHost(t)
	for name, bad := range map[string]string{"not a key": "hello", "two lines": key + "\n* " + key, "an option": "cert-authority " + key, "empty": ""} {
		t.Run(name, func(t *testing.T) {
			rig := startCloudWorkers(t, cloudWithWorkers)
			rig.signIn(t)
			rig.fake.Provision(func(name, _ string) (testharness.CloudWorkerHost, func(), error) {
				return testharness.CloudWorkerHost{Host: "sprites.dev", User: name, HostKeys: []string{key, bad}}, nil, nil
			})
			if code, body := rig.addCloud("forge"); code != http.StatusBadGateway {
				t.Errorf("add: %d %s", code, body)
			}
			if cfg, _ := config.Load(rig.path); len(cfg.WorkerList()) != 0 || len(rig.fake.CloudWorkers()) != 0 {
				t.Errorf("kept: %+v, at Code Factory Cloud %+v", cfg.WorkerList(), rig.fake.CloudWorkers())
			}
		})
	}
}
