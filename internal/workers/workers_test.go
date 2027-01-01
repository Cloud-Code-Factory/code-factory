package workers_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// fakeSSH is an ssh that runs the command it is given on the Mac, as the worker would, with the worker's own
// home and PATH (fake tools only), and logs every call's arguments. A worker is a folder under dir: unreachable in it
// makes ssh fail with what the file says, or as a refused connection does when it is empty (exit 255), hostname is what ssh -G reports, proxy its line on
// a proxy, and kex is what ssh -v prints
// on a connection of its own; root, when there, has its /proc and /sys/fs/cgroup; kex-exit is ssh's exit code for that one, and kex-wait makes it hang.
type fakeSSH struct {
	t   *testing.T
	dir string
	bin string // the fake ssh itself
}

const fakeSSHScript = `#!/bin/sh
dir=%q
printf '%%s\n' "$*" | head -n 1 >> "$dir/calls"
alias=""; G=""; V=""; own=""
for a in "$@"; do [ "$a" = ControlPath=none ] && own=1; done
while [ $# -gt 0 ]; do
  case "$1" in
    -o|-S|-F|-p|-l|-O) shift 2 ;;
    -G) G=1; shift ;;
    -v) V=1; shift ;;
    -*) shift ;;
    *) if [ -z "$alias" ]; then alias="$1"; shift; else break; fi ;;
  esac
done
[ "$1" = "--" ] && shift
w="$dir/$alias"
if [ -n "$G" ]; then
  h="$alias"; [ -f "$w/hostname" ] && h=$(cat "$w/hostname")
  u=me; [ -f "$w/user" ] && u=$(cat "$w/user")
  echo "hostname $h"; echo "user $u"; [ -f "$w/proxy" ] && cat "$w/proxy"; exit 0
fi
if [ ! -d "$w" ] || [ -f "$w/unreachable" ]; then
  if [ -s "$w/unreachable" ]; then cat "$w/unreachable" >&2; exit 255; fi
  echo "ssh: connect to host $alias port 22: Connection refused" >&2; exit 255
fi
if [ -n "$V" ] && [ -n "$own" ]; then
  [ -f "$w/kex-wait" ] && exec sleep 30
  [ -f "$w/kex" ] && cat "$w/kex" >&2
  [ -f "$w/kex-exit" ] && exit "$(cat "$w/kex-exit")"
fi
cmd="$*"
[ -d "$w/root" ] && cmd=$(printf '%%s\n' "$cmd" | sed "s#/proc/#$w/root/proc/#g; s#/sys/fs/cgroup/#$w/root/sys/fs/cgroup/#g")
exec /usr/bin/env -i HOME="$w/home" PATH="$w/home/.local/bin" /bin/sh -c "$cmd"
`

// writeScript writes a program a test then runs. No command is started while the file is open to write: in tests that run in
// parallel, another's would inherit it, and Linux refuses to run a file open to write ("text file busy").
func writeScript(path string, body []byte, mode os.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, body, mode)
}

func newFakeSSH(t *testing.T) *fakeSSH {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "ssh")
	if err := writeScript(bin, fmt.Appendf(nil, fakeSSHScript, dir), 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeSSH{t: t, dir: dir, bin: bin}
}

// tool writes a fake command on the worker's PATH, in ~/.local/bin as claude's installer puts claude.
func (f *fakeSSH) tool(alias, name, body string) {
	f.t.Helper()
	bin := filepath.Join(f.dir, alias, "home", ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := writeScript(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSSH) remove(alias, name string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.dir, alias, "home", ".local", "bin", name)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSSH) file(alias, name, body string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(f.dir, alias, name)), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, alias, name), []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

const signedIn = `{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty"}`

// worker is a ready worker: os (Darwin or Linux) on arch, with tmux, git, gh signed in, and claude signed in for
// every config folder.
func (f *fakeSSH) worker(alias, os, arch string, cpus int) {
	f.file(alias, "hostname", alias+".lan")
	f.tool(alias, "uname", fmt.Sprintf(`case "$1" in -s) echo %s ;; -m) echo %s ;; *) echo %s ;; esac`, os, arch, os))
	f.tool(alias, "getconf", fmt.Sprintf("echo %d", cpus))
	f.tool(alias, "tmux", "exit 0")
	f.tool(alias, "git", "exit 0")
	f.tool(alias, "gh", "exit 0")
	f.tool(alias, "node", "echo v"+plugin.NodeMinimum())
	f.tool(alias, "claude", "echo '"+signedIn+"'")
	f.tool(alias, "security", "exit 0")
	f.file(alias, "home/.claude.json", onboarded)
	f.file(alias, "home/.claude-work/.claude.json", onboarded)
}

// onboarded is a .claude.json whose first-run setup is finished; notOnboarded one straight after claude auth login.
const (
	onboarded    = `{"numStartups": 3, "hasCompletedOnboarding": true, "oauthAccount": {"emailAddress": "me@x.com"}}`
	notOnboarded = `{"numStartups": 0, "oauthAccount": {"emailAddress": "me@x.com"}}`
)

func (f *fakeSSH) calls() []string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (f *fakeSSH) ssh() workers.SSH {
	return workers.SSH{Bin: f.bin, ControlDir: filepath.Join(f.dir, "control"), Path: "/nowhere", Fly: filepath.Join(f.dir, "fly")}
}

var accounts = []workers.Account{{Name: ""}, {Name: "work", Dir: "~/.claude-work"}}

// A worker with everything is Ready, with its OS, CPU and CPU count detected.
func TestReadyWorker(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Darwin", "arm64", 10)
	r := f.ssh().Check(context.Background(), "mini", accounts)
	if r.Status != workers.Ready || len(r.Missing) != 0 {
		t.Fatalf("readiness %+v", r)
	}
	if r.OS != "darwin" || r.Arch != "arm64" || r.CPUs != 10 {
		t.Errorf("detected %s/%s, %d CPUs", r.OS, r.Arch, r.CPUs)
	}
	f.worker("box", "Linux", "x86_64", 4)
	if r := f.ssh().Check(context.Background(), "box", accounts); r.Status != workers.Ready || r.OS != "linux" || r.Arch != "amd64" {
		t.Errorf("linux box: %+v", r)
	}
}

