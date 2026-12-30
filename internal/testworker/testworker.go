// Package testworker starts a Linux worker for tests: the stub image of packaging/worker in a Docker
// container, reached over SSH the way code-factory reaches a worker (ADR 0007), by an alias in an SSH config file.
// Its claude and gh are the test harness's fakes (internal/testharness/fakeclaude, fakegh), signed in.
//
// Tests that start one skip without Docker, or fail when testenv.RequireWorkerEnv is set (CI does).
package testworker

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
)

// Image is the stub worker image's tag, and BareImage that of the one with no tools (StartBare).
const (
	Image     = "code-factory-worker:stub"
	BareImage = "code-factory-worker:bare"
)

// Label marks every container Start runs; PIDLabel names the test binary that ran it, so a later run (or Sweep) can
// tell a container whose binary died without its cleanup (killed, interrupted, timed out) from one a test binary
// running alongside, in another package or worktree, still uses.
const (
	Label    = "code-factory-testworker"
	PIDLabel = "code-factory-testworker.pid"
)

// Worker is a running worker container.
type Worker struct {
	Alias     string // the Host in Config that reaches it: ssh -F Config Alias
	Config    string // an SSH config file with only Alias in it: its port, user and a throwaway key, no prompts
	Container string // the container's id
	Arch      string // its CPU, as Go names it: amd64 or arm64
	// HostName and Port are where its sshd listens on this machine, as user cf: what a cloud worker's Host entry
	// names when the fake Code Factory Cloud hands this container back as its "Sprite".
	HostName string
	Port     int
}

