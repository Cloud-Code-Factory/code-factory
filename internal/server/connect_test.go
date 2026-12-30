package server_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// aMachine is an SSH server on 127.0.0.1 that lets in the keys it is told to and answers any command with what it is
// told to say, noting the user names it was sent.
type aMachine struct {
	port int
	mu   sync.Mutex
	key  ssh.Signer
	lets map[string]bool
	says string
	sent []string
}

func newSigner(t *testing.T) (ssh.Signer, ed25519.PrivateKey) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer, key
}

func startMachine(t *testing.T) *aMachine {
	t.Helper()
	m := &aMachine{lets: map[string]bool{}, says: "os Linux\narch aarch64\ncpus 8\n"}
	m.key, _ = newSigner(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	m.port = ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go m.serve(c)
		}
	}()
	return m
}

func (m *aMachine) serve(c net.Conn) {
	defer c.Close()
	m.mu.Lock()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(conn ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.sent = append(m.sent, conn.User())
		if cert, ok := k.(*ssh.Certificate); ok {
			k = cert.Key
		}
		if !m.lets[string(k.Marshal())] {
			return nil, fmt.Errorf("not let in")
		}
		return nil, nil
	}}
	cfg.AddHostKey(m.key)
	says := m.says
	m.mu.Unlock()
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
				_, _ = ch.Write([]byte(says))
				_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
				ch.Close()
			}
		}
	}
}

func (m *aMachine) users() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string{}, m.sent...)
}

