package workers_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// kex is what OpenSSH 10.6's ssh -v prints of a connection's algorithms, among its other lines, each ended \r\n.
func kex(exchange, hostKey, fromServer, toServer string) string {
	return strings.Join([]string{
		"debug1: SSH2_MSG_KEXINIT received",
		"debug1: kex: algorithm: " + exchange,
		"debug1: kex: host key algorithm: " + hostKey,
		"debug1: kex: server->client cipher: " + fromServer + " MAC: umac-64-etm@openssh.com compression: none",
		"debug1: kex: client->server cipher: " + toServer + " MAC: umac-64-etm@openssh.com compression: none",
		"debug1: expecting SSH2_MSG_KEX_ECDH_REPLY",
		"",
	}, "\r\n")
}

const (
	goodKex    = "mlkem768x25519-sha256"
	goodKey    = "ssh-ed25519"
	goodCipher = "chacha20-poly1305@openssh.com"
	oldKex     = "diffie-hellman-group14-sha256"
)

// current and outdated are a current connection's output and one's with an outdated key exchange.
var (
	current  = kex(goodKex, goodKey, goodCipher, goodCipher)
	outdated = kex(oldKex, goodKey, goodCipher, goodCipher)
)

const outdatedWarning = "The SSH connection to mini uses an outdated key exchange (diffie-hellman-group14-sha256). " +
	"Update the SSH server on mini, or check ~/.ssh/config for a KexAlgorithms setting that forces it."

// An outdated key exchange, host key algorithm or cipher is warned of, naming the worker, the algorithm and the fix,
// and the worker stays Ready; current ones, and names we don't know, aren't.
func TestOutdatedAlgorithmsAreWarnedOf(t *testing.T) {
	t.Parallel()
	update := "Update the SSH server on mini, or check ~/.ssh/config for "
	for name, c := range map[string]struct{ out, want string }{
		"diffie-hellman": {outdated, outdatedWarning},
		"old group exchange": {kex("diffie-hellman-group-exchange-sha1", goodKey, goodCipher, goodCipher),
			"The SSH connection to mini uses an outdated key exchange (diffie-hellman-group-exchange-sha1). " + update + "a KexAlgorithms setting that forces it."},
		"ssh-rsa": {kex(goodKex, "ssh-rsa", goodCipher, goodCipher),
			"The SSH connection to mini uses an outdated host key algorithm (ssh-rsa). " + update + "a HostKeyAlgorithms setting that forces it."},
		"ssh-dss": {kex(goodKex, "ssh-dss", goodCipher, goodCipher),
			"The SSH connection to mini uses an outdated host key algorithm (ssh-dss). " + update + "a HostKeyAlgorithms setting that forces it."},
		"ssh-rsa certificate": {kex(goodKex, "ssh-rsa-cert-v01@openssh.com", goodCipher, goodCipher),
			"The SSH connection to mini uses an outdated host key algorithm (ssh-rsa-cert-v01@openssh.com). " + update + "a HostKeyAlgorithms setting that forces it."},
		"ssh-dss certificate": {kex(goodKex, "ssh-dss-cert-v01@openssh.com", goodCipher, goodCipher),
			"The SSH connection to mini uses an outdated host key algorithm (ssh-dss-cert-v01@openssh.com). " + update + "a HostKeyAlgorithms setting that forces it."},
		"CBC both ways": {kex(goodKex, goodKey, "aes128-cbc", "aes128-cbc"),
			"The SSH connection to mini uses an outdated cipher (aes128-cbc). " + update + "a Ciphers setting that forces it."},
		"CBC from the worker": {kex(goodKex, goodKey, "3des-cbc", "aes256-ctr"),
			"The SSH connection to mini uses an outdated cipher (3des-cbc). " + update + "a Ciphers setting that forces it."},
		"CBC to the worker": {kex(goodKex, goodKey, "aes256-ctr", "aes256-cbc"),
			"The SSH connection to mini uses an outdated cipher (aes256-cbc). " + update + "a Ciphers setting that forces it."},
		"all three": {kex(oldKex, "ssh-rsa", "aes128-cbc", "3des-cbc"),
			"The SSH connection to mini uses an outdated key exchange (diffie-hellman-group14-sha256), an outdated host key algorithm (ssh-rsa) and an outdated cipher (aes128-cbc, 3des-cbc). " +
				update + "a KexAlgorithms, HostKeyAlgorithms or Ciphers setting that forces them."},

		"current":              {current, ""},
		"curve25519":           {kex("curve25519-sha256", "rsa-sha2-512", "aes256-gcm@openssh.com", "aes128-ctr"), ""},
		"curve25519 at libssh": {kex("curve25519-sha256@libssh.org", "rsa-sha2-256", goodCipher, goodCipher), ""},
		"ecdh":                 {kex("ecdh-sha2-nistp256", "ecdsa-sha2-nistp256", goodCipher, goodCipher), ""},
		"sntrup":               {kex("sntrup761x25519-sha512", "ssh-ed25519-cert-v01@openssh.com", goodCipher, goodCipher), ""},
		"unknown names":        {kex("future-kex", "future-key", "future-cipher", "future-cipher"), ""},
		"ssh's own post-quantum warning": {current +
			"** WARNING: connection is not using a post-quantum key exchange algorithm.\r\n", ""},

		// With ProxyJump, the jump host's lines come first.
		"outdated jump host, current worker": {kex(oldKex, "ssh-rsa", "aes128-cbc", "aes128-cbc") + current, ""},
		"current jump host, outdated worker": {current + outdated, outdatedWarning},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeSSH(t)
			f.worker("mini", "Linux", "x86_64", 4)
			f.file("mini", "kex", c.out)
			m := &workers.Monitor{SSH: f.ssh()}
			var want []string
			if c.want != "" {
				want = []string{c.want}
			}
			if r := m.Check(context.Background(), "mini"); r.Status != workers.Ready || !slices.Equal(r.Warnings, want) {
				t.Errorf("check: %s, warnings %q, want %q", r.Status, r.Warnings, want)
			}
			if r, _ := m.Last("mini"); r.Status != workers.Ready || !slices.Equal(r.Warnings, want) {
				t.Errorf("last: %s, warnings %q, want %q", r.Status, r.Warnings, want)
			}
		})
	}
}

