package testworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Add cloud worker end to end: the fake Code Factory Cloud hands back this container as the "Sprite", which lets
// the Mac's key in only with its certificate. The worker's alias is in code-factory's own ssh config and nowhere in ~/.ssh/config,
// it passes the real readiness check over ssh, and a job started on it runs in the container. Remove deletes it at
// the fake and takes its alias away.
//
// The container has no gh sign-in: the job reaches GitHub through its grant. The container exchanges it at
// the fake, reached from the container at host.docker.internal, for tokens the container's fake gh accepts for
// acme/widgets alone; its clone and a pull request opened in its session use them. Once the job ends, its grant is
// revoked and its folder on the worker is gone.
func TestACloudWorkerIsAddedRunsAJobAndIsRemoved(t *testing.T) {
	testenv.RequireCloudSSH(t)
	w := Start(t, "--add-host=host.docker.internal:host-gateway")
	fake := testharness.StartCloud(t, testharness.CloudAccount{Login: "alice", ID: 1, Workers: true, WorkerLimit: 1})
	fake.SignInAfter(0)
	// Its jobs reach GitHub there only through the Code Factory GitHub App.
	fake.InstallApp("acme/widgets")
	deleted := make(chan string, 1)
	fake.Provision(func(name, pub string) (testharness.CloudWorkerHost, func(), error) {
		if err := w.AuthorizeCertificate(pub, testharness.CloudSSHPrincipal); err != nil {
			return testharness.CloudWorkerHost{}, nil, err
		}
		return testharness.CloudWorkerHost{Host: w.HostName, User: "cf", Port: w.Port}, func() { deleted <- name }, nil
	})
	// Its certificate is renewed every 20 to 30 seconds, so the job runs through renewals.
	fake.SSHTokenLife(40 * time.Second)
	fake.ListenForWorkers("host.docker.internal")
	fake.ServeGitHubWith(func(b []byte) error {
		cmd := w.Command("mkdir -p ~/.fake-gh && cat > ~/.fake-gh/tokens.json.new && mv ~/.fake-gh/tokens.json.new ~/.fake-gh/tokens.json")
		cmd.Stdin = bytes.NewReader(b)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%v: %s", err, out)
		}
		return nil
	})
	s := serveOnWith(t, w, testharness.Options{Workers: []testharness.Worker{}, Remote: fake.CloudConfig()})
	// No gh sign-in on the worker.
	if out, err := w.Command(`printf '{"clones":{"acme/widgets":"/home/cf/src/widgets"}}' > ~/.fake-gh/issues.json`).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	if code, b := s.Post("/api/cloud/sign-in", ""); code != http.StatusOK {
		t.Fatalf("sign-in: %d %s", code, b)
	}
	s.WaitFor("the sign-in", func() bool {
		var cs struct{ SignedIn bool }
		s.GetJSON("/api/cloud", &cs)
		return cs.SignedIn
	})
	if code, b := s.Post("/api/workers/cloud", `{"name":"forge"}`); code != http.StatusOK {
		t.Fatalf("add cloud worker: %d %s", code, b)
	}
	type view struct {
		Workers []struct {
			Alias     string
			State     string
			Error     string
			Readiness *workers.Readiness
		}
	}
	var last view
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(250 * time.Millisecond) {
		last = view{} // a field the answer leaves out (its state, once checked) mustn't keep the last answer's
		s.GetJSON("/api/workers", &last)
		if len(last.Workers) == 1 && last.Workers[0].State == "" && last.Workers[0].Readiness != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the cloud worker was never checked: %+v", last)
		}
	}
	if rd := last.Workers[0].Readiness; rd.Status != workers.Ready {
		t.Fatalf("the cloud worker's readiness: %+v", rd)
	}
	cf, err := os.ReadFile(filepath.Join(s.Dir, workers.SSHConfigName))
	if err != nil || !strings.Contains(string(cf), "Host forge\n") {
		t.Errorf("code-factory's ssh config: %v\n%s", err, cf)
	}
	if b, err := os.ReadFile(filepath.Join(s.Home, ".ssh", "config")); err == nil && strings.Contains(string(b), "forge") {
		t.Errorf("~/.ssh/config has the cloud worker:\n%s", b)
	}
	if fi, err := os.Stat(filepath.Join(s.Dir, workers.CloudKeyName)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the cloud-worker key: %v %v", fi, err)
	}

	// Its check can be in a moment before Code Factory has marked it made.
	s.WaitFor("its setup to be finished", func() bool {
		code, _ := s.Post("/api/worker/finish", `{"alias":"forge"}`)
		return code == http.StatusOK
	})
	code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":3,"worker":"forge"}`)
	var out struct {
		Job startedJob `json:"job"`
	}
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
		t.Fatalf("start on the cloud worker: %d %s", code, b)
	}
	waitFor(t, w, "tmux -L code-factory capture-pane -p -t code-factory:"+out.Job.Name, "fake claude: session "+out.Job.SessionID)
	if g := fake.Grants(); len(g) != 1 || g[0].Job != out.Job.ID || g[0].Repo != "acme/widgets" || g[0].Worker != "forge" {
		t.Errorf("grants %+v", g)
	}
	if out, err := w.Command("gh auth status").CombinedOutput(); err == nil {
		t.Errorf("gh is signed in on the worker: %s", out)
	}
	if o, err := w.Command("tmux -L code-factory send-keys -t code-factory:" + out.Job.Name +
		" '!sh gh pr create --repo acme/widgets --head " + out.Job.Name + " --title Gears --body Built' Enter").CombinedOutput(); err != nil {
		t.Fatalf("typing: %v\n%s", err, o)
	}
	waitFor(t, w, "cat ~/.fake-claude/sh-"+out.Job.SessionID+".txt", "https://github.com/acme/widgets/pull/1\nexit 0")
	if len(fake.MintedTokens()) == 0 {
		t.Error("no token was exchanged")
	}
	folder := "~/.code-factory/grants/" + out.Job.ID
	waitFor(t, w, "stat -c %a "+folder+" "+folder+"/grant.json", "700\n600")

	testAnOpenTerminalOutlivesItsToken(t, w, s, fake, out.Job)

	if code, b := s.Post("/api/worker/remove", `{"alias":"forge"}`); code != http.StatusConflict {
		t.Errorf("remove with a job: %d %s", code, b)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+out.Job.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	waitFor(t, w, "[ -e "+folder+" ] || echo gone", "gone")
	s.WaitFor("the grant revoked", func() bool { g := fake.Grants(); return len(g) == 1 && g[0].Revoked })
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(250 * time.Millisecond) {
		code, b = s.Post("/api/worker/remove", `{"alias":"forge"}`)
		if code == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("remove: %d %s", code, b)
		}
	}
	select {
	case name := <-deleted:
		if name != "forge" {
			t.Errorf("deleted %s", name)
		}
	default:
		t.Error("not deleted at Code Factory Cloud")
	}
	if cf, _ := os.ReadFile(filepath.Join(s.Dir, workers.SSHConfigName)); strings.Contains(string(cf), "forge") {
		t.Errorf("its alias is still in code-factory's ssh config:\n%s", cf)
	}
}