// Every call goes without a prompt (BatchMode) over the worker's one shared connection (ControlMaster).
func TestChecksUseOneSharedConnection(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "aarch64", 2)
	f.ssh().Check(context.Background(), "mini", accounts)
	f.ssh().Check(context.Background(), "mini", accounts)
	paths := map[string]bool{}
	for _, c := range f.calls() {
		if strings.Contains(c, "-G") {
			continue
		}
		for _, want := range []string{"BatchMode=yes", "ControlMaster=auto", "ControlPersist=", "ControlPath="} {
			if !strings.Contains(c, want) {
				t.Errorf("call %q lacks %s", c, want)
			}
		}
		_, p, _ := strings.Cut(c, "ControlPath=")
		p, _, _ = strings.Cut(p, " ")
		paths[p] = true
	}
	if len(paths) != 1 {
		t.Errorf("the calls' connections: %v, want one", paths)
	}
	for p := range paths {
		// A Unix socket's path can't be longer than 103 bytes: %C is 40, and the master first listens on it plus
		// a temporary "." and 16 random characters.
		if n := len(strings.Replace(p, "%C", strings.Repeat("c", 40), 1)) + 17; n > 103 {
			t.Errorf("ControlPath %s is %d bytes: too long for a socket", p, n)
		}
	}
}

// A short control folder is used as given.
func TestAShortControlFolderIsUsedAsGiven(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "aarch64", 2)
	s := f.ssh()
	s.ControlDir = "/tmp/cf-short"
	t.Cleanup(func() { _ = os.RemoveAll("/tmp/cf-short") })
	s.Check(context.Background(), "mini", accounts)
	for _, c := range f.calls() {
		if !strings.Contains(c, "-G") && !strings.Contains(c, "ControlPath=/tmp/cf-short/%C") {
			t.Errorf("call %q isn't on /tmp/cf-short", c)
		}
	}
}

// A folder that leaves no room for the master's temporary socket name (/tmp/<test name>/002 on Linux CI)
// gets a short stand-in.
func TestAFolderTooDeepForTheTemporarySocketGetsAStandIn(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "aarch64", 2)
	s := f.ssh()
	s.ControlDir = "/tmp/TestAWorkerWithItsMemoryFilledIsCritical1334081394/002"
	s.Check(context.Background(), "mini", accounts)
	for _, c := range f.calls() {
		if !strings.Contains(c, "-G") && strings.Contains(c, s.ControlDir) {
			t.Errorf("call %q is on the deep folder", c)
		}
	}
}

// A worker that is down, or whose alias needs a password (ssh fails in BatchMode), is Unreachable.
func TestUnreachableWorker(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	f.file("mini", "unreachable", "")
	r := f.ssh().Check(context.Background(), "mini", accounts)
	if r.Status != workers.Unreachable || !strings.Contains(r.Error, "Connection refused") {
		t.Errorf("readiness %+v", r)
	}
}

// Each missing thing is named: tmux, git, gh's sign-in, an account's claude sign-in.
func TestNotReadyNamesEachMissingItem(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.remove("box", "tmux")
	f.remove("box", "git")
	f.tool("box", "gh", `[ "$1 $2" = "auth status" ] && exit 1; exit 0`)
	f.tool("box", "claude", `if [ -n "$CLAUDE_CONFIG_DIR" ]; then echo '{"loggedIn": false}'; else echo '`+signedIn+`'; fi`)
	r := f.ssh().Check(context.Background(), "box", accounts)
	if r.Status != workers.NotReady {
		t.Fatalf("readiness %+v", r)
	}
	if want := []string{"tmux", "git", "gh sign-in"}; !slices.Equal(r.Missing, want) {
		t.Errorf("missing %q, want %q", r.Missing, want)
	}
	// The default account is usable, so the other's sign-in isn't what stops the worker's jobs.
	if want := []string{"claude sign-in for the work account (~/.claude-work on box)"}; !slices.Equal(r.Warnings, want) {
		t.Errorf("warnings %q, want %q", r.Warnings, want)
	}
}

// The work account's config folder on the worker is the same folder under the worker's home.
func TestAccountFolderIsUnderTheWorkersHome(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	home := filepath.Join(f.dir, "box", "home")
	f.tool("box", "claude", `if [ "$CLAUDE_CONFIG_DIR" = "`+home+`/.claude-work" ] || [ -z "$CLAUDE_CONFIG_DIR" ]; then echo '`+signedIn+`'; else echo '{"loggedIn": false}'; fi`)
	if r := f.ssh().Check(context.Background(), "box", accounts); r.Status != workers.Ready {
		t.Errorf("readiness %+v", r)
	}
}

// Without claude, or gh, on the worker, those are missing.
func TestMissingClaudeAndGh(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.remove("box", "claude")
	f.remove("box", "gh")
	r := f.ssh().Check(context.Background(), "box", accounts)
	if want := []string{"gh", "claude"}; !slices.Equal(r.Missing, want) {
		t.Errorf("missing %q, want %q", r.Missing, want)
	}
}

// Only macOS and Linux on amd64 or arm64 are workers.
func TestUnsupportedPlatform(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("pi", "Linux", "armv7l", 4)
	r := f.ssh().Check(context.Background(), "pi", accounts)
	if r.Status != workers.NotReady || len(r.Missing) != 1 || !strings.Contains(r.Missing[0], "armv7l") {
		t.Errorf("armv7l: %+v", r)
	}
	f.worker("bsd", "FreeBSD", "amd64", 4)
	r = f.ssh().Check(context.Background(), "bsd", accounts)
	if r.Status != workers.NotReady || len(r.Missing) != 1 || !strings.Contains(r.Missing[0], "FreeBSD") {
		t.Errorf("FreeBSD: %+v", r)
	}
}

// On a macOS worker whose login Keychain is locked, claude reads as signed out: that is "Keychain locked", not a
// missing sign-in.
func TestLockedKeychainOnMacOS(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Darwin", "arm64", 8)
	f.tool("mini", "security", `echo "security: SecKeychainCopySettings: User interaction is not allowed." >&2; exit 36`)
	f.tool("mini", "claude", `echo '{"loggedIn": false}'`)
	r := f.ssh().Check(context.Background(), "mini", accounts)
	if want := []string{"Keychain locked"}; !slices.Equal(r.Missing, want) || r.Status != workers.NotReady {
		t.Errorf("missing %q, want %q", r.Missing, want)
	}
	// Signed out with the Keychain open is a missing sign-in.
	f.tool("mini", "security", "exit 0")
	r = f.ssh().Check(context.Background(), "mini", accounts)
	if len(r.Missing) != 2 || !strings.HasPrefix(r.Missing[0], "claude sign-in for the default account (") ||
		!strings.HasPrefix(r.Missing[1], "claude sign-in for the work account (") {
		t.Errorf("missing %q", r.Missing)
	}
}