// AuthorizeCertificate lets pubKey (an authorized_keys line) in as well, but only with a certificate for principal that it
// signed itself, as a cloud worker's host does. Unlike that host, it doesn't look at the token in it.
func (w Worker) AuthorizeCertificate(pubKey, principal string) error {
	if strings.ContainsAny(pubKey, "'\r\n") {
		return fmt.Errorf("not one authorized_keys line: %q", pubKey)
	}
	if out, err := w.Command("printf '%s\\n' 'cert-authority,principals=\"" + principal + "\" " + pubKey + "' >> ~/.ssh/authorized_keys").CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

// Command is `ssh -F Config Alias script`: script runs in the worker user's shell. Like code-factory's own
// connections, it forwards nothing, whatever Config says.
func (w Worker) Command(script string) *exec.Cmd {
	return exec.Command("ssh", "-F", w.Config, "-o", "ForwardAgent=no", "-o", "ForwardX11=no", "-o", "ClearAllForwardings=yes", w.Alias, script)
}

// building is an image's one build in this test binary.
type building struct {
	once sync.Once
	err  error
}

var (
	setUpOnce  sync.Once
	stub, bare building
	buildArch  string // the Docker host's CPU, which the images are built for
)

// Start builds the stub image (once per test binary), starts a container of it with a throwaway key, waits until
// ssh reaches it, and returns it; the container is removed when the test ends. It skips (or fails, under
// testenv.RequireWorkerEnv) when Docker isn't there. dockerArgs go to docker run, such as a memory limit.
func Start(t testing.TB, dockerArgs ...string) Worker {
	t.Helper()
	return start(t, &stub, Image, dockerArgs)
}

// StartBare is Start for a machine nobody has readied: it has sshd, apt, curl and sudo, and no tmux, git, gh, Node or
// claude. Its sudo asks for a password, unless a dockerArg is Passwordless. The sites those tools are downloaded from, and
// the distro's packages, which have no gh, are stand-ins on the machine itself (internal/testharness/fakedownloads,
// packaging/worker/bare-packages.sh), for the real names: nothing is fetched from the network.
func StartBare(t testing.TB, dockerArgs ...string) Worker {
	t.Helper()
	args := dockerArgs
	for _, host := range []string{"nodejs.org", "claude.ai", "cli.github.com", "download.docker.com", goDownloads} {
		args = append(args, "--add-host", host+":127.0.0.1")
	}
	return start(t, &bare, BareImage, args)
}

// goDownloads is where Go's builds are.
const goDownloads = "dl.google.com"

// StartWithoutGo is Start for a worker that can download Go, which it lacks, from the stand-in for its site.
func StartWithoutGo(t testing.TB) Worker {
	t.Helper()
	w := start(t, &stub, Image, []string{"--add-host", goDownloads + ":127.0.0.1"})
	for _, args := range [][]string{{"-d", w.Container, "/usr/local/lib/code-factory-stub/fakedownloads"},
		{w.Container, "sh", "-c", "for i in $(seq 100); do [ -e /run/fakedownloads.ready ] && exit 0; sleep 0.1; done; exit 1"}} {
		if out, err := exec.Command("docker", append([]string{"exec"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("starting the stand-in for the download sites: %v\n%s", err, out)
		}
	}
	return w
}

// Passwordless gives a bare worker (StartBare) a sudo that asks for no password.
const Passwordless = "--env=SUDO=nopasswd"

func start(t testing.TB, b *building, image string, dockerArgs []string) Worker {
	t.Helper()
	testenv.RequireWorker(t)
	setUpOnce.Do(func() {
		Sweep()
		removeOnSignal()
	})
	b.once.Do(func() { b.err = build(image) })
	if b.err != nil {
		t.Fatalf("building the worker image %s: %v", image, b.err)
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "testworker", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	args := append([]string{"run", "-d", "--rm", "--label", Label + "=1", "--label", PIDLabel + "=" + strconv.Itoa(os.Getpid()),
		"-p", "127.0.0.1::22", "-e", "AUTHORIZED_KEY=" + strings.TrimSpace(string(pub))}, dockerArgs...)
	out, err := exec.Command("docker", append(args, image)...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v\n%s", err, out)
	}
	w := Worker{Container: strings.TrimSpace(string(out)), Config: filepath.Join(dir, "ssh_config"), Arch: buildArch}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", w.Container).Run() })
	out, err = exec.Command("docker", "port", w.Container, "22/tcp").Output()
	if err != nil {
		t.Fatalf("docker port: %v", err)
	}
	host, port, ok := strings.Cut(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]), ":")
	if !ok {
		t.Fatalf("docker port said %q", out)
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	w.Alias = "cf-test-" + hex.EncodeToString(suffix)
	w.HostName = host
	if w.Port, err = strconv.Atoi(port); err != nil {
		t.Fatalf("docker port said %q", out)
	}
	config := fmt.Sprintf(`Host %s
  HostName %s
  Port %s
  User cf
  IdentityFile %s
  IdentitiesOnly yes
  BatchMode yes
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  LogLevel ERROR
  ConnectTimeout 5
`, w.Alias, host, port, key)
	if err := os.WriteFile(w.Config, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var last []byte
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		if last, err = w.Command("true").CombinedOutput(); err == nil {
			return w
		}
	}
	logs, _ := exec.Command("docker", "logs", w.Container).CombinedOutput()
	t.Fatalf("ssh never reached the worker: %v\n%s\ncontainer log:\n%s", err, last, logs)
	return w
}

// Sweep removes the worker containers left by test binaries that are gone, and keeps those of binaries still
// running. Start calls it once per test binary; make test-go calls it after go test (cmd/testworker-sweep), for the
// containers of a binary that died on a timeout.
func Sweep() {
	out, err := exec.Command("docker", "ps", "-a", "--filter", "label="+Label, "--format", `{{.ID}} {{.Label "`+PIDLabel+`"}}`).Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		id, pid, _ := strings.Cut(strings.TrimSpace(line), " ")
		if id == "" || alive(pid) {
			continue
		}
		_ = exec.Command("docker", "rm", "-f", id).Run()
	}
}

// alive says whether pid names a running process on this machine; an empty or bad pid (a container from before
// PIDLabel) is not one.
func alive(pid string) bool {
	n, err := strconv.Atoi(pid)
	if err != nil || n <= 0 {
		return false
	}
	p, err := os.FindProcess(n)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || err == syscall.EPERM
}

// removeOnSignal removes this binary's containers when it is interrupted or terminated, which skips t.Cleanup,
// then exits as the signal would have.
func removeOnSignal() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-c
		if out, err := exec.Command("docker", "ps", "-aq", "--filter", "label="+PIDLabel+"="+strconv.Itoa(os.Getpid())).Output(); err == nil {
			if ids := strings.Fields(string(out)); len(ids) > 0 {
				_ = exec.Command("docker", append([]string{"rm", "-f"}, ids...)...).Run()
			}
		}
		code := 130
		if sig == syscall.SIGTERM {
			code = 143
		}
		os.Exit(code)
	}()
}

// build builds an image of packaging/worker, its tag the CLAUDE it is built with, with the fakes built for the Docker
// host's Linux.
func build(image string) error {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..")
	arch, err := exec.Command("docker", "version", "--format", "{{.Server.Arch}}").Output()
	if err != nil {
		return fmt.Errorf("docker version: %w", err)
	}
	goarch := strings.TrimSpace(string(arch))
	buildArch = goarch
	ctx, err := os.MkdirTemp("", "testworker-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ctx)
	if err := os.CopyFS(ctx, os.DirFS(filepath.Join(root, "packaging", "worker"))); err != nil {
		return err
	}
	for out, pkg := range map[string]string{"fakeclaude": "./internal/testharness/fakeclaude", "fakegh": "./internal/testharness/fakegh",
		"fakedownloads": "./internal/testharness/fakedownloads"} {
		cmd := exec.Command("go", "build", "-o", filepath.Join(ctx, "stub", out), pkg)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+goarch, "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("go build %s: %w\n%s", pkg, err, b)
		}
	}
	_, kind, _ := strings.Cut(image, ":")
	cmd := exec.Command("docker", "build", "--platform", "linux/"+goarch, "--build-arg", "CLAUDE="+kind, "-t", image, ctx)
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker build: %w\n%s", err, b.String())
	}
	return nil
}
