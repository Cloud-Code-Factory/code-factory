package workers_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const aHostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ3KhXdTwQp0kCRZrWXHwH9sBLhGRYhUfBCtbdNTPR4P"

func addressEntry(dir string) workers.HostEntry {
	return workers.HostEntry{Alias: "pi", HostName: "192.168.1.20", User: "me", Port: 2222,
		KnownHosts: filepath.Join(dir, "worker_known_hosts.pi"), HostKeys: []string{aHostKey}}
}

// The entry of a worker added by its address comes before the operator's config, whose Host * can't change where it
// connects or how its host key is checked, but still says which keys of theirs are offered.
func TestAnAddressedWorkersEntryHoldsAgainstTheOperatorsDefaults(t *testing.T) {
	t.Parallel()
	needSSH(t)
	user := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(user, []byte("Host *\n  HostName elsewhere\n  User op\n  Port 1\n  ProxyJump bastion\n  StrictHostKeyChecking no\n"+
		"  UserKnownHostsFile /dev/null\n  HostKeyAlias x\n  NoHostAuthenticationForLocalhost yes\n  HostKeyAlgorithms rsa-sha2-512\n"+
		"  CanonicalizeHostname yes\n  IdentityFile /keys/mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path, err := workers.WriteSSHConfig(dir, user, addressEntry(dir))
	if err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("ssh", "-G", "-F", path, "pi").Output()
	if err != nil {
		t.Fatal(err)
	}
	out := strings.ToLower(string(b))
	for _, want := range []string{"hostname 192.168.1.20\n", "user me\n", "port 2222\n", "identityfile /keys/mine\n", "stricthostkeychecking true\n",
		"hostkeyalias code-factory-pi\n", "nohostauthenticationforlocalhost no\n", "hostkeyalgorithms ssh-ed25519\n", "canonicalizehostname false\n",
		"userknownhostsfile " + strings.ToLower(filepath.Join(dir, "worker_known_hosts.pi")) + "\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("ssh -G pi lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "bastion") {
		t.Errorf("it goes through the operator's jump host:\n%s", out)
	}
}

// Writing the ssh config without a worker removes the host key kept for it, and no other file.
func TestARemovedWorkersHostKeyGoes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	user := filepath.Join(t.TempDir(), "config")
	for _, f := range []string{"cloud_known_hosts", "cloud_known_hosts.gone", "worker_known_hosts.pi.123", "config.json"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := func() []string {
		var out []string
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			out = append(out, e.Name())
		}
		return out
	}
	if _, err := workers.WriteSSHConfig(dir, user, addressEntry(dir)); err != nil {
		t.Fatal(err)
	}
	if want := []string{"cloud_known_hosts", "config.json", "ssh_config", "worker_known_hosts.pi", "worker_known_hosts.pi.123"}; !slices.Equal(names(), want) {
		t.Errorf("with the worker: %v, want %v", names(), want)
	}
	if _, err := workers.WriteSSHConfig(dir, user); err != nil {
		t.Fatal(err)
	}
	if want := []string{"cloud_known_hosts", "config.json", "ssh_config", "worker_known_hosts.pi.123"}; !slices.Equal(names(), want) {
		t.Errorf("without it: %v, want %v", names(), want)
	}
}

// The commands that put the operator's key on a machine copy the key ssh will offer, and make one first only when they
// have none. Not in parallel: it sets PATH and HOME.
func TestTheCommandsForARefusedKeyFollowTheKeysThereAre(t *testing.T) {
	bin := t.TempDir()
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	// An ssh whose key is always refused, offering the two usual files, and an agent with keys while the file agent is there.
	write(filepath.Join(bin, "ssh"), `#!/bin/sh
case " $* " in *" -G "*) printf 'identityfile ~/.ssh/id_rsa\nidentityfile ~/.ssh/id_ed25519\nidentitiesonly %s\n' "$(cat '`+bin+`/only' 2>/dev/null || echo no)"; exit 0 ;; esac
echo "me@192.168.1.20: Permission denied (publickey,password)." >&2
exit 255
`, 0o755)
	write(filepath.Join(bin, "ssh-add"), "#!/bin/sh\n[ -e '"+bin+"/agent' ]\n", 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	c := workers.Connector{Dir: dir, SSH: workers.SSH{Bin: filepath.Join(bin, "ssh")}}
	commands := func() []string {
		t.Helper()
		err := c.Try(context.Background(), "pi", config.WorkerAddress{Host: "192.168.1.20", User: "me", HostKey: aHostKey})
		ce, ok := err.(workers.ConnectError)
		if !ok || ce.Problem != workers.KeyRefused {
			t.Fatalf("connecting: %v", err)
		}
		return ce.Commands
	}
	copyID := "ssh-copy-id -F " + filepath.Join(dir, "connecting", "pi", workers.SSHConfigName)
	key := filepath.Join(home, ".ssh", "id_ed25519")
	expect := func(when string, want ...string) {
		t.Helper()
		if got := commands(); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	expect("no key", "ssh-keygen -t ed25519", copyID+" pi")
	write(key, "", 0o600)
	expect("a key without its public half", "ssh-keygen -y -f "+key+" > "+key+".pub", copyID+" -i "+key+".pub pi")
	write(key+".pub", "", 0o600)
	expect("a key", copyID+" -i "+key+".pub pi")
	write(filepath.Join(bin, "agent"), "", 0o600)
	expect("keys in the agent", copyID+" pi")
	write(filepath.Join(bin, "only"), "yes", 0o600)
	expect("keys in the agent that ssh doesn't offer", copyID+" -i "+key+".pub pi")
}

// A worker added by its address is only in code-factory's own ssh config, so its commands name that file.
func TestAnAddressedWorkersCommandsNameTheSSHConfig(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("pi", "Linux", "aarch64", 4)
	f.tool("pi", "claude", `echo '{"loggedIn": false}'`)
	ssh := f.ssh()
	ssh.Config = filepath.Join(f.dir, "ssh_config")
	ssh.Addressed = func(alias string) bool { return alias == "pi" }
	r := ssh.Check(context.Background(), "pi", accounts[:1])
	if want := "ssh -F " + ssh.Config + " -t pi '~/.local/bin/claude auth login'"; len(r.Accounts) != 1 || r.Accounts[0].SignIn != want {
		t.Errorf("accounts %+v, want sign-in %s", r.Accounts, want)
	}
}

// The app and the CLI each write the ssh config: one that read the config file before the other added a worker keeps its
// entry and host key.
func TestAWriteFromAnOlderReadKeepsAWorkerAddedSince(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"repos": []}`), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func() *config.Config {
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	cli, app := load(), load()
	if err := app.AddWorker(config.Worker{Alias: "pi", SessionsAtOnce: 1,
		Address: &config.WorkerAddress{Host: "192.168.1.20", User: "me", HostKey: aHostKey}}); err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []*config.Config{app, cli} {
		file, err := workers.WriteWorkersSSHConfig(cfg, dir, filepath.Join(dir, "operators"), "")
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(file); !strings.Contains(string(b), "Host pi\n") {
			t.Errorf("no entry for the worker:\n%s", b)
		}
		if _, err := os.Stat(filepath.Join(dir, "worker_known_hosts.pi")); err != nil {
			t.Error(err)
		}
	}
}
