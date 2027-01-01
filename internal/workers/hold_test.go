package workers_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// spriteWorker is a ready worker whose SSH host is the Fly Sprite my-box in myorg, with fly on it when withFly, and
// its token when withToken.
func spriteWorker(t *testing.T, withFly, withToken bool) *fakeSSH {
	t.Helper()
	f := newFakeSSH(t)
	f.worker("sprite", "Linux", "x86_64", 8)
	f.file("sprite", "hostname", "my-box.sprites.dev")
	f.file("sprite", "user", "my-box--default--myorg")
	if withFly {
		f.tool("sprite", "fly", "exit 0")
	}
	for _, c := range []string{"mkdir", "cat", "chmod", "mv", "rm", "date"} {
		f.tool("sprite", c, `exec /bin/`+c+` "$@"`)
	}
	if withToken {
		f.file("sprite", "home/"+workers.HoldTokenFile, "fm2_there\n")
	}
	return f
}

// flyHere writes the fly on this machine the SSH uses: signed in when signedIn, then minting fm2_minted, logging its
// arguments to <dir>/fly.log.
func (f *fakeSSH) flyHere(signedIn bool) {
	f.t.Helper()
	auth := "exit 1"
	if signedIn {
		auth = "exit 0"
	}
	script := `#!/bin/sh
echo "$*" >> "$(dirname "$0")/fly.log"
case "$1" in
  auth) ` + auth + ` ;;
  tokens) [ "` + auth + `" = "exit 0" ] && echo fm2_minted || exit 1 ;;
esac
`
	if err := writeScript(filepath.Join(f.dir, "fly"), []byte(script), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSSH) flyLog() []string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "fly.log"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// A Fly Sprite's row gets a note only when it can't hold itself awake while it has jobs: fly isn't on it, its
// SSH user doesn't name it, or it has no token and this machine can't give it one (fly not signed in here, no
// SPRITE_TOKEN). It stays ready either way. Not in parallel, as the others here that set SPRITE_TOKEN.
func TestSpriteNoteOnlyWhenItCantHoldItselfAwake(t *testing.T) {
	for _, c := range []struct {
		name                 string
		flyThere, tokenThere bool
		signedInHere         bool
		envToken             string
		user                 string
		note                 bool
	}{
		{name: "fly and its token there", flyThere: true, tokenThere: true},
		{name: "no token, fly signed in here", flyThere: true, signedInHere: true},
		{name: "no token, SPRITE_TOKEN here", flyThere: true, envToken: "fm2_env"},
		{name: "no token, nothing here to give it one", flyThere: true, note: true},
		{name: "no fly there", tokenThere: true, signedInHere: true, note: true},
		{name: "a user that doesn't name it", flyThere: true, tokenThere: true, user: "root", note: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("SPRITE_TOKEN", c.envToken)
			f := spriteWorker(t, c.flyThere, c.tokenThere)
			f.flyHere(c.signedInHere)
			if c.user != "" {
				f.file("sprite", "user", c.user)
			}
			r := f.ssh().Check(context.Background(), "sprite", accounts)
			if r.Status != workers.Ready || !r.Sprite {
				t.Fatalf("readiness %+v", r)
			}
			if got := slices.Contains(r.Notes, workers.SpriteNote); got != c.note {
				t.Errorf("note %v, want %v: %q", got, c.note, r.Notes)
			}
		})
	}
	n := workers.SpriteNote
	if !strings.Contains(n, "pauses") || !strings.Contains(n, "fly auth login") || !strings.Contains(n, "SPRITE_TOKEN") ||
		strings.Contains(n, "turn off") {
		t.Errorf("note %q", n)
	}
}

// A worker that isn't a Sprite has no Sprite note and isn't marked one.
func TestNoSpriteNoteOffSprites(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	r := f.ssh().Check(context.Background(), "mini", accounts)
	if r.Sprite || len(r.Notes) != 0 {
		t.Errorf("readiness %+v", r)
	}
}

func TestSpriteOf(t *testing.T) {
	t.Parallel()
	if n, o, ok := workers.SpriteOf("cf-worker--default--chanan"); !ok || n != "cf-worker" || o != "chanan" {
		t.Errorf("got %q %q %v", n, o, ok)
	}
	if n, o, ok := workers.SpriteOf("my--box--default--myorg"); !ok || n != "my--box" || o != "myorg" {
		t.Errorf("a name with -- in it: %q %q %v", n, o, ok)
	}
	for _, u := range []string{"", "me", "a--b", "--default--org", "name--default--"} {
		if _, _, ok := workers.SpriteOf(u); ok {
			t.Errorf("%q named a Sprite", u)
		}
	}
}