func (m *aMachine) set(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

// connectRig is a server that adds machines by their address with the real ssh, whose operator's ssh config has one alias
// (nas) and one key.
type connectRig struct {
	*workersRig
	dir, operators, key string
	signer              ssh.Signer
	closed              []string // the workers whose connection was closed, each with whether its entry was there
}

func startConnect(t *testing.T) *connectRig {
	t.Helper()
	testharness.Parallel(t)
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh")
	}
	rig := &connectRig{workersRig: startWorkers(t, `{"repos": []}`), dir: filepath.Join(t.TempDir(), "my app")}
	home := t.TempDir()
	rig.key, rig.operators = filepath.Join(home, "id_ed25519"), filepath.Join(home, "config")
	signer, key := newSigner(t)
	rig.signer = signer
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	for path, b := range map[string][]byte{
		rig.key:          pem.EncodeToMemory(block),
		rig.key + ".pub": ssh.MarshalAuthorizedKey(signer.PublicKey()),
		rig.operators:    []byte("Host nas\n  HostName nas.local\nHost *\n  IdentitiesOnly yes\n  IdentityFile " + rig.key + "\n  Port 1\n  ProxyJump nowhere.invalid\n  StrictHostKeyChecking no\n"),
	} {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	rig.h.SSHAliases = func() []string { return workers.Aliases(rig.operators) }
	rig.h.Connect = &workers.Connector{Dir: rig.dir, Include: rig.operators}
	rig.h.WriteSSHConfig = func() error {
		if err := cfg.Reload(); err != nil {
			return err
		}
		_, err := workers.WriteSSHConfig(rig.dir, rig.operators, workers.HostEntriesOf(cfg, rig.dir)...)
		return err
	}
	rig.h.CloseWorker = func(_ context.Context, alias string) {
		rig.closed = append(rig.closed, fmt.Sprintf("%s %v", alias, strings.Contains(rig.sshConfig(), "Host "+alias+"\n")))
	}
	rig.checker.results["pi"] = workers.Readiness{Status: workers.NotReady, Missing: []string{"tmux"}, OS: "linux", Arch: "arm64", CPUs: 8, Memory: 16 << 30}
	return rig
}

func (rig *connectRig) sshConfig() string {
	b, _ := os.ReadFile(filepath.Join(rig.dir, workers.SSHConfigName))
	return string(b)
}

func (rig *connectRig) connect(t *testing.T, req map[string]any) (int, server.WorkerConnect, []byte) {
	t.Helper()
	b, _ := json.Marshal(req)
	resp := rig.do("POST", "/api/worker/connect", string(b))
	var body bytes.Buffer
	_, _ = body.ReadFrom(resp.Body)
	var out server.WorkerConnect
	_ = json.Unmarshal(body.Bytes(), &out)
	return resp.StatusCode, out, body.Bytes()
}

func (rig *connectRig) workerList(t *testing.T) []config.Worker {
	t.Helper()
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.WorkerList()
}

// A machine is added by its address: its host key is shown before it is sent anything, and nothing is saved until the
// operator confirms it; then their own key connects, and its address and host key are in the config and code-factory's
// own ssh config, ahead of the operator's, which isn't written. Removing it takes both away.
func TestAMachineIsAddedByItsAddress(t *testing.T) {
	rig, m := startConnect(t), startMachine(t)
	m.lets[string(rig.signer.PublicKey().Marshal())] = true
	before, _ := os.ReadFile(rig.operators)
	req := map[string]any{"name": "pi", "address": "127.0.0.1", "user": "me", "port": m.port}

	code, got, body := rig.connect(t, req)
	if want := ssh.FingerprintSHA256(m.key.PublicKey()); code != http.StatusOK || got.Outcome != "confirm" || got.Fingerprint != want || got.KeyType != "ED25519" {
		t.Fatalf("the host key: %d %s, want %s", code, body, want)
	}
	if u := m.users(); len(u) != 0 {
		t.Errorf("the machine was sent %v before its key was confirmed", u)
	}
	if l := rig.workerList(t); len(l) != 0 || rig.sshConfig() != "" {
		t.Errorf("saved before it was confirmed: %+v\n%s", l, rig.sshConfig())
	}

	req["hostKey"] = got.HostKey
	code, got, body = rig.connect(t, req)
	if code != http.StatusOK || got.Outcome != "connected" || got.Check == nil || got.Check.Status != workers.NotReady {
		t.Fatalf("connecting: %d %s", code, body)
	}
	l := rig.workerList(t)
	hostKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(m.key.PublicKey())))
	if len(l) != 1 || l[0].Alias != "pi" || l[0].SessionsAtOnce != 2 || l[0].ImplementersAtOnce != 4 || l[0].Address == nil ||
		*l[0].Address != (config.WorkerAddress{Host: "127.0.0.1", User: "me", Port: m.port, HostKey: hostKey}) {
		t.Errorf("in the config: %+v", l)
	}
	if c := rig.sshConfig(); !strings.Contains(c, "Host pi\n") || strings.Index(c, "Host pi\n") > strings.Index(c, "Include ") {
		t.Errorf("code-factory's ssh config:\n%s", c)
	}
	if rig.h.HoldsWorker("pi") {
		t.Error("still held once added")
	}
	if _, err := os.Stat(filepath.Join(rig.dir, "connecting", "pi")); !os.IsNotExist(err) {
		t.Errorf("what adding it needed is left: %v", err)
	}
	// Changing its numbers keeps how it is reached.
	if resp := rig.do("POST", "/api/worker", `{"alias": "pi", "sessionsAtOnce": 3}`); resp.StatusCode != http.StatusOK {
		t.Errorf("change: %d", resp.StatusCode)
	}
	if l := rig.workerList(t); l[0].SessionsAtOnce != 3 || l[0].ImplementersAtOnce != 4 || l[0].Address == nil {
		t.Errorf("after a change: %+v", l)
	}
	// Each connection to it is held to that key: another one is refused, and the error says so.
	reach := workers.SSH{Config: filepath.Join(rig.dir, workers.SSHConfigName), ControlDir: t.TempDir(),
		Addressed: func(alias string) bool { return alias == "pi" }}
	if _, err := reach.Run(context.Background(), "pi", "true"); err != nil {
		t.Errorf("reaching it: %v", err)
	}
	reach.Close(context.Background(), "pi")
	other, _ := newSigner(t)
	m.set(func() { m.key, m.sent = other, nil })
	reach.ControlDir = t.TempDir()
	if _, err := reach.Run(context.Background(), "pi", "true"); !workers.IsUnreachable(err) ||
		!strings.Contains(err.Error(), "its host key isn't the one you confirmed (it is now "+ssh.FingerprintSHA256(other.PublicKey())+")") {
		t.Errorf("with another host key: %v", err)
	}
	if u := m.users(); len(u) != 0 {
		t.Errorf("a machine with another host key was sent %v", u)
	}

	if code, _, body = rig.connect(t, req); code != http.StatusConflict {
		t.Errorf("adding it again: %d %s", code, body)
	}
	if resp := rig.do("POST", "/api/worker/remove", `{"alias": "pi"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("remove: %d", resp.StatusCode)
	}
	if strings.Contains(rig.sshConfig(), "Host pi") {
		t.Errorf("its entry is left:\n%s", rig.sshConfig())
	}
	if left, _ := filepath.Glob(filepath.Join(rig.dir, "*known_hosts*")); len(left) != 0 {
		t.Errorf("its host key is left: %v", left)
	}
	if want := "pi true"; strings.Join(rig.closed, ", ") != want {
		t.Errorf("connections closed: %v, want %s", rig.closed, want)
	}
	if after, _ := os.ReadFile(rig.operators); !bytes.Equal(before, after) {
		t.Errorf("the operator's ssh config was changed:\n%s", after)
	}
}

// A worker held to its own host key never takes a connection opened without that check: by an alias of the operator's for the
// same host, user and port, or by a worker of the same name held to another key. Close finds each one's own.
func TestAWorkerHeldToItsHostKeySharesNoOthersConnection(t *testing.T) {
	testenv.RequireCloudSSH(t)
	rig, m := startConnect(t), startMachine(t)
	m.lets[string(rig.signer.PublicKey().Marshal())] = true
	// forge is a cloud worker, reached only with a certificate for its key.
	cert := &ssh.Certificate{Key: rig.signer.PublicKey(), CertType: ssh.UserCert, ValidPrincipals: []string{"me"}, ValidBefore: ssh.CertTimeInfinity}
	if err := cert.SignCert(rand.Reader, rig.signer); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Symlink(rig.key, rig.key+"-cert"), os.WriteFile(rig.key+"-cert.pub", ssh.MarshalAuthorizedKey(cert), 0o600)); err != nil {
		t.Fatal(err)
	}
	host := fmt.Sprintf("  HostName 127.0.0.1\n  User me\n  Port %d\n", m.port)
	alias := "Host lax\n" + host + "  UserKnownHostsFile /dev/null\n  StrictHostKeyChecking no\nHost *\n  IdentitiesOnly yes\n  IdentityFile " + rig.key + "\n"
	if err := os.WriteFile(rig.operators, []byte(alias), 0o600); err != nil {
		t.Fatal(err)
	}
	real := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(m.key.PublicKey())))
	other, _ := newSigner(t)
	wrong := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(other.PublicKey())))
	sockDir, err := os.MkdirTemp("/tmp", "cf-ctl") // short enough to be used as given
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	reach := workers.SSH{ControlDir: sockDir}
	hold := func(key string) {
		t.Helper()
		entries := []workers.HostEntry{
			{Alias: "pi", HostName: "127.0.0.1", User: "me", Port: m.port, KnownHosts: filepath.Join(rig.dir, "worker_known_hosts.pi"), HostKeys: []string{key}},
			{Alias: "forge", HostName: "127.0.0.1", User: "me", Port: m.port, Key: rig.key, KnownHosts: filepath.Join(rig.dir, "cloud_known_hosts.forge"), HostKeys: []string{key}},
		}
		var err error
		if reach.Config, err = workers.WriteSSHConfig(rig.dir, rig.operators, entries...); err != nil {
			t.Fatal(err)
		}
	}
	sockets := func() int {
		l, err := os.ReadDir(reach.ControlDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range l {
			if len(f.Name()) > 40 {
				t.Errorf("the socket %s is longer than ssh's own", f.Name())
			}
		}
		return len(l)
	}
	run := func(alias string) error {
		_, err := reach.Run(context.Background(), alias, "true")
		t.Cleanup(func() { reach.Close(context.Background(), alias) })
		return err
	}
	hold(wrong)
	if err := run("lax"); err != nil {
		t.Fatalf("the operator's alias: %v", err)
	}
	for _, name := range []string{"pi", "forge"} {
		if err := run(name); !workers.IsUnreachable(err) {
			t.Errorf("%s took a connection its host key wasn't checked on: %v", name, err)
		}
	}
	hold(real)
	for _, name := range []string{"pi", "forge", "pi"} {
		if err := run(name); err != nil {
			t.Errorf("%s with its own key: %v", name, err)
		}
	}
	if n := sockets(); n != 3 {
		t.Errorf("%d connections open, want one for each worker", n)
	}
	hold(wrong)
	if err := run("pi"); !workers.IsUnreachable(err) {
		t.Errorf("a worker held to another key took the connection of the one before: %v", err)
	}
	hold(real)
	for i, name := range []string{"pi", "forge", "lax"} {
		reach.Close(context.Background(), name)
		if n := sockets(); n != 2-i {
			t.Errorf("%d connections open once that of %s was closed, want %d", n, name, 2-i)
		}
	}
}

// Each way a machine can't be added has its own outcome and message, and adds nothing.
func TestAMachineThatCantBeAddedSaysWhy(t *testing.T) {
	rig, m := startConnect(t), startMachine(t)
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := closed.Addr().(*net.TCPAddr).Port
	closed.Close()
	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(m.key.PublicKey())))
	other, _ := newSigner(t)
	otherKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(other.PublicKey())))
	ecdsaKey := "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBEmKSENjQEezOmxkZMy7opKgwFB9nkt5YRrYMjNuG5N87uRgg6CLrbo5wAdT/y6v0mKV0U2w0WZ2YB/++Tpockg="
	ours := string(rig.signer.PublicKey().Marshal())
	for _, c := range []struct {
		name          string
		req           map[string]any
		lets          bool
		says          string
		outcome, text string
	}{
		{name: "no answer reading the key", req: map[string]any{"port": closedPort}, outcome: "no-answer", text: "No answer at 127.0.0.1, port"},
		{name: "no answer once confirmed", req: map[string]any{"port": closedPort, "hostKey": key}, outcome: "no-answer", text: "No answer at 127.0.0.1, port"},
		{name: "an address nobody knows", req: map[string]any{"address": "nowhere.invalid"}, outcome: "no-answer", text: "nowhere.invalid"},
		{name: "a refused key", req: map[string]any{"hostKey": key}, outcome: "key-refused", text: "refused your SSH key for the user me"},
		{name: "another host key", req: map[string]any{"hostKey": otherKey}, lets: true, outcome: "host-key-changed", text: "isn't the one you confirmed"},
		{name: "another kind of host key", req: map[string]any{"hostKey": ecdsaKey}, lets: true, outcome: "host-key-changed", text: "isn't the one you confirmed"},
		{name: "another OS", req: map[string]any{"hostKey": key}, lets: true, says: "os FreeBSD\narch amd64\ncpus 4\n", outcome: "unsupported", text: "FreeBSD"},
		{name: "another CPU", req: map[string]any{"hostKey": key}, lets: true, says: "os Linux\narch armv7l\ncpus 4\n", outcome: "unsupported", text: "armv7l"},
		{name: "the operator's alias", req: map[string]any{"name": "nas"}, outcome: "alias", text: "already a Host in your ~/.ssh/config"},
	} {
		m.set(func() {
			m.lets[ours], m.says = c.lets, c.says
		})
		req := map[string]any{"name": "pi", "address": "127.0.0.1", "user": "me", "port": m.port}
		for k, v := range c.req {
			req[k] = v
		}
		code, got, body := rig.connect(t, req)
		if code != http.StatusOK || got.Outcome != c.outcome || !strings.Contains(got.Text, c.text) {
			t.Errorf("%s: %d %s, want %s saying %q", c.name, code, body, c.outcome, c.text)
		}
		config := filepath.Join(rig.dir, "connecting", "pi", workers.SSHConfigName)
		if want := "ssh-copy-id -F '" + config + "' -i " + rig.key + ".pub pi"; c.outcome == "key-refused" && (len(got.Commands) != 1 || got.Commands[0] != want) {
			t.Errorf("%s: commands %q, want %s", c.name, got.Commands, want)
		}
	}
	if l := rig.workerList(t); len(l) != 0 || rig.sshConfig() != "" {
		t.Errorf("added: %+v\n%s", l, rig.sshConfig())
	}
}

// A name, address, user or port ssh could read as an option or a line of its config is refused, before any connection.
func TestAnAddressThatIsntOneIsRefused(t *testing.T) {
	rig := startConnect(t)
	for _, c := range []struct{ field, value string }{
		{"name", "-oProxyCommand=x"}, {"name", "a b"}, {"name", "*"}, {"name", "Pi"}, {"name", ""}, {"name", "pi\nHost x"}, {"name", "a,b"},
		{"address", "-oProxyCommand=x"}, {"address", ""}, {"address", "a b"}, {"address", "h\nProxyCommand x"}, {"address", "me@h"},
		{"address", "h:22"}, {"address", "%h"}, {"address", "$(x)"}, {"address", "fe80::1%en0"}, {"address", "h#"}, {"address", `h"`},
		{"user", "-l"}, {"user", ""}, {"user", "a b"}, {"user", "me\nProxyCommand x"}, {"user", "me@h"}, {"user", "%u"}, {"user", "${HOME}"},
		{"hostKey", "nonsense"}, {"hostKey", "ssh-ed25519 AAAA\nx"},
	} {
		req := map[string]any{"name": "pi", "address": "127.0.0.1", "user": "me", "port": 1}
		req[c.field] = c.value
		if code, _, body := rig.connect(t, req); code != http.StatusBadRequest {
			t.Errorf("%s %q: %d %s", c.field, c.value, code, body)
		}
	}
	for _, port := range []int{-1, 65536} {
		if code, _, body := rig.connect(t, map[string]any{"name": "pi", "address": "h", "user": "me", "port": port}); code != http.StatusBadRequest {
			t.Errorf("port %d: %d %s", port, code, body)
		}
	}
	code, _, body := rig.connect(t, map[string]any{"name": "pi", "address": "me@mini.local", "user": "me"})
	refusals.Check(t, "workerAddressInvalid", code, body)
	if resp := rig.remoteDo("POST", "/api/worker/connect", `{"name": "pi", "address": "127.0.0.1", "user": "me"}`); resp.StatusCode != http.StatusForbidden {
		t.Errorf("from a remote device: %d", resp.StatusCode)
	}
}

