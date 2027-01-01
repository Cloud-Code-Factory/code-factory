package workers_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

func needSSH(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh here")
	}
}

// code-factory's own SSH config file is in its folder, owner-only, and includes the operator's
// ~/.ssh/config: their aliases resolve through it, and their file is never written. Not in parallel: it sets HOME.
func TestOwnSSHConfigIncludesTheOperatorsConfig(t *testing.T) {
	needSSH(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	mine := "Host mini\n  HostName mini.example.net\n  User op\n"
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	userConfig := filepath.Join(home, ".ssh", "config")
	if err := os.WriteFile(userConfig, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "with space")
	path, err := workers.WriteSSHConfig(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != dir {
		t.Errorf("the config is at %s, not in code-factory's folder %s", path, dir)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("the config's mode is %v, want owner-only", fi.Mode().Perm())
	}
	s := workers.SSH{Config: path}
	if got := s.Hostname(context.Background(), "mini"); got != "mini.example.net" {
		t.Errorf("mini resolves to %q through code-factory's config, want mini.example.net", got)
	}
	if b, _ := os.ReadFile(userConfig); string(b) != mine {
		t.Errorf("~/.ssh/config was changed:\n%s", b)
	}
}

// A configured file (a test's, -ssh-config) is included in place of ~/.ssh/config; writing again keeps the file
// owner-only even when it was left readable.
func TestOwnSSHConfigIncludesTheConfiguredFile(t *testing.T) {
	needSSH(t)
	t.Setenv("HOME", t.TempDir())
	other := filepath.Join(t.TempDir(), "ssh_config")
	if err := os.WriteFile(other, []byte("Host box\n  HostName box.example.net\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path, err := workers.WriteSSHConfig(dir, other)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if path, err = workers.WriteSSHConfig(dir, other); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("the config's mode is %v after writing again, want owner-only", fi.Mode().Perm())
	}
	s := workers.SSH{Config: path}
	if got := s.Hostname(context.Background(), "box"); got != "box.example.net" {
		t.Errorf("box resolves to %q, want box.example.net", got)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".ssh", "config")); !os.IsNotExist(err) {
		t.Errorf("~/.ssh/config was made: %v", err)
	}
}

// A path ssh's Include would read as other than itself is refused, and nothing is written: a quote or line
// break would end it, and ssh expands glob characters, backslashes, %-tokens and ${ } variables in it.
func TestOwnSSHConfigRefusesAnIncludeSSHWouldExpand(t *testing.T) {
	t.Parallel()
	for _, name := range []string{`a"b`, "a\nb", "a*", "a?", "a[1]", `a\b`, "a%h", "a${HOME}"} {
		dir := t.TempDir()
		_, err := workers.WriteSSHConfig(dir, filepath.Join(t.TempDir(), name))
		if err == nil || !strings.Contains(err.Error(), "can't include") {
			t.Errorf("including %q: %v, want refused", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, workers.SSHConfigName)); !os.IsNotExist(err) {
			t.Errorf("including %q, the config was written: %v", name, err)
		}
	}
	if _, err := workers.WriteSSHConfig(t.TempDir(), filepath.Join(t.TempDir(), "a $b ~c (d)")); err != nil {
		t.Errorf("a path with $, ~, spaces and parentheses: %v", err)
	}
}

// A cloud worker's Host entry goes in code-factory's own file, ahead of the operator's: their Host * defaults
// don't change how it is reached, and their own aliases still resolve.
func TestCloudWorkerEntriesComeBeforeTheOperatorsConfig(t *testing.T) {
	t.Parallel()
	testenv.RequireCloudSSH(t)
	user := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(user, []byte("Host mini\n  HostName mini.example.net\nHost *\n  User op\n  Port 2222\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path, err := workers.WriteSSHConfig(dir, user, workers.HostEntry{Alias: "forge", HostName: "sprites.dev",
		User: "forge--default--cfc-alice", Key: filepath.Join(dir, workers.CloudKeyName), KnownHosts: filepath.Join(dir, "known")})
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("ssh", "-G", "-F", path, "forge").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hostname sprites.dev\n", "user forge--default--cfc-alice\n", "port 22\n", "identitiesonly yes\n",
		"kexalgorithms mlkem768x25519-sha256\n", "certificatefile " + filepath.Join(dir, workers.CloudKeyName+"-cert") + "\n"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("ssh -G forge lacks %q:\n%s", want, out)
		}
	}
	if got := (workers.SSH{Config: path}).Hostname(context.Background(), "mini"); got != "mini.example.net" {
		t.Errorf("mini resolves to %q", got)
	}
}

// The cloud-worker key is made once, owner-only, and its public half is an ed25519 authorized_keys line.
func TestCloudKeyIsMadeOnce(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pub, err := workers.CloudKey(dir)
	if err != nil || !strings.HasPrefix(pub, "ssh-ed25519 ") {
		t.Fatalf("CloudKey: %q %v", pub, err)
	}
	fi, err := os.Stat(filepath.Join(dir, workers.CloudKeyName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the key: %v %v", fi, err)
	}
	if again, _ := workers.CloudKey(dir); again != pub {
		t.Errorf("made again: %q", again)
	}
	if out, err := exec.Command("ssh-keygen", "-y", "-f", filepath.Join(dir, workers.CloudKeyName)).Output(); err == nil &&
		!strings.HasPrefix(pub, strings.TrimSpace(string(out))) {
		t.Errorf("the public half %q isn't the key's %q", pub, out)
	}
}

// Two adds at once on a Mac with no cloud-worker key yet make one key, and both get its public half.
func TestCloudKeyMadeTwiceAtOnceIsOneKey(t *testing.T) {
	t.Parallel()
	for range 20 {
		dir := t.TempDir()
		const n = 8
		pubs, errs := make([]string, n), make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() { pubs[i], errs[i] = workers.CloudKey(dir) })
		}
		wg.Wait()
		for i := range n {
			if errs[i] != nil || pubs[i] != pubs[0] || pubs[i] == "" {
				t.Fatalf("CloudKey %d: %q %v; the first %q", i, pubs[i], errs[i], pubs[0])
			}
		}
	}
}