// HoldAwake gives a Sprite with no token one minted from fly here, narrowed to that Sprite, over stdin into a file only
// its user can read, then (re)starts the hold loop in its own tmux session on the jobs' server. A Sprite with its token
// gets no new one. Not in parallel: it sets SPRITE_TOKEN.
func TestHoldAwakeMintsATokenAndStartsTheLoop(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "")
	f := spriteWorker(t, true, false)
	f.flyHere(true)
	f.tool("sprite", "tmux", `echo "$*" >> "$HOME/tmux.log"; case "$*" in *has-session*) exit 1 ;; esac`)
	if err := f.ssh().HoldAwake(context.Background(), "sprite", "cf-sock"); err != nil {
		t.Fatal(err)
	}
	if got := f.flyLog(); !slices.Contains(got, "tokens create sprites --org myorg --sprite my-box --name code-factory-my-box") {
		t.Errorf("fly here: %q", got)
	}
	tokFile := filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)
	b, err := os.ReadFile(tokFile)
	if err != nil || string(b) != "fm2_minted\n" {
		t.Fatalf("token %q %v", b, err)
	}
	if fi, _ := os.Stat(tokFile); fi.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v", fi.Mode().Perm())
	}
	for _, c := range f.calls() {
		if strings.Contains(c, "fm2_minted") {
			t.Errorf("the token on a command line: %q", c)
		}
	}
	tl, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", "tmux.log"))
	if !strings.Contains(string(tl), "-L cf-sock has-session -t ="+workers.HoldSession+"\n") ||
		!strings.Contains(string(tl), "-L cf-sock new-session -d -s "+workers.HoldSession+" -n hold /bin/sh -c ") ||
		!strings.Contains(string(tl), "keep-awake") {
		t.Errorf("tmux on the Sprite: %s", tl)
	}

	gen := filepath.Join(f.dir, "sprite", "home", ".code-factory", "keep-awake.gen")
	g1, _ := os.ReadFile(gen)
	if len(g1) == 0 {
		t.Error("no generation written")
	}
	time.Sleep(1100 * time.Millisecond)
	if err := f.ssh().HoldAwake(context.Background(), "sprite", "cf-sock"); err != nil {
		t.Fatal(err)
	}
	if g2, _ := os.ReadFile(gen); string(g2) == string(g1) {
		t.Errorf("the generation wasn't bumped: %q", g2)
	}
	if got := f.flyLog(); len(got) != 1 {
		t.Errorf("a second token minted: %q", got)
	}
}

// With SPRITE_TOKEN set here and fly here unable to mint (not there), SPRITE_TOKEN is the token the Sprite gets.
func TestHoldAwakeTakesSpriteTokenFromHere(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "fm2_env")
	f := spriteWorker(t, true, false)
	f.tool("sprite", "tmux", "exit 0")
	if err := f.ssh().HoldAwake(context.Background(), "sprite", ""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile))
	if string(b) != "fm2_env\n" {
		t.Errorf("token %q", b)
	}
}

// Even with SPRITE_TOKEN set here, a Sprite gets a token narrowed to it when fly here can mint one: its jobs can read
// the token there, and SPRITE_TOKEN may reach the whole organization.
func TestHoldAwakePrefersANarrowedToken(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "fm2_org_wide")
	f := spriteWorker(t, true, false)
	f.flyHere(true)
	f.tool("sprite", "tmux", "exit 0")
	if err := f.ssh().HoldAwake(context.Background(), "sprite", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)); string(b) != "fm2_minted\n" {
		t.Errorf("token %q", b)
	}
}

// A refused token with only SPRITE_TOKEN here to replace it isn't rewritten with it (it may be the very token
// refused): the row has the note, and the next start fails rather than clear the mark.
func TestARefusedTokenIsntReplacedWithSpriteToken(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "fm2_env")
	f := spriteWorker(t, true, true)
	f.file("sprite", "home/.code-factory/keep-awake.refused", "")
	f.flyHere(false)
	if r := f.ssh().Check(context.Background(), "sprite", accounts); !slices.Contains(r.Notes, workers.SpriteNote) {
		t.Errorf("no note: %q", r.Notes)
	}
	f.tool("sprite", "tmux", "exit 0")
	if err := f.ssh().HoldAwake(context.Background(), "sprite", ""); err == nil {
		t.Error("HoldAwake rewrote a refused token with SPRITE_TOKEN")
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)); string(b) != "fm2_there\n" {
		t.Errorf("token %q", b)
	}
}