// A worker whose entry can't be written isn't kept: its name alone would reach another machine, unchecked.
func TestAMachineWhoseEntryCantBeWrittenIsntAdded(t *testing.T) {
	rig, m := startConnect(t), startMachine(t)
	m.lets[string(rig.signer.PublicKey().Marshal())] = true
	rig.h.WriteSSHConfig = func() error {
		if !rig.h.HoldsWorker("pi") {
			t.Error("not held while its entry is written")
		}
		return fmt.Errorf("disk full")
	}
	code, _, body := rig.connect(t, map[string]any{"name": "pi", "address": "127.0.0.1", "user": "me", "port": m.port,
		"hostKey": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(m.key.PublicKey())))})
	if code != http.StatusInternalServerError || !strings.Contains(string(body), "disk full") {
		t.Errorf("connecting: %d %s", code, body)
	}
	if l := rig.workerList(t); len(l) != 0 {
		t.Errorf("kept: %+v", l)
	}
}

// Two adds at once under one name: the one refused, as the name is taken, doesn't let anything connect to the other's worker
// before its entry is written.
func TestARefusedAddDoesntEndAnothersHold(t *testing.T) {
	rig, m := startConnect(t), startMachine(t)
	m.lets[string(rig.signer.PublicKey().Marshal())] = true
	write := rig.h.WriteSSHConfig
	var first atomic.Bool
	first.Store(true)
	writing, refused := make(chan struct{}), make(chan struct{})
	held := false
	rig.h.WriteSSHConfig = func() error {
		if first.CompareAndSwap(true, false) {
			close(writing)
			<-refused
			held = rig.h.HoldsWorker("pi")
		}
		return write()
	}
	wk := func() config.Worker {
		return config.Worker{Alias: "pi", SessionsAtOnce: 1, Address: &config.WorkerAddress{Host: "127.0.0.1", User: "me", Port: m.port,
			HostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(m.key.PublicKey())))}}
	}
	done := make(chan error, 1)
	go func() { done <- rig.h.AddAddressed(wk()) }()
	<-writing
	if err := rig.h.AddAddressed(wk()); err == nil {
		t.Error("a second worker was added under the name")
	}
	close(refused)
	if err := <-done; err != nil || !held {
		t.Errorf("the first add: %v, still held %v", err, held)
	}
	if rig.h.HoldsWorker("pi") {
		t.Error("held once its entry is written")
	}
}

// The ssh config is written one at a time: a slower write from an older read would take out a worker added meanwhile.
func TestTheSSHConfigIsWrittenOneAtATime(t *testing.T) {
	rig := startConnect(t)
	var now, most atomic.Int32
	rig.h.WriteSSHConfig = func() error {
		if n := now.Add(1); n > most.Load() {
			most.Store(n)
		}
		time.Sleep(20 * time.Millisecond)
		now.Add(-1)
		return nil
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { _ = rig.h.WriteSSHConfigNow() })
	}
	wg.Wait()
	if most.Load() != 1 {
		t.Errorf("%d writes at once", most.Load())
	}
}