// reads are the connections of its own ssh -v made to a worker to read its algorithms.
func (f *fakeSSH) reads() []string {
	var out []string
	for _, c := range f.calls() {
		if strings.HasPrefix(c, "-v ") {
			out = append(out, c)
		}
	}
	return out
}

// clock is a Monitor's Now that the test moves on.
type clock struct{ at time.Time }

func (c *clock) now() time.Time { return c.at }

// watched is a worker mini whose connection prints out, and its monitor with a clock.
func watched(t *testing.T, out string) (*fakeSSH, *workers.Monitor, *clock) {
	t.Helper()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	f.file("mini", "kex", out)
	c := &clock{at: time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)}
	return f, &workers.Monitor{SSH: f.ssh(), Reach: &workers.Reach{}, Now: c.now}, c
}

func wantWarnings(t *testing.T, when string, r workers.Readiness, want ...string) {
	t.Helper()
	if r.Status != workers.Ready || !slices.Equal(r.Warnings, want) {
		t.Errorf("%s: %s, warnings %q, want ready, %q", when, r.Status, r.Warnings, want)
	}
}

// The algorithms are read on a connection of its own, never the shared one, with every other command's safety options.
func TestTheAlgorithmsAreReadOnAConnectionOfItsOwn(t *testing.T) {
	t.Parallel()
	f, m, _ := watched(t, current)
	m.SSH.Config = "/dev/null"
	m.Check(context.Background(), "mini")
	reads := f.reads()
	if len(reads) != 1 {
		t.Fatalf("reads %q, want one", reads)
	}
	for _, want := range []string{"-F /dev/null", "ControlMaster=no", "ControlPath=none", "BatchMode=yes", "ConnectTimeout=",
		"ForwardAgent=no", "ForwardX11=no", "ClearAllForwardings=yes", "-- mini "} {
		if !strings.Contains(reads[0], want) {
			t.Errorf("read %q lacks %s", reads[0], want)
		}
	}
}

// A periodic check reads them about once a day, and shows the last read's warning in between; Test reads them however
// recent that is, so a fixed worker loses its warning at once.
func TestTheAlgorithmsAreReadOnceADayAndOnTest(t *testing.T) {
	t.Parallel()
	f, m, c := watched(t, outdated)
	ctx := context.Background()
	wantWarnings(t, "first check", m.Check(ctx, "mini"), outdatedWarning)
	f.file("mini", "kex", current) // the server is fixed
	c.at = c.at.Add(23 * time.Hour)
	wantWarnings(t, "a check that doesn't read them", m.Check(ctx, "mini"), outdatedWarning)
	if n := len(f.reads()); n != 1 {
		t.Fatalf("%d reads within a day, want 1", n)
	}
	c.at = c.at.Add(time.Hour)
	wantWarnings(t, "a day on", m.Check(ctx, "mini"))
	if n := len(f.reads()); n != 2 {
		t.Fatalf("%d reads a day on, want 2", n)
	}
	f.file("mini", "kex", outdated)
	wantWarnings(t, "Test", m.Test(ctx, "mini"), outdatedWarning)
	f.file("mini", "kex", current)
	wantWarnings(t, "Test once fixed", m.Test(ctx, "mini"))
	r, _ := m.Last("mini")
	wantWarnings(t, "after Test", r)
	if n := len(f.reads()); n != 4 {
		t.Errorf("%d reads after two Tests, want 4", n)
	}
	m.Check(ctx, "mini")
	if n := len(f.reads()); n != 4 {
		t.Errorf("a check just after Test read them again")
	}
}