// A token whose last hold was refused (revoked or expired since) doesn't count: the row has the note when nothing
// here can give the Sprite a new one, and the next job's start gives it one, clearing the mark.
func TestARefusedTokenIsReplaced(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "")
	f := spriteWorker(t, true, true)
	f.file("sprite", "home/.code-factory/keep-awake.refused", "")
	f.flyHere(false)
	if r := f.ssh().Check(context.Background(), "sprite", accounts); !slices.Contains(r.Notes, workers.SpriteNote) {
		t.Errorf("no note with a refused token and no fly login here: %q", r.Notes)
	}
	f.flyHere(true)
	f.tool("sprite", "tmux", "exit 0")
	if err := f.ssh().HoldAwake(context.Background(), "sprite", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)); string(b) != "fm2_minted\n" {
		t.Errorf("token %q", b)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "sprite", "home", ".code-factory", "keep-awake.refused")); err == nil {
		t.Error("the refused mark is still there")
	}
}

// A worker that isn't a Sprite gets no hold: nothing reaches it.
func TestHoldAwakeLeavesOtherWorkersAlone(t *testing.T) {
	t.Parallel()
	f := newFakeSSH(t)
	f.worker("mini", "Linux", "x86_64", 4)
	if err := f.ssh().HoldAwake(context.Background(), "mini", ""); err != nil {
		t.Fatal(err)
	}
	if got := f.connections(); len(got) != 0 {
		t.Errorf("ssh to mini: %q", got)
	}
}