// sprite is a ready worker whose SSH host is a Fly Sprite, and a monitor whose busy says whether it has jobs.
func sprite(t *testing.T, busy *bool) (*fakeSSH, *workers.Monitor) {
	f := newFakeSSH(t)
	f.worker("sprite", "Linux", "x86_64", 8)
	f.file("sprite", "hostname", "my-box.sprites.dev")
	f.file("sprite", "user", "my-box--default--myorg")
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }, Reach: &workers.Reach{},
		Busy: func(string) bool { return *busy }}
	return f, m
}

// connections are the calls that reach the worker: not ssh -G (it reads the config here) nor ssh -O (it talks to the
// shared connection here).
func (f *fakeSSH) connections() []string {
	var out []string
	for _, c := range f.calls() {
		if c != "" && !strings.HasPrefix(c, "-G") && !strings.Contains(c, " -G ") && !strings.Contains(c, "-O ") {
			out = append(out, c)
		}
	}
	return out
}

// A Sprite with no jobs is asleep: never checked yet or checked before, Last says so with no ssh to it, and
// keeps what its last check found. With jobs it is what its last check found, as any worker.
func TestASpriteWithNoJobsIsAsleep(t *testing.T) {
	t.Parallel()
	busy := false
	f, m := sprite(t, &busy)
	if r, ok := m.Last("sprite"); !ok || r.Status != workers.Asleep || r.LastStatus != "" {
		t.Fatalf("before any check: %+v %v", r, ok)
	}
	if got := f.connections(); len(got) != 0 {
		t.Fatalf("ssh to an asleep Sprite: %q", got)
	}
	if r := m.Check(context.Background(), "sprite"); r.Status != workers.Ready {
		t.Fatalf("a check by hand: %+v", r)
	}
	if r, ok := m.Last("sprite"); !ok || r.Status != workers.Asleep || r.LastStatus != workers.Ready || r.CPUs != 8 || r.Checked.IsZero() {
		t.Errorf("after a check, with no jobs: %+v %v", r, ok)
	}
	busy = true
	if r, _ := m.Last("sprite"); r.Status != workers.Ready || r.LastStatus != "" {
		t.Errorf("with a job: %+v", r)
	}
}

// A worker that isn't a Sprite is never asleep, jobs or none.
func TestOnlyASpriteSleeps(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: f.ssh(), Busy: func(string) bool { return false }}
	if _, ok := m.Last("mini"); ok {
		t.Error("a check before any ran")
	}
	m.Check(context.Background(), "mini")
	if r, _ := m.Last("mini"); r.Status != workers.Ready {
		t.Errorf("last %+v", r)
	}
}

// A Sprite that can't be reached shows Unreachable, not asleep, so it is tried again until it is back.
func TestAnUnreachableSpriteIsntAsleep(t *testing.T) {
	t.Parallel()
	busy := false
	f, m := sprite(t, &busy)
	f.file("sprite", "unreachable", "")
	m.Check(context.Background(), "sprite")
	if r, _ := m.Last("sprite"); r.Status != workers.Unreachable {
		t.Errorf("last %+v", r)
	}
}

// Rest closes an asleep Sprite's shared connection (ssh -O stop) once it is asleep, and again after a check by hand
// opened it; a Sprite with jobs keeps it.
func TestRestClosesAnAsleepSpritesConnection(t *testing.T) {
	t.Parallel()
	busy := true
	f, m := sprite(t, &busy)
	m.Check(context.Background(), "sprite")
	exits := func() int {
		n := 0
		for _, c := range f.calls() {
			if strings.Contains(c, "-O stop") {
				n++
			}
		}
		return n
	}
	if m.Rest(context.Background(), "sprite") || exits() != 0 {
		t.Fatalf("with jobs: rested, %d exits", exits())
	}
	busy = false
	if !m.Rest(context.Background(), "sprite") || exits() != 1 {
		t.Fatalf("its last job ended: %d exits, want 1", exits())
	}
	m.Rest(context.Background(), "sprite")
	if exits() != 1 {
		t.Errorf("asleep still: %d exits, want 1", exits())
	}
	m.Check(context.Background(), "sprite")
	m.Rest(context.Background(), "sprite")
	if exits() != 2 {
		t.Errorf("after a check by hand: %d exits, want 2", exits())
	}
	for _, c := range f.calls() {
		if strings.Contains(c, "-O stop") && (!strings.Contains(c, "ControlPath=") || !strings.HasSuffix(c, "-- sprite")) {
			t.Errorf("exit %q", c)
		}
	}
}