// A clock set back since the last read keeps neither Test's result out nor a check from reading them again.
func TestAClockSetBackStopsNoReads(t *testing.T) {
	t.Parallel()
	f, m, c := watched(t, outdated)
	ctx := context.Background()
	wantWarnings(t, "first check", m.Check(ctx, "mini"), outdatedWarning)
	f.file("mini", "kex", current) // the server is fixed
	c.at = c.at.Add(-72 * time.Hour)
	wantWarnings(t, "Test", m.Test(ctx, "mini"))
	f.file("mini", "kex", outdated)
	c.at = c.at.Add(-72 * time.Hour)
	wantWarnings(t, "a check", m.Check(ctx, "mini"), outdatedWarning)
}

// A read that fails, or prints no algorithms, leaves the check's result as it was, and isn't tried again on every check.
func TestAlgorithmsThatCantBeReadChangeNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct{ out, exit string }{
		"no kex lines": {"debug1: mux_client_request_session: master session id: 2\r\n", ""},
		// Only the jump host answered: its algorithms aren't the worker's.
		"the connection fails": {outdated, "255"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, m, _ := watched(t, c.out)
			if c.exit != "" {
				f.file("mini", "kex-exit", c.exit)
			}
			r := m.Check(ctx, "mini")
			wantWarnings(t, "check", r)
			if r.Error != "" || len(r.Problems) != 0 {
				t.Errorf("check %+v", r)
			}
			m.Check(ctx, "mini")
			if n := len(f.reads()); n != 1 {
				t.Errorf("%d reads, want 1", n)
			}
		})
	}
	t.Run("after one that could", func(t *testing.T) {
		t.Parallel()
		f, m, _ := watched(t, outdated)
		m.Check(ctx, "mini")
		f.file("mini", "kex-exit", "255")
		wantWarnings(t, "Test", m.Test(ctx, "mini"), outdatedWarning)
	})
}

// A read given up because the caller went away is no failed read: the next check reads them.
func TestAReadGivenUpIsTriedAgain(t *testing.T) {
	t.Parallel()
	f, m, _ := watched(t, outdated)
	f.file("mini", "kex-wait", "")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for len(f.reads()) == 0 && ctx.Err() == nil {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	wantWarnings(t, "given up", m.Check(ctx, "mini"))
	if err := os.Remove(filepath.Join(f.dir, "mini", "kex-wait")); err != nil {
		t.Fatal(err)
	}
	wantWarnings(t, "the next check", m.Check(context.Background(), "mini"), outdatedWarning)
}

// A worker that can't be reached gets no second connection, and shows no warning; once it is back, it is read.
func TestAnUnreachableWorkersAlgorithmsArentRead(t *testing.T) {
	t.Parallel()
	f, m, _ := watched(t, outdated)
	f.file("mini", "unreachable", "")
	if r := m.Test(context.Background(), "mini"); r.Status != workers.Unreachable || len(r.Warnings) != 0 {
		t.Errorf("down: %+v", r)
	}
	if got := f.reads(); len(got) != 0 {
		t.Errorf("reads of a worker that is down: %q", got)
	}
	if err := os.Remove(filepath.Join(f.dir, "mini", "unreachable")); err != nil {
		t.Fatal(err)
	}
	wantWarnings(t, "back", m.Check(context.Background(), "mini"), outdatedWarning)
}

// Forget drops them: a worker added again under the alias starts with none.
func TestForgetDropsTheAlgorithms(t *testing.T) {
	t.Parallel()
	f, m, _ := watched(t, outdated)
	m.Check(context.Background(), "mini")
	m.Forget("mini")
	f.file("mini", "kex", current)
	wantWarnings(t, "after Forget", m.Check(context.Background(), "mini"))
}

// holdFirst has m's first ssh of a kind ("" one that runs on the worker, "-v" a read of the algorithms) run, then wait
// before it ends. held returns once it has run, and release lets it end. Those after it aren't held.
func (f *fakeSSH) holdFirst(m *workers.Monitor, kind string) (held, release func()) {
	f.t.Helper()
	dir := f.t.TempDir()
	first, ran, end := filepath.Join(dir, "first"), filepath.Join(dir, "ran"), filepath.Join(dir, "end")
	bin := filepath.Join(dir, "ssh")
	script := fmt.Sprintf(`#!/bin/sh
v=""; [ "$1" = -v ] && v=-v
for a in "$@"; do [ "$a" = -G ] && v=G; done
if [ "$v" != "%s" ] || ! mkdir "%s" 2>/dev/null; then exec "%s" "$@"; fi
"%s" "$@"; rc=$?
: >"%s"
while [ ! -e "%s" ] && [ -d "%s" ]; do sleep 0.02; done
exit $rc
`, kind, first, f.bin, f.bin, ran, end, dir)
	if err := writeScript(bin, []byte(script), 0o755); err != nil {
		f.t.Fatal(err)
	}
	m.SSH.Bin = bin
	held = func() {
		f.t.Helper()
		for stop := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(ran); err == nil {
				return
			}
			if time.Now().After(stop) {
				f.t.Fatal("the check never got there")
			}
		}
	}
	release = func() {
		f.t.Helper()
		if err := os.WriteFile(end, nil, 0o600); err != nil {
			f.t.Fatal(err)
		}
	}
	return held, release
}