// holdLoop runs the hold loop here, as on a Sprite whose home is home, with a fake tmux that lists <home>/windows
// (failing when there is none) and a fake fly that logs its token and arguments to <home>/fly.log.
func holdLoop(t *testing.T, home string) *exec.Cmd {
	t.Helper()
	bin := filepath.Join(home, "bin")
	for name, body := range map[string]string{
		"tmux": `[ -f "$HOME/windows" ] || exit 1; cat "$HOME/windows"`,
		"fly": `echo "$SPRITE_TOKEN $*" >> "$HOME/fly.log"
case "$*" in *--release*) [ -e "$HOME/start-on-release" ] && { rm "$HOME/start-on-release"; echo next > "$HOME/.code-factory/keep-awake.gen"; printf '0::home\n0::widgets-4\n' > "$HOME/windows"; } ;; esac
[ ! -e "$HOME/fly-fails" ]`,
	} {
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := writeScript(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, ".code-factory"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, workers.HoldTokenFile), []byte("fm2_tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", workers.HoldScript("cf-sock", "my-box", 2*time.Second, time.Second))
	cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":/usr/bin:/bin"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd
}

func flyCalls(home string) []string {
	b, _ := os.ReadFile(filepath.Join(home, "fly.log"))
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The hold loop holds the Sprite awake at once while it has a job window, renews the hold once its renew time has
// passed, and once no job window is left (the home window, dead panes and blank terminals don't count) releases it
// and ends. fly gets the token from the environment. Not in parallel: it counts the holds in a time of its own, and a
// machine busy with other tests would let more go by.
func TestHoldLoopHoldsRenewsAndReleases(t *testing.T) {
	home := t.TempDir()
	windows := filepath.Join(home, "windows")
	if err := os.WriteFile(windows, []byte("0::home\n0::widgets-3\n1::old-job\n0:t1:shell\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := holdLoop(t, home)
	hold := "fm2_tok sprites keep-awake --for 1h my-box"
	waitFor(t, "the first hold", func() bool { return len(flyCalls(home)) >= 1 })
	if got := flyCalls(home); got[0] != hold {
		t.Fatalf("first call %q", got[0])
	}
	waitFor(t, "a renewal", func() bool { return len(flyCalls(home)) >= 2 })
	if got := flyCalls(home); got[1] != hold {
		t.Fatalf("renewal %q", got)
	}
	// Renewals come every renew (2s), not every check (1s).
	time.Sleep(1500 * time.Millisecond)
	if n := len(flyCalls(home)); n > 3 {
		t.Errorf("%d holds in about 3.5s: renewed on every check", n)
	}

	if err := os.WriteFile(windows, []byte("0::home\n1::widgets-3\n0:t1:shell\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the loop ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop didn't end with no jobs left")
	}
	got := flyCalls(home)
	if got[len(got)-1] != "fm2_tok sprites keep-awake --release my-box" {
		t.Errorf("last fly call %q", got)
	}
	if log, _ := os.ReadFile(filepath.Join(home, ".code-factory", "keep-awake.log")); strings.Contains(string(log), "fm2_tok") {
		t.Errorf("the token in the log: %s", log)
	}
}

// With the jobs' tmux server gone, the loop releases the hold and ends at once, holding nothing.
func TestHoldLoopEndsWithoutTmux(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cmd := holdLoop(t, home)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop didn't end")
	}
	if got := flyCalls(home); len(got) != 1 || got[0] != "fm2_tok sprites keep-awake --release my-box" {
		t.Errorf("fly calls %q", got)
	}
}

// Holds fly refuses three times in a row, each tried again on the next check, mark the token refused (one passing
// failure doesn't); the next hold that takes clears it.
func TestHoldLoopMarksARefusedHold(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "windows"), []byte("0::home\n0::widgets-3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "fly-fails"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	holdLoop(t, home)
	refused := filepath.Join(home, ".code-factory", "keep-awake.refused")
	waitFor(t, "the refused mark", func() bool { _, err := os.Stat(refused); return err == nil })
	if n := len(flyCalls(home)); n < 3 {
		t.Errorf("marked refused after %d failed holds", n)
	}
	if err := os.Remove(filepath.Join(home, "fly-fails")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the mark cleared", func() bool { _, err := os.Stat(refused); return os.IsNotExist(err) })
}

// A job that starts while the loop is releasing (it bumps the generation, HoldAwake) keeps the loop going: it holds
// the Sprite again at once rather than end, so the new job isn't left without a hold.
func TestHoldLoopHoldsAgainForAJobStartedWhileReleasing(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "windows"), []byte("0::home\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "start-on-release"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	holdLoop(t, home)
	hold := "fm2_tok sprites keep-awake --for 1h my-box"
	waitFor(t, "a hold after the release", func() bool { return slices.Contains(flyCalls(home), hold) })
	if got := flyCalls(home); got[0] != "fm2_tok sprites keep-awake --release my-box" {
		t.Errorf("fly calls %q", got)
	}
}

// tokensFrom is a keep-awake token source that gives every Sprite tok, logging the Sprites it gives one to.
type tokensFrom struct {
	tok   string
	given *[]workers.Sprite
}

func (s tokensFrom) CanGive(context.Context, workers.Sprite, bool) bool { return true }

func (s tokensFrom) Token(_ context.Context, sp workers.Sprite, _ bool) (string, error) {
	*s.given = append(*s.given, sp)
	return s.tok, nil
}

// Where a Sprite's keep-awake token comes from is replaceable: with a source of its own, and neither fly nor
// SPRITE_TOKEN here, HoldAwake places that source's token on the Sprite, over stdin, and starts the loop.
func TestHoldAwakeTakesItsTokenFromTheSourceGiven(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "")
	f := spriteWorker(t, true, false)
	f.tool("sprite", "tmux", `echo "$*" >> "$HOME/tmux.log"; case "$*" in *has-session*) exit 1 ;; esac`)
	var given []workers.Sprite
	s := f.ssh()
	s.Tokens = tokensFrom{tok: "cp_token", given: &given}
	if r := s.Check(context.Background(), "sprite", accounts); slices.Contains(r.Notes, workers.SpriteNote) {
		t.Errorf("the note with a source that can give a token: %q", r.Notes)
	}
	if err := s.HoldAwake(context.Background(), "sprite", "cf-sock"); err != nil {
		t.Fatal(err)
	}
	if want := []workers.Sprite{{Alias: "sprite", Name: "my-box", Org: "myorg"}}; !slices.Equal(given, want) {
		t.Errorf("tokens given to %+v, want %+v", given, want)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)); string(b) != "cp_token\n" {
		t.Errorf("token %q", b)
	}
	for _, c := range f.calls() {
		if strings.Contains(c, "cp_token") {
			t.Errorf("the token on a command line: %q", c)
		}
	}
	if tl, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", "tmux.log")); !strings.Contains(string(tl), "new-session -d -s "+workers.HoldSession) {
		t.Errorf("no loop started: %s", tl)
	}
}

// cloudSource is a cloud-worker token source for tests: the alias "sprite" is the cloud worker cw_1, signed in
// when signedIn; each token it mints is fm2_cloud_<n>, and mints counts them.
func cloudSource(f *fakeSSH, signedIn bool, mints *int) workers.CloudTokens {
	return workers.CloudTokens{
		Worker:   func(alias string) (string, bool) { return "cw_1", alias == "sprite" },
		SignedIn: func() bool { return signedIn },
		Mint: func(_ context.Context, id string) (string, error) {
			if id != "cw_1" {
				return "", errors.New("not that worker")
			}
			*mints++
			return fmt.Sprintf("fm2_cloud_%d", *mints), nil
		},
		Else: workers.FlyTokens{Fly: filepath.Join(f.dir, "fly")},
	}
}

// A cloud worker gets its keep-awake token from Code Factory Cloud, never from fly here: with no fly login
// here its row has no note, a job's start gives it a token minted by Code Factory Cloud, and after a refused hold the
// next start gets a new one from there.
func TestACloudWorkerGetsItsTokenFromCodeFactoryCloud(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "fm2_env")
	f := spriteWorker(t, true, false)
	f.flyHere(false)
	var mints int
	ssh := f.ssh()
	ssh.Tokens = cloudSource(f, true, &mints)
	if r := ssh.Check(context.Background(), "sprite", accounts); slices.Contains(r.Notes, workers.SpriteNote) {
		t.Errorf("a cloud worker has the note for want of a fly login here: %q", r.Notes)
	}
	f.tool("sprite", "tmux", "exit 0")
	if err := ssh.HoldAwake(context.Background(), "sprite", ""); err != nil {
		t.Fatal(err)
	}
	tok := filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)
	if b, _ := os.ReadFile(tok); string(b) != "fm2_cloud_1\n" {
		t.Errorf("token %q", b)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "fly.log")); err == nil {
		t.Errorf("fly here was called: %q", f.flyLog())
	}

	f.file("sprite", "home/.code-factory/keep-awake.refused", "")
	if err := ssh.HoldAwake(context.Background(), "sprite", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(tok); string(b) != "fm2_cloud_2\n" || mints != 2 {
		t.Errorf("after a refused hold: token %q, %d minted", b, mints)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "sprite", "home", ".code-factory", "keep-awake.refused")); err == nil {
		t.Error("the refused mark is still there")
	}
}