// The aliases offered are the Hosts in ~/.ssh/config and the files it includes, without patterns.
func TestAliases(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "conf.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "Include conf.d/*\nHost mini box # the # two\nHost\ttab\nHost = \"quoted\"\n  HostName 10.0.0.2\nHost *.example.net !x\nhost   sprite\nMatch all\n"
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "conf.d", "lan"), []byte("Host=nas\nHost mini\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := workers.Aliases(filepath.Join(dir, "config"))
	if want := []string{"box", "mini", "nas", "quoted", "sprite", "tab"}; !slices.Equal(got, want) {
		t.Errorf("aliases %q, want %q", got, want)
	}
	if got := workers.Aliases(filepath.Join(dir, "none")); len(got) != 0 {
		t.Errorf("no file: %q", got)
	}
}

// The monitor keeps each worker's last check, until the worker is forgotten.
func TestMonitorKeepsTheLastCheck(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }}
	if _, ok := m.Last("mini"); ok {
		t.Fatal("a check before any ran")
	}
	if r := m.Check(context.Background(), "mini"); r.Status != workers.Ready {
		t.Fatalf("check %+v", r)
	}
	if r, ok := m.Last("mini"); !ok || r.Status != workers.Ready {
		t.Errorf("last %+v %v", r, ok)
	}
	m.Forget("mini")
	if _, ok := m.Last("mini"); ok {
		t.Error("kept after Forget")
	}
}

// The stand-in under /tmp is a predictable name another user could make first: one that isn't this user's own,
// private folder (made by someone else, open to others, or a link) isn't used, and the calls go without a shared
// connection rather than over a socket someone else may be listening on.
func TestAControlFolderOthersCanWriteIsNotUsed(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "aarch64", 2)
	s := f.ssh()
	s.ControlDir = filepath.Join("/tmp", strings.Repeat("d", 80))
	s.Check(context.Background(), "mini", accounts)
	standIn := ""
	for _, c := range f.calls() {
		if _, p, ok := strings.Cut(c, "ControlPath="); ok {
			standIn, _, _ = strings.Cut(p, " ")
			standIn = filepath.Dir(standIn)
		}
	}
	if standIn == "" || !strings.HasPrefix(standIn, "/tmp/") {
		t.Fatalf("stand-in %q", standIn)
	}
	t.Cleanup(func() { _ = os.RemoveAll(standIn) })
	if fi, err := os.Lstat(standIn); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("stand-in %v, %v: want a private folder", fi, err)
	}
	check := func(what string) {
		t.Helper()
		_ = os.Remove(filepath.Join(f.dir, "calls"))
		s.Check(context.Background(), "mini", accounts)
		for _, c := range f.calls() {
			if strings.Contains(c, "-G") {
				continue
			}
			if strings.Contains(c, standIn) || !strings.Contains(c, "ControlMaster=no") {
				t.Errorf("%s: call %q", what, c)
			}
		}
	}
	if err := os.Chmod(standIn, 0o777); err != nil {
		t.Fatal(err)
	}
	check("a folder anyone can write")
	if err := os.Remove(standIn); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), standIn); err != nil {
		t.Fatal(err)
	}
	check("a link")
}

// A missing sign-in names the account's folder on the worker and the command that signs it in there: a named
// account's with its CLAUDE_CONFIG_DIR, the default account's as ~/.claude without; each runs claude from where the
// check found it, ~/.local/bin here, which an ssh session's PATH often lacks.
func TestMissingSignInNamesTheFolderAndTheCommand(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("cf-linux", "Linux", "x86_64", 4)
	f.tool("cf-linux", "claude", `echo '{"loggedIn": false}'`)
	r := f.ssh().Check(context.Background(), "cf-linux", accounts)
	// The console offers the command beside its Sign in, so the missing item names only the account and folder;
	// MissingWithSignIn adds the command, for the CLI.
	want := []string{
		"claude sign-in for the default account (~/.claude on cf-linux)",
		"claude sign-in for the work account (~/.claude-work on cf-linux)",
	}
	if r.Status != workers.NotReady || !slices.Equal(r.Missing, want) {
		t.Errorf("missing %q, want %q", r.Missing, want)
	}
	wantWith := []string{
		"claude sign-in for the default account (~/.claude on cf-linux; sign in there with: ssh -t cf-linux '~/.local/bin/claude auth login')",
		"claude sign-in for the work account (~/.claude-work on cf-linux; sign in there with: ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login')",
	}
	if got := r.MissingWithSignIn("cf-linux"); !slices.Equal(got, wantWith) {
		t.Errorf("missing with sign-in %q, want %q", got, wantWith)
	}
	wantAccounts := []workers.AccountCheck{
		{Name: "", Dir: "~/.claude", SignIn: "ssh -t cf-linux '~/.local/bin/claude auth login'"},
		{Name: "work", Dir: "~/.claude-work", SignIn: "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude auth login'"},
	}
	if !slices.Equal(r.Accounts, wantAccounts) {
		t.Errorf("accounts %+v, want %+v", r.Accounts, wantAccounts)
	}
}

// A folder outside home is named by its full path, and a path the shell would split is quoted; so is claude's.
func TestSignInCommandQuotesTheFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		alias, claude, dir, want string
	}{
		{"box", "", "/srv/claude", `ssh -t box 'CLAUDE_CONFIG_DIR=/srv/claude claude auth login'`},
		{"box", "", "~/my claude", `ssh -t box 'CLAUDE_CONFIG_DIR="$HOME"/'\''my claude'\'' claude auth login'`},
		{"box", "/opt/homebrew/bin/claude", "", `ssh -t box '/opt/homebrew/bin/claude auth login'`},
		{"box", "~/my bin/claude", "", `ssh -t box '"$HOME"/'\''my bin/claude'\'' auth login'`},
	} {
		if got := workers.SignInCommand(c.alias, c.claude, c.dir); got != c.want {
			t.Errorf("%s %s %s: %s, want %s", c.alias, c.claude, c.dir, got, c.want)
		}
	}
}

// claude found outside the worker's home is run by its full path.
func TestSignInCommandRunsClaudeWhereFound(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.remove("box", "claude")
	other := filepath.Join(f.dir, "box", "opt")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeScript(filepath.Join(other, "claude"), []byte("#!/bin/sh\necho '{\"loggedIn\": false}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ssh := f.ssh()
	ssh.Path = other
	r := ssh.Check(context.Background(), "box", accounts[:1])
	if want := "ssh -t box '" + filepath.Join(other, "claude") + " auth login'"; len(r.Accounts) != 1 || r.Accounts[0].SignIn != want {
		t.Errorf("accounts %+v, want sign-in %s", r.Accounts, want)
	}
}

// The worker's login for an account is compared with the Mac's: a different email or organization is a
// warning naming the account and both logins, and the worker stays Ready; the same login, or one side not saying,
// is no warning.
func TestADifferentLoginIsAWarning(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("cf-linux", "Linux", "x86_64", 4)
	f.tool("cf-linux", "claude", `if [ -n "$CLAUDE_CONFIG_DIR" ]; then
  echo '{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "email": "a@x.com", "orgId": "o1", "orgName": "X"}'
else
  echo '{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "email": "me@y.com", "orgId": "o2", "orgName": "Y"}'
fi`)
	check := func(local []workers.Identity) workers.Readiness {
		t.Helper()
		accs := slices.Clone(accounts)
		for i := range accs {
			accs[i].Local = local[i]
		}
		return f.ssh().Check(context.Background(), "cf-linux", accs)
	}
	r := check([]workers.Identity{{Email: "me@y.com", OrgID: "o2", OrgName: "Y"}, {Email: "b@y.com", OrgID: "o2", OrgName: "Y"}})
	if r.Status != workers.Ready {
		t.Fatalf("a different login made it %+v", r)
	}
	want := []string{"the work account is signed in as a@x.com (X) on cf-linux but b@y.com (Y) on the Mac: its jobs there run, and count usage, as a@x.com (X)"}
	if !slices.Equal(r.Warnings, want) {
		t.Errorf("warnings %q, want %q", r.Warnings, want)
	}
	if r.Accounts[1].Login != "a@x.com (X)" || !r.Accounts[1].SignedIn || r.Accounts[1].Differs != "b@y.com (Y)" {
		t.Errorf("work account %+v", r.Accounts[1])
	}
	if r.Accounts[0].Login != "me@y.com (Y)" || r.Accounts[0].Differs != "" {
		t.Errorf("default account %+v", r.Accounts[0])
	}
	// Signed in as another login, the account is offered Sign in there all the same; the same login isn't.
	if w := r.Accounts[1].SignIn; !strings.HasPrefix(w, "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work ") || !strings.HasSuffix(w, " auth login'") || r.Accounts[0].SignIn != "" {
		t.Errorf("sign in: work %q, default %q", r.Accounts[1].SignIn, r.Accounts[0].SignIn)
	}
	if !r.Accounts[1].OtherLogin() || r.Accounts[0].OtherLogin() || !r.OtherLogin("work") || r.OtherLogin("") || r.OtherLogin("nope") {
		t.Errorf("other login: %+v", r.Accounts)
	}
	// The same email in another organization differs too.
	r = check([]workers.Identity{{}, {Email: "a@x.com", OrgID: "o2", OrgName: "Y"}})
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "a@x.com (Y) on the Mac") {
		t.Errorf("another organization: %q", r.Warnings)
	}
	// The same login, or the Mac not saying, is no warning.
	for _, local := range [][]workers.Identity{
		{{Email: "me@y.com", OrgID: "o2"}, {Email: "a@x.com", OrgID: "o1"}},
		{{}, {}},
		{{Email: "me@y.com"}, {OrgID: "o1"}},
	} {
		if r := check(local); len(r.Warnings) != 0 || r.Status != workers.Ready {
			t.Errorf("local %+v: %+v", local, r)
		}
	}
	// The worker not saying is no warning either.
	f.tool("cf-linux", "claude", "echo '"+signedIn+"'")
	if r := check([]workers.Identity{{Email: "me@y.com"}, {Email: "b@y.com"}}); len(r.Warnings) != 0 || r.Accounts[1].Login != "" {
		t.Errorf("the worker not saying: %+v", r)
	}
}

// A remote device's readiness (ForRemote) swaps only each account's different-login warning for one naming no
// login: any other warning reaches it as it is, in its place.
func TestForRemoteKeepsOtherWarnings(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("cf-linux", "Linux", "x86_64", 4)
	f.tool("cf-linux", "claude", `echo '{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "email": "a@x.com", "orgName": "X"}'`)
	accs := slices.Clone(accounts)
	accs[1].Local = workers.Identity{Email: "b@y.com", OrgName: "Y"}
	r := f.ssh().Check(context.Background(), "cf-linux", accs)
	if len(r.Warnings) != 1 {
		t.Fatalf("warnings %q", r.Warnings)
	}
	other := "the worker's clock is 5 minutes off"
	r.Warnings = []string{other, r.Warnings[0]}
	remote := r.ForRemote("cf-linux")
	want := []string{other, "the work account is signed in to another login on cf-linux than on the Mac: its jobs there run, and count usage, as that login"}
	if !slices.Equal(remote.Warnings, want) {
		t.Errorf("remote warnings %q, want %q", remote.Warnings, want)
	}
	if r.Warnings[1] == want[1] || r.Accounts[1].Login == "" {
		t.Errorf("ForRemote changed the readiness it was given: %+v", r)
	}
	if remote.Accounts[1].Login != "" || remote.Accounts[1].Differs != "another login" || !remote.Accounts[1].SignedIn {
		t.Errorf("remote work account %+v", remote.Accounts[1])
	}
}

// A worker's check is stale once the Mac's logins for the accounts change since it ran, as when the first read
// of them lands after the worker was checked: the check before couldn't warn of another login there.
func TestMonitorCheckIsStaleWhenLoginsChange(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	accs := slices.Clone(accounts)
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return slices.Clone(accs) }}
	if m.Stale("mini") {
		t.Error("stale before any check")
	}
	m.Check(context.Background(), "mini")
	if m.Stale("mini") {
		t.Error("stale right after its check")
	}
	accs[1].Local = workers.Identity{Email: "b@y.com"}
	if !m.Stale("mini") {
		t.Error("not stale once a login here is known")
	}
	m.Check(context.Background(), "mini")
	if m.Stale("mini") {
		t.Error("stale after checking again")
	}
	accs = accs[:1]
	if !m.Stale("mini") {
		t.Error("not stale once the accounts changed")
	}
}

// loginWorker is a stand-in worker for LoginScript: a home, and a claude on PATH that records its CLAUDE_CONFIG_DIR
// ("unset" when it is) and pid, prints a link, and exits 0 on the code good#code, 1 on any other.
func loginWorker(t *testing.T) (home, bin string) {
	t.Helper()
	home, bin = t.TempDir(), t.TempDir()
	claude := "#!/bin/sh\necho \"${CLAUDE_CONFIG_DIR-unset}\" > \"$HOME/env\"\necho $$ > \"$HOME/pid\"\n" +
		"echo 'visit: https://claude.ai/oauth/authorize?x=1 '\nread code\necho \"got $code\"\n[ \"$code\" = 'good#code' ]\n"
	if err := writeScript(filepath.Join(bin, "claude"), []byte(claude), 0o700); err != nil {
		t.Fatal(err)
	}
	return home, bin
}

func runLoginScript(home, bin, dir string, stdin io.Reader) *exec.Cmd {
	cmd := exec.Command("/bin/sh", "-c", workers.LoginScript(dir))
	cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH"), "CLAUDE_CONFIG_DIR=/not/this"}
	cmd.Stdin = stdin
	return cmd
}

// typeCode runs the sign-in script, types code into it and leaves its input open, as the console does, until it exits.
func typeCode(t *testing.T, home, bin, dir, code string) (string, error) {
	t.Helper()
	cmd := runLoginScript(home, bin, dir, nil)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(in, code+"\n")
	err = cmd.Wait()
	return out.String(), err
}

// The sign-in script runs claude auth login with the account's folder on the worker, made private when missing, and
// passes the code it reads to claude; the default account's runs with CLAUDE_CONFIG_DIR unset.
func TestLoginScriptPassesTheCodeToClaude(t *testing.T) {
	t.Parallel()
	home, bin := loginWorker(t)
	out, err := typeCode(t, home, bin, "~/.claude-work", "good#code")
	if err != nil || !strings.Contains(out, "got good#code") {
		t.Fatalf("the script: %v\n%s", err, out)
	}
	if env, _ := os.ReadFile(filepath.Join(home, "env")); strings.TrimSpace(string(env)) != filepath.Join(home, ".claude-work") {
		t.Errorf("CLAUDE_CONFIG_DIR was %q", env)
	}
	if fi, err := os.Stat(filepath.Join(home, ".claude-work")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder: %v %v", fi, err)
	}
	out, err = typeCode(t, home, bin, "", "bad#code")
	if err == nil || !strings.Contains(out, "got bad#code") {
		t.Fatalf("a bad code: %v\n%s", err, out)
	}
	if env, _ := os.ReadFile(filepath.Join(home, "env")); strings.TrimSpace(string(env)) != "unset" {
		t.Errorf("the default account's CLAUDE_CONFIG_DIR was %q, want unset", env)
	}
}

// Once the script's input ends (ssh killed by Cancel, or its connection gone), it kills claude: no claude auth login
// is left running on the worker.
func TestLoginScriptKillsClaudeWhenItsInputEnds(t *testing.T) {
	t.Parallel()
	home, bin := loginWorker(t)
	r, w := io.Pipe()
	cmd := runLoginScript(home, bin, "", r)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var pid int
	for range 250 {
		if b, err := os.ReadFile(filepath.Join(home, "pid")); err == nil {
			if pid, _ = strconv.Atoi(strings.TrimSpace(string(b))); pid != 0 { // the file is there before the pid is in it
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("claude never started")
	}
	_ = w.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("the script exited 0 with no code")
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the script still runs after its input ended")
	}
	if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatal("claude still runs after the script's input ended")
	}
}

// A signed-in account whose .claude.json lacks hasCompletedOnboarding: true, or that has none, hasn't finished
// Claude Code's first-run setup: every interactive session there opens on the welcome screen, so the worker isn't
// ready, and the check names the account and the command that finishes the setup. The default account's file
// is ~/.claude.json, a named account's <its folder>/.claude.json.
func TestUnfinishedSetupIsMissing(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.file("box", "home/.claude-work/.claude.json", notOnboarded)
	if err := os.Remove(filepath.Join(f.dir, "box", "home", ".claude.json")); err != nil {
		t.Fatal(err)
	}
	// A file under ~/.claude isn't the default account's.
	f.file("box", "home/.claude/.claude.json", onboarded)
	r := f.ssh().Check(context.Background(), "box", accounts)
	want := []string{
		"claude setup not finished for the default account (~/.claude on box)",
		"claude setup not finished for the work account (~/.claude-work on box)",
	}
	if r.Status != workers.NotReady || !slices.Equal(r.Missing, want) {
		t.Errorf("missing %q, want %q", r.Missing, want)
	}
	// The command shows once in the console, on the account's line; the CLI adds it.
	wantWith := []string{
		"claude setup not finished for the default account (~/.claude on box; finish it there with: ssh -t box '~/.local/bin/claude', then /exit)",
		"claude setup not finished for the work account (~/.claude-work on box; finish it there with: ssh -t box 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude', then /exit)",
	}
	if got := r.MissingWithSignIn("box"); !slices.Equal(got, wantWith) {
		t.Errorf("with the commands %q, want %q", got, wantWith)
	}
	wantAccounts := []workers.AccountCheck{
		{Name: "", Dir: "~/.claude", SignedIn: true, Setup: "ssh -t box '~/.local/bin/claude'"},
		{Name: "work", Dir: "~/.claude-work", SignedIn: true, Setup: "ssh -t box 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude'"},
	}
	if !slices.Equal(r.Accounts, wantAccounts) {
		t.Errorf("accounts %+v, want %+v", r.Accounts, wantAccounts)
	}
	// Finished, it is ready again.
	f.file("box", "home/.claude.json", onboarded)
	f.file("box", "home/.claude-work/.claude.json", onboarded)
	if r := f.ssh().Check(context.Background(), "box", accounts); r.Status != workers.Ready || len(r.Missing) != 0 || r.Accounts[1].Setup != "" {
		t.Errorf("finished: %+v", r)
	}
}

// A signed-out account is a missing sign-in only, whatever its .claude.json says.
func TestASignedOutAccountIsOnlyASignIn(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.file("box", "home/.claude-work/.claude.json", notOnboarded)
	f.tool("box", "claude", `if [ -n "$CLAUDE_CONFIG_DIR" ]; then echo '{"loggedIn": false}'; else echo '`+signedIn+`'; fi`)
	r := f.ssh().Check(context.Background(), "box", accounts)
	if len(r.Warnings) != 1 || !strings.HasPrefix(r.Warnings[0], "claude sign-in for the work account") || r.Accounts[1].Setup != "" {
		t.Errorf("readiness %+v", r)
	}
}

// The check never prints the file: it holds the account's details.
func TestTheCheckDoesNotPrintClaudeJSON(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	out, err := f.ssh().Run(context.Background(), "box", workers.ProbeScript(f.ssh(), accounts))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "me@x.com") || strings.Contains(string(out), "numStartups") {
		t.Errorf("the probe printed .claude.json:\n%s", out)
	}
}

// code-factory's own connections to a worker forward nothing, whatever the alias's config says: its checks,
// its commands and a terminal's attach (ssh -t) each turn agent and X11 forwarding off and clear port forwardings on
// the command line, which overrides ~/.ssh/config.
func TestConnectionsToAWorkerForwardNothing(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "aarch64", 2)
	s := f.ssh()
	s.Check(context.Background(), "mini", accounts)
	if _, err := s.Run(context.Background(), "mini", "true"); err != nil {
		t.Fatal(err)
	}
	if err := s.Cmd(context.Background(), "mini", "true", true).Run(); err != nil {
		t.Fatal(err)
	}
	conns := f.connections()
	if len(conns) < 3 {
		t.Fatalf("connections: %q", conns)
	}
	for _, c := range conns {
		for _, opt := range []string{"-o ForwardAgent=no", "-o ForwardX11=no", "-o ClearAllForwardings=yes"} {
			if !strings.Contains(c, opt+" ") {
				t.Errorf("connection %q lacks %s", c, opt)
			}
		}
	}
}

// A command's output is kept up to a cap (8 MiB): past it the command is stopped and the call fails naming the
// worker and the cap. The worker answered, so it isn't unreachable. Not in parallel: testharness.FakeSSH sets the environment.
func TestACommandsOutputPastTheCapFails(t *testing.T) {
	bin, _ := testharness.FakeSSH(t)
	s := workers.SSH{Bin: bin, ControlDir: filepath.Join(t.TempDir(), "ctl")}
	ctx := context.Background()
	out, err := s.Run(ctx, "cf-test", `head -c 8388608 /dev/zero`)
	if err != nil || len(out) != 8<<20 {
		t.Fatalf("8 MiB exactly: %d bytes, %v", len(out), err)
	}
	start := time.Now()
	out, err = s.Run(ctx, "cf-test", `head -c 8388609 /dev/zero; sleep 30`)
	if err == nil {
		t.Fatal("a command printing past the cap didn't fail")
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("the command wasn't stopped at the cap: took %v", time.Since(start))
	}
	if len(out) > 8<<20 {
		t.Errorf("kept %d bytes, past the cap", len(out))
	}
	if msg := err.Error(); !strings.Contains(msg, "cf-test") || !strings.Contains(msg, "8 MiB") {
		t.Errorf("error %q: want the worker and the cap named", msg)
	}
	if workers.IsUnreachable(err) {
		t.Errorf("past the cap counts as unreachable: %v", err)
	}
	var r workers.Reach
	r.Note("cf-test", err)
	if _, _, down := r.Down("cf-test"); down {
		t.Error("the worker was marked unreachable")
	}
}

// A command that ended cleanly succeeds even when something it started (a shared connection's master, a process left
// in the background) keeps its output open past the wait for it: the worker answered.
func TestACleanExitWithItsOutputHeldOpenSucceeds(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "aarch64", 2)
	out, err := f.ssh().Run(context.Background(), "mini", `echo done; (/bin/sleep 3 &)`)
	if err != nil {
		t.Fatalf("a clean exit failed: %v (unreachable: %v)", err, workers.IsUnreachable(err))
	}
	if strings.TrimSpace(string(out)) != "done" {
		t.Errorf("output %q", out)
	}
}

// A cloud worker's alias is only in code-factory's own ssh config (ADR 0013), so the sign-in and setup commands
// the card shows name that file with -F, quoted when the shell would split it; a self-run worker's stay as they were,
// though the app reaches it through the same file, which includes ~/.ssh/config.
func TestCloudWorkerCommandsNameTheSSHConfig(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("forge", "Linux", "x86_64", 4)
	f.tool("forge", "claude", `echo '{"loggedIn": false}'`)
	f.file("forge", "home/.claude-work/.claude.json", notOnboarded)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "claude", `echo '{"loggedIn": false}'`)
	ssh := f.ssh()
	ssh.Config = filepath.Join(f.dir, "my app", "ssh_config")
	ssh.Cloud = func(alias string) bool { return alias == "forge" }
	quoted := "'" + ssh.Config + "'"

	r := ssh.Check(context.Background(), "forge", accounts[:1])
	if want := "ssh -F " + quoted + " -t forge '~/.local/bin/claude auth login'"; len(r.Accounts) != 1 || r.Accounts[0].SignIn != want {
		t.Errorf("cloud worker accounts %+v, want sign-in %s", r.Accounts, want)
	}

	f.tool("forge", "claude", "echo '"+signedIn+"'")
	r = ssh.Check(context.Background(), "forge", accounts[1:])
	if want := "ssh -F " + quoted + " -t forge 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude'"; len(r.Accounts) != 1 || r.Accounts[0].Setup != want {
		t.Errorf("cloud worker accounts %+v, want setup %s", r.Accounts, want)
	}

	plain := ssh
	plain.Config = filepath.Join(f.dir, "ssh_config")
	r = plain.Check(context.Background(), "forge", accounts[1:])
	if want := "ssh -F " + plain.Config + " -t forge 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude'"; len(r.Accounts) != 1 || r.Accounts[0].Setup != want {
		t.Errorf("cloud worker accounts %+v, want setup %s", r.Accounts, want)
	}

	r = ssh.Check(context.Background(), "box", accounts[:1])
	if want := "ssh -t box '~/.local/bin/claude auth login'"; len(r.Accounts) != 1 || r.Accounts[0].SignIn != want {
		t.Errorf("self-run worker accounts %+v, want sign-in %s", r.Accounts, want)
	}
}

// Nothing connects to a held worker: every command fails as unreachable, without running ssh.
func TestAHeldWorkerIsNotConnectedTo(t *testing.T) {
	t.Parallel()
	ran := filepath.Join(t.TempDir(), "ran")
	bin := filepath.Join(t.TempDir(), "ssh")
	if err := writeScript(bin, []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := workers.SSH{Bin: bin, ControlDir: t.TempDir(), Held: func(alias string) bool { return alias == "forge" }}
	if _, err := s.Run(context.Background(), "forge", "true"); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), "still being made") {
		t.Errorf("run on a held worker: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("ssh ran for a held worker")
	}
	if _, err := s.Run(context.Background(), "mini", "true"); err != nil {
		t.Errorf("run on another: %v", err)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Error("ssh didn't run for another")
	}
}

// Once its input ends (Cancel, or the connection gone), the GitHub sign-in's script kills gh: none is left waiting on the
// worker, and git there is left alone.
func TestGitHubLoginScriptKillsGhWhenItsInputEnds(t *testing.T) {
	t.Parallel()
	home, bin := t.TempDir(), t.TempDir()
	gh := "#!/bin/sh\necho \"$*\" >> \"$HOME/calls\"\necho $$ > \"$HOME/pid.new\"; mv \"$HOME/pid.new\" \"$HOME/pid\"\nexec sleep 60\n"
	for name, body := range map[string]string{"gh": gh, "git": "#!/bin/sh\nexit 0\n"} {
		if err := writeScript(filepath.Join(bin, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r, w := io.Pipe()
	cmd := exec.Command("/bin/sh", "-c", workers.GitHubLoginScript())
	cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH")}
	cmd.Stdin = r
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var pid int
	for end := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(home, "pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("gh never started")
	}
	_ = w.Close()
	if err := cmd.Wait(); err == nil {
		t.Error("the script exited 0 though gh was killed")
	}
	if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Error("gh still runs after the script's input ended")
	}
	if b, _ := os.ReadFile(filepath.Join(home, "calls")); strings.TrimSpace(string(b)) != "auth login --hostname github.com --web --scopes workflow" {
		t.Errorf("gh ran as %q", b)
	}
}

// The check names the login gh has at github.com, which is enough even when gh auth status fails, as it does over an
// expired account beside the one in use. A remote device isn't told it, and a cloud worker has none.
func TestTheCheckNamesTheGitHubLogin(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	f.tool("box", "gh", `[ "$1 $2" = "api user" ] && { echo octocat; exit 0; }; exit 1`)
	r := f.ssh().Check(context.Background(), "box", accounts)
	if r.Status != workers.Ready || r.GitHubLogin != "octocat" {
		t.Errorf("readiness %+v, want ready, signed in to GitHub as octocat", r)
	}
	if got := r.ForRemote("box").GitHubLogin; got != "" {
		t.Errorf("a remote device was told the GitHub login %q", got)
	}
	s := f.ssh()
	s.Cloud = func(string) bool { return true }
	if r := s.Check(context.Background(), "box", accounts); r.Status != workers.Ready || r.GitHubLogin != "" {
		t.Errorf("as a cloud worker: %+v, want no GitHub login", r)
	}
	// gh prints GitHub's refusal of an expired sign-in where the login would be.
	f.tool("box", "gh", `[ "$1" = api ] && echo '{"message":"Bad credentials"}'; exit 1`)
	if r := f.ssh().Check(context.Background(), "box", accounts); !slices.Equal(r.Missing, []string{"gh sign-in"}) || r.GitHubLogin != "" {
		t.Errorf("expired: %+v, want gh sign-in missing", r)
	}
}

// A session the worker's SSH side refused is a worker that can't be reached, whatever ssh exits with, and keeps the
// reason. A script that fails and prints the same words is a script that failed.
func TestARefusedSessionIsUnreachable(t *testing.T) {
	t.Parallel()
	run := func(body string) error {
		bin := filepath.Join(t.TempDir(), "ssh")
		if err := writeScript(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		s := workers.SSH{Bin: bin, ControlDir: t.TempDir()}
		_, err := s.Run(context.Background(), "mini", "true")
		return err
	}
	for _, status := range []string{"0", "1", "255"} {
		if err := run("echo 'SSH session rejected: rate_limited' >&2; exit " + status); !workers.IsUnreachable(err) || !strings.Contains(err.Error(), "SSH session rejected: rate_limited") {
			t.Errorf("refused, exit %s: %v", status, err)
		}
	}
	if err := run("echo 'SSH session rejected: rate_limited'; exit 1"); err == nil || workers.IsUnreachable(err) {
		t.Errorf("a script printing the words: %v", err)
	}
}

// flySpent is what Fly says of a Sprite stopped at its spend limit, and saysSpent a script that prints it as ssh does.
const (
	flySpent = "This Sprite reached its spend limit of $2.00 for December 2026, so it is stopped. To start it now, an org admin " +
		"can raise the limit above this month's spend, or remove the limit. Otherwise, it can start again on January 1."
	saysSpent = "cat <<'EOF' >&2\nSSH exec failed: " + flySpent + "\nEOF\n"
)

// sshSaying is an ssh that runs body, a shell script whose $1 is the command it was given.
func sshSaying(t *testing.T, body string) workers.SSH {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/sh\nfor a; do [ \"$a\" = -G ] && { echo hostname sprites.dev; exit 0; }; done\n" +
		"while [ \"$1\" != -- ]; do shift; done; shift 2\n" + body + "\n"
	if err := writeScript(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return workers.SSH{Bin: bin, ControlDir: t.TempDir()}
}

// A Sprite stopped at its spend limit, for which ssh exits with 1, is unreachable, with that as the reason and what the
// operator can do about it: not a readiness check that failed.
func TestASpriteStoppedAtItsSpendLimitIsUnreachable(t *testing.T) {
	t.Parallel()
	s := sshSaying(t, saysSpent+"exit 1")
	r := s.Check(context.Background(), "box", accounts)
	if r.Status != workers.Unreachable || len(r.Problems) != 0 || r.Error != "box is stopped at its spend limit. Fly says: "+flySpent {
		t.Errorf("a Sprite of the operator's own: %+v", r)
	}
	s.Cloud = func(string) bool { return true }
	r = s.Check(context.Background(), "cloud-1", accounts)
	if r.Status != workers.Unreachable || len(r.Problems) != 0 || r.Error != "cloud-1 is stopped at its spend limit for this month: "+
		"it can be used again next month, or once you raise your spend cap on your Code Factory Cloud account page" {
		t.Errorf("a cloud worker: %+v", r)
	}
}

// It is tried again with backoff meanwhile, and is ready by itself once the limit is raised.
func TestAWorkerIsBackOnceItsSpendLimitIsRaised(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("box", "Linux", "x86_64", 4)
	m := &workers.Monitor{SSH: sshSaying(t, saysSpent+"exit 1"), Reach: &workers.Reach{}}
	m.Check(context.Background(), "box")
	if _, msg, down := m.Reach.Down("box"); !down || !strings.Contains(msg, "spend limit") || m.Reach.Due("box") {
		t.Errorf("down %v (%q), due %v: want it down, waiting for its next try", down, msg, m.Reach.Due("box"))
	}
	m.SSH = f.ssh()
	if r := m.Check(context.Background(), "box"); r.Status != workers.Ready {
		t.Errorf("once the limit is raised: %+v", r)
	}
	if _, _, down := m.Reach.Down("box"); down {
		t.Error("still down once it answered")
	}
}

// A script that ran on the worker and failed is one, whatever it says, Fly's very words too.
func TestAScriptThatSaysFlysWordsRan(t *testing.T) {
	t.Parallel()
	s := sshSaying(t, `exec sh -c "$1"`)
	for name, script := range map[string]string{
		"the very words":      saysSpent + "exit 1",
		"after other output":  "echo deploying >&2\n" + saysSpent + "exit 1",
		"a refused session's": "echo 'SSH session rejected: rate_limited' >&2; exit 1",
	} {
		_, err := s.Run(context.Background(), "box", script)
		if err == nil || workers.IsUnreachable(err) || !strings.HasPrefix(err.Error(), "on box: exit status 1 ") {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), "code-factory") {
			t.Errorf("%s: the mark shows: %v", name, err)
		}
	}
	if _, err := s.Run(context.Background(), "box", saysSpent); err != nil {
		t.Errorf("one that ended well: %v", err)
	}
	// An ssh connection that drops under a script says only what ssh does.
	if _, err := s.Run(context.Background(), "box", "echo dropped >&2; exit 255"); err == nil || err.Error() != "ssh box: dropped" {
		t.Errorf("a dropped connection: %v", err)
	}
}