// A check still running when its worker is forgotten keeps nothing, whether it was checking or reading the algorithms,
// and whether or not a worker was added again under the alias, and checked, meanwhile.
func TestACheckRunningAtForgetKeepsNothing(t *testing.T) {
	t.Parallel()
	for name, during := range map[string]string{"the check": "", "the read": "-v"} {
		for _, again := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, added again %v", name, again), func(t *testing.T) {
				t.Parallel()
				f, m, _ := watched(t, outdated)
				ctx := context.Background()
				held, release := f.holdFirst(m, during)
				done := make(chan struct{})
				go func() { defer close(done); m.Check(ctx, "mini") }()
				held()
				m.Forget("mini")
				if again {
					f.file("mini", "kex", current)
					wantWarnings(t, "added again", m.Check(ctx, "mini"))
				}
				release()
				<-done
				r, ok := m.Last("mini")
				if ok != again || len(r.Warnings) != 0 {
					t.Errorf("last %+v %v, want one only once added again, with no warnings", r, ok)
				}
				if !again {
					f.file("mini", "kex", current)
					wantWarnings(t, "added again later", m.Check(ctx, "mini"))
				}
			})
		}
	}
}

// The check a job's start runs (SSH.Check) opens no connection but the shared one.
func TestAJobsStartReadsNoAlgorithms(t *testing.T) {
	t.Parallel()
	f, m, _ := watched(t, outdated)
	m.SSH.Check(context.Background(), "mini", accounts)
	if got := f.reads(); len(got) != 0 {
		t.Errorf("reads %q", got)
	}
}

// An asleep Sprite's algorithms aren't read, a day on included, even by a check that ran as its last job ended; Test
// reads them, as it checks the Sprite, and the warning shows while it sleeps.
func TestAnAsleepSpritesAlgorithmsAreReadOnlyOnTest(t *testing.T) {
	t.Parallel()
	busy := false
	f, m := sprite(t, &busy)
	f.file("sprite", "kex", outdated)
	c := &clock{at: time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)}
	m.Now = c.now
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		m.Watch(ctx, func() []string { return []string{"sprite"} }, time.Millisecond)
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	<-done
	if got := f.connections(); len(got) != 0 {
		t.Fatalf("connections to an asleep Sprite: %q", got)
	}
	m.Check(context.Background(), "sprite")
	if got := f.reads(); len(got) != 0 {
		t.Errorf("a check of an asleep Sprite read them: %q", got)
	}
	m.Test(context.Background(), "sprite")
	if r, _ := m.Last("sprite"); r.Status != workers.Asleep || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], oldKex) {
		t.Errorf("after Test: %+v", r)
	}
	c.at = c.at.Add(48 * time.Hour)
	busy = true
	m.Check(context.Background(), "sprite")
	if n := len(f.reads()); n != 2 {
		t.Errorf("%d reads once it has a job, want 2", n)
	}
}

// ForgetIf leaves what was learned after another Forget alone.
func TestForgetIfKeepsWhatIsNewerThanAForget(t *testing.T) {
	t.Parallel()
	_, m, _ := watched(t, outdated)
	ctx := context.Background()
	m.Check(ctx, "mini")
	forgets := m.Forgets("mini")
	m.Forget("mini") // removed in the console
	m.Test(ctx, "mini")
	m.ForgetIf("mini", forgets) // the watcher sees the removal
	r, _ := m.Last("mini")
	wantWarnings(t, "after a late ForgetIf", r, outdatedWarning)
	m.ForgetIf("mini", m.Forgets("mini"))
	if r, ok := m.Last("mini"); ok {
		t.Errorf("still known: %+v", r)
	}
}