// testAnOpenTerminalOutlivesItsToken: with the job's terminal open, the certificate is renewed, and the terminal carries on.
// Then the host closes the connection it is on, as it does when the token that was opened with ends: the terminal closes as
// one whose worker can't be reached, which the page opens again, and the job is there as it was.
func testAnOpenTerminalOutlivesItsToken(t *testing.T, w Worker, s *testharness.Server, fake *testharness.Cloud, job startedJob) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	open := func() *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/api/term?cols=100&rows=30&job="+job.ID,
			&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}}, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	says := func(c *websocket.Conn, text string) {
		t.Helper()
		if err := c.Write(ctx, websocket.MessageBinary, []byte(text+"\r")); err != nil {
			t.Fatal(err)
		}
		var seen strings.Builder
		for !strings.Contains(seen.String(), "got: "+text) {
			_, data, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("reading: %v (got %q)", err, seen.String())
			}
			seen.Write(data)
		}
	}
	c := open()
	defer c.CloseNow()
	says(c, "before-the-renewal")
	had := len(fake.SSHTokens())
	for len(fake.SSHTokens()) == had {
		if ctx.Err() != nil {
			t.Fatal("the certificate was never renewed")
		}
		time.Sleep(100 * time.Millisecond)
	}
	says(c, "after-the-renewal")
	// The sshd process above the terminal's tmux client.
	kill := `p=$(pgrep -f 'tmux .*attach' | head -1); while [ "$p" -gt 1 ]; do
	case "$(ps -o args= -p "$p")" in *sshd*) kill "$p"; exit ;; esac
	p=$(ps -o ppid= -p "$p" | tr -d ' '); done; exit 1`
	if out, err := exec.Command("docker", "exec", w.Container, "sh", "-c", kill).CombinedOutput(); err != nil {
		t.Fatalf("closing the terminal's connection: %v %s", err, out)
	}
	for {
		_, _, err := c.Read(ctx)
		if err == nil {
			continue
		}
		if code := websocket.CloseStatus(err); code != term.CloseUnreachable {
			t.Fatalf("the terminal closed with %v (%v)", code, err)
		}
		break
	}
	again := open()
	defer again.CloseNow()
	says(again, "after-the-end")
}