// Signed out of Code Factory Cloud, a cloud worker without a token can't be given one: its row has the note, and
// neither fly here nor SPRITE_TOKEN stands in.
func TestACloudWorkerSignedOutCantBeGivenAToken(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "fm2_env")
	f := spriteWorker(t, true, false)
	f.flyHere(true)
	var mints int
	ssh := f.ssh()
	ssh.Tokens = cloudSource(f, false, &mints)
	if r := ssh.Check(context.Background(), "sprite", accounts); !slices.Contains(r.Notes, workers.SpriteNote) {
		t.Errorf("no note: %q", r.Notes)
	}
	f.tool("sprite", "tmux", "exit 0")
	if err := ssh.HoldAwake(context.Background(), "sprite", ""); err == nil {
		t.Error("HoldAwake gave a signed-out cloud worker a token")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)); err == nil || mints != 0 {
		t.Errorf("a token was put there (%d minted)", mints)
	}
}

// A self-run Sprite beside cloud workers still gets its token from fly here, as before.
func TestASelfRunSpriteStillMintsWithFly(t *testing.T) {
	t.Setenv("SPRITE_TOKEN", "")
	f := spriteWorker(t, true, false)
	f.flyHere(true)
	var mints int
	ssh := f.ssh()
	src := cloudSource(f, true, &mints)
	src.Worker = func(string) (string, bool) { return "", false }
	ssh.Tokens = src
	f.tool("sprite", "tmux", "exit 0")
	if err := ssh.HoldAwake(context.Background(), "sprite", ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "sprite", "home", workers.HoldTokenFile)); string(b) != "fm2_minted\n" || mints != 0 {
		t.Errorf("token %q, %d minted at Code Factory Cloud", b, mints)
	}
}

// A worker is a Fly Sprite, and its keep-awake token sent there, only when its host is the Sprite domain or under it.
func TestOnlyAHostUnderTheSpriteDomainIsASprite(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]bool{"sprites.dev": true, "my-box.sprites.dev": true, "My-Box.Sprites.DEV": true,
		"notsprites.dev": false, "evil-sprites.dev": false, "sprites.dev.evil.example": false, "mini.local": false} {
		f := newFakeSSH(t)
		f.worker("box", "Linux", "x86_64", 4)
		f.file("box", "hostname", host)
		if r := (&workers.Monitor{SSH: f.ssh()}).Check(context.Background(), "box"); r.Status != workers.Ready || r.Sprite != want {
			t.Errorf("%s: %s, a Sprite %v, want %v", host, r.Status, r.Sprite, want)
		}
	}
}
