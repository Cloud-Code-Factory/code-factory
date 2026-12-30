package testworker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// takePasswords has the worker's sshd let cf in with password as well, as a machine that doesn't have the operator's key
// yet does.
func (w Worker) takePasswords(t *testing.T, password string) {
	t.Helper()
	script := "echo 'cf:" + password + "' | chpasswd && sed -i 's/^PasswordAuthentication no/PasswordAuthentication yes/' /etc/ssh/sshd_config.d/worker.conf && kill -HUP 1"
	if out, err := exec.Command("docker", "exec", w.Container, "sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("letting passwords in: %v\n%s", err, out)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(250 * time.Millisecond) {
		out, err := w.Command("true").CombinedOutput()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("sshd never came back: %v\n%s", err, out)
		}
	}
}

// A machine added by its address, end to end: its host key is confirmed, the operator's key is refused until they paste
// the ssh-copy-id command shown, and then it is a worker like any other. A job and a terminal run there, across a restart
// of code-factory, and the commands shown work as pasted. Removing it takes its entry and host key away. The operator's
// ssh config, which names no such machine, is never written.
func TestAMachineAddedByItsAddressRunsJobs(t *testing.T) {
	w := Start(t)
	w.takePasswords(t, "a-password")
	home := t.TempDir() // the operator's: one key, which the machine doesn't have
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(sshDir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	operators := filepath.Join(sshDir, "config")
	if err := os.WriteFile(operators, []byte("Host *\n  IdentitiesOnly yes\n  IdentityFile "+key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := listing(t, sshDir)
	s := serveOnWith(t, w, testharness.Options{SSHConfig: operators, Workers: []testharness.Worker{},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
		Repos:    []testharness.Repo{{Name: "acme/gadgets", Folder: testharness.GitRepo(t), Account: "work", AutoRunsOn: []config.MachineKind{config.MyWorkers, config.TheMac}}}})

	connect := func(hostKey string) server.WorkerConnect {
		t.Helper()
		code, b := s.Post("/api/worker/connect", fmt.Sprintf(`{"name":"pi","address":%q,"user":"cf","port":%d,"hostKey":%q}`, w.HostName, w.Port, hostKey))
		var out server.WorkerConnect
		if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
			t.Fatalf("connect: %d %s", code, b)
		}
		return out
	}
	shown := connect("")
	onIt, err := exec.Command("docker", "exec", w.Container, "ssh-keygen", "-lf", "/etc/ssh/host-keys/ssh_host_ed25519_key.pub").Output()
	if err != nil || shown.Outcome != "confirm" || !strings.Contains(string(onIt), " "+shown.Fingerprint+" ") {
		t.Fatalf("the host key shown is %+v; the machine's own is %s (%v)", shown, onIt, err)
	}
	refused := connect(shown.HostKey)
	if refused.Outcome != "key-refused" || len(refused.Commands) != 1 {
		t.Fatalf("with a key it doesn't have: %+v", refused)
	}
	if after := listing(t, sshDir); after != before {
		t.Errorf("~/.ssh changed:\nbefore %s\nafter  %s", before, after)
	}
	// The command as pasted in the operator's terminal, where they type the machine's password.
	askpass := filepath.Join(t.TempDir(), "askpass")
	if err := os.WriteFile(askpass, []byte("#!/bin/sh\necho a-password\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	paste := func(command string) (string, error) {
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Env = append(os.Environ(), "HOME="+home, "SSH_ASKPASS="+askpass, "SSH_ASKPASS_REQUIRE=force", "SSH_AUTH_SOCK=")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := paste(refused.Commands[0]); err != nil {
		t.Fatalf("%s: %v\n%s", refused.Commands[0], err, out)
	}
	added := connect(shown.HostKey)
	if added.Outcome != "connected" || added.Check == nil || added.Check.Status != workers.Ready {
		t.Fatalf("with its key there: %+v %+v", added, added.Check)
	}

	// The command shown for an account whose first-run setup isn't finished there reaches the machine as pasted (here with
	// claude's sign-in status in place of its welcome screen).
	setup := ""
	for _, a := range added.Check.Accounts {
		if a.Name == "work" {
			setup = a.Setup
		}
	}
	if !strings.HasPrefix(setup, "ssh -F "+filepath.Join(s.Dir, workers.SSHConfigName)+" -t pi ") || !strings.HasSuffix(setup, "/claude'") {
		t.Fatalf("the setup command: %q (%+v)", setup, added.Check.Accounts)
	}
	if out, err := paste("timeout 20 " + strings.TrimSuffix(setup, "'") + " auth status' </dev/null"); err != nil || !strings.Contains(out, "loggedIn") {
		t.Errorf("%s: %v\n%s", setup, err, out)
	}
	if code, out := s.Workers("test", "pi"); code != 0 || !strings.Contains(out, "pi: Ready") || !strings.Contains(out, "ssh -F ") {
		t.Errorf("workers test: %d %s", code, out)
	}

	// It takes no job until its setup is finished, which a restart keeps.
	s.Restart()
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"pi"}`); code != http.StatusConflict || !strings.Contains(string(b), "being set up") {
		t.Fatalf("a start before its setup is finished: %d %s", code, b)
	}
	s.WaitFor("Finish", func() bool {
		code, _ := s.Post("/api/worker/finish", `{"alias":"pi"}`)
		return code == http.StatusOK
	})
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"pi"}`)
	var started struct {
		Job startedJob `json:"job"`
	}
	if err := json.Unmarshal(b, &started); err != nil || code != http.StatusOK {
		t.Fatalf("start: %d %s", code, b)
	}
	j := started.Job
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+j.Name, "fake claude: session "+j.SessionID)
	s.Restart()
	// The turn that ends after the restart is acted on: the job is followed there again.
	if out, err := w.Command("tmux -L code-factory send-keys -t code-factory:" + j.Name + " '!stop Built it.' Enter").CombinedOutput(); err != nil {
		t.Fatalf("typing: %v\n%s", err, out)
	}
	waitFor(t, w, "cat ~/.fake-claude/typed-"+j.SessionID+".txt", "/code-factory:pull-request")
	code, b = s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"shell","worker":"pi"}`)
	var opened struct {
		Terminal struct{ ID, Name string } `json:"terminal"`
	}
	if err := json.Unmarshal(b, &opened); err != nil || code != http.StatusOK {
		t.Fatalf("a terminal: %d %s", code, b)
	}
	waitFor(t, w, "tmux -L code-factory list-windows -t code-factory -F '#{window_name}'", opened.Terminal.Name)

	if code, b := s.Post("/api/worker/remove", `{"alias":"pi"}`); code != http.StatusConflict {
		t.Errorf("removing it with a job: %d %s", code, b)
	}
	if code, b := s.Post("/api/terminal/close", `{"id":"`+opened.Terminal.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	s.WaitFor("the worker removed", func() bool {
		code, _ := s.Post("/api/worker/remove", `{"alias":"pi"}`)
		return code == http.StatusOK
	})
	if b, _ := os.ReadFile(filepath.Join(s.Dir, workers.SSHConfigName)); strings.Contains(string(b), "Host pi") {
		t.Errorf("its entry is left:\n%s", b)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, "worker_known_hosts*")); len(left) != 0 {
		t.Errorf("its host key is left: %v", left)
	}
	if after := listing(t, sshDir); after != before {
		t.Errorf("~/.ssh changed:\nbefore %s\nafter  %s", before, after)
	}
}
