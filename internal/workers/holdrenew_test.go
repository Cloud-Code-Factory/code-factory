package workers_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// renewals is a HoldRenewals on a clock the test moves.
func renewals() (h *workers.HoldRenewals, pass func(time.Duration)) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	return &workers.HoldRenewals{Now: func() time.Time { return now }}, func(d time.Duration) { now = now.Add(d) }
}

// tries reads a refused mark every minute for d, answering each try with err, and returns the minutes they came at.
func tries(h *workers.HoldRenewals, pass func(time.Duration), d time.Duration, err error) []int {
	var out []int
	for m := range int(d / time.Minute) {
		if tried := h.Read("sprite", true); tried != nil {
			out = append(out, m)
			tried(err)
		}
		pass(time.Minute)
	}
	return out
}

// A token source that keeps failing, and one whose tokens are refused too, are asked again after a wait that doubles from
// two minutes to an hour.
func TestARefusedTokenIsRenewedWithAGrowingWait(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{"none given": errors.New("no token"), "each refused": nil} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, pass := renewals()
			want := []int{0, 2, 6, 14, 30, 62, 122, 182}
			if got := tries(h, pass, 200*time.Minute, err); !slices.Equal(got, want) {
				t.Errorf("tries at minutes %v, want %v", got, want)
			}
			if !h.Failing("sprite") {
				t.Error("not failing")
			}
		})
	}
}

// One renewal is under way at a time, and a token not refused starts none.
func TestOneRenewalAtATime(t *testing.T) {
	t.Parallel()
	h, pass := renewals()
	if h.Read("sprite", false) != nil {
		t.Error("a renewal of a token not refused")
	}
	tried := h.Read("sprite", true)
	if tried == nil {
		t.Fatal("no renewal of a refused token")
	}
	pass(time.Hour)
	if h.Read("sprite", true) != nil {
		t.Error("a second renewal beside the first")
	}
	tried(nil)
	if h.Failing("sprite") {
		t.Error("failing, with a token just given")
	}
}

// Once a new token has worked for a while the wait starts over; a mark that comes back sooner carries it on.
func TestATokenThatWorksEndsTheWait(t *testing.T) {
	t.Parallel()
	h, pass := renewals()
	h.Read("sprite", true)(errors.New("no token"))
	pass(2 * time.Minute)
	h.Read("sprite", true)(nil)
	if h.Read("sprite", false); !h.Failing("sprite") {
		t.Error("the new token counts as good before any hold with it")
	}
	pass(5 * time.Minute)
	if h.Read("sprite", false); h.Failing("sprite") {
		t.Error("still failing with a token that works")
	}
	if h.Read("sprite", true) == nil {
		t.Error("a token refused later waits as if the first trouble went on")
	}
}

// The mark a hold with the old token leaves just after the new one came isn't the new one's.
func TestALateMarkIsntTheNewTokens(t *testing.T) {
	t.Parallel()
	h, pass := renewals()
	h.Read("sprite", true)(nil)
	pass(5 * time.Second)
	if h.Read("sprite", true) != nil || h.Failing("sprite") {
		t.Error("the new token taken as refused at once")
	}
}

// A worker removed is forgotten, and what a renewal still under way then finds says nothing of one added again.
func TestARemovedWorkersRenewalsAreForgotten(t *testing.T) {
	t.Parallel()
	h, _ := renewals()
	tried := h.Read("sprite", true)
	(&workers.Monitor{Holds: h}).Forget("sprite")
	tried(errors.New("no token"))
	if h.Failing("sprite") {
		t.Error("still failing once removed")
	}
	var none *workers.HoldRenewals
	if none.Forget("sprite"); none.Read("sprite", true) != nil || none.Failing("sprite") {
		t.Error("a nil one renews")
	}
}

// While a refused token can't be replaced, the worker has the note that it can't hold itself awake, though its token
// source seems able to give one; once a new one works, it goes.
func TestTheNoteShowsWhileNoNewTokenWorks(t *testing.T) {
	t.Parallel()
	f := spriteWorker(t, true, true)
	h, pass := renewals()
	ssh := f.ssh()
	ssh.Tokens = tokensFrom{tok: "cp_token", given: new([]workers.Sprite)}
	m := &workers.Monitor{SSH: ssh, Accounts: func() []workers.Account { return accounts }, Holds: h}
	noted := func() int {
		r, _ := m.Last("sprite")
		return len(slices.DeleteFunc(slices.Clone(r.Notes), func(n string) bool { return n != workers.SpriteNote }))
	}
	if r := m.Check(context.Background(), "sprite"); r.Status != workers.Ready || noted() != 0 {
		t.Fatalf("readiness %+v", r)
	}
	h.Read("sprite", true)(nil)
	if noted() != 0 {
		t.Error("the note as a new token was given")
	}
	pass(100 * time.Second)
	h.Read("sprite", true) // the new one was refused too
	if noted() != 1 {
		t.Error("no note with the new token refused")
	}
	if r := m.Check(context.Background(), "sprite"); !slices.Contains(r.Notes, workers.SpriteNote) || noted() != 1 {
		t.Errorf("a check's notes %q", r.Notes)
	}
	pass(3 * time.Minute)
	h.Read("sprite", true)(nil)
	pass(5 * time.Minute) // with no read since: its jobs ended
	if noted() != 0 {
		t.Error("the note with a token that works")
	}
}

// Check again, once the token source seems able to give a token, has the next read of the Sprite's jobs try at once. The note
// stays until a token works, and the wait goes on growing; while the source can't give one, it waits as before.
func TestCheckAgainEndsTheWaitForAToken(t *testing.T) {
	t.Parallel()
	f := spriteWorker(t, true, false)
	f.file("sprite", "home/"+workers.HoldRefusedFile, "")
	h, pass := renewals()
	m := &workers.Monitor{SSH: f.ssh(), Accounts: func() []workers.Account { return accounts }, Holds: h}
	h.Read("sprite", true)(errors.New("no token"))
	f.flyHere(false)
	if r := m.Test(context.Background(), "sprite"); !slices.Contains(r.Notes, workers.SpriteNote) || !h.Failing("sprite") {
		t.Errorf("not signed in to fly: notes %q", r.Notes)
	}
	if h.Read("sprite", true) != nil {
		t.Error("tried again at once with no token to give")
	}
	f.flyHere(true)
	if r := m.Test(context.Background(), "sprite"); !slices.Contains(r.Notes, workers.SpriteNote) {
		t.Errorf("signed in to fly, the token still refused: notes %q", r.Notes)
	}
	tried := h.Read("sprite", true)
	if tried == nil {
		t.Fatal("the refused token still waits")
	}
	tried(errors.New("no token"))
	pass(3 * time.Minute)
	if h.Read("sprite", true) != nil {
		t.Error("the wait started over")
	}
}

// A check that fails on the worker says nothing of its token: the note and the wait stay.
func TestAFailedCheckAgainKeepsTheWaitForAToken(t *testing.T) {
	t.Parallel()
	f := spriteWorker(t, true, false)
	f.flyHere(true)
	h, _ := renewals()
	h.Read("sprite", true)(errors.New("no token"))
	ssh := f.ssh()
	ssh.Path = `$(kill -9 $$)` // the check's script dies as it starts
	m := &workers.Monitor{SSH: ssh, Accounts: func() []workers.Account { return accounts }, Holds: h}
	r := m.Test(context.Background(), "sprite")
	if r.Status != workers.NotReady || !slices.ContainsFunc(r.Problems, func(p workers.Problem) bool { return p.Kind == workers.ProblemCheckFailed }) {
		t.Fatalf("the check didn't fail: %+v", r)
	}
	if !slices.Contains(r.Notes, workers.SpriteNote) || !h.Failing("sprite") {
		t.Errorf("notes %q, failing %v", r.Notes, h.Failing("sprite"))
	}
	if h.Read("sprite", true) != nil {
		t.Error("tried again at once")
	}
}

// ownSSH is ssh with a config of its own. HoldAwake takes turns on a Sprite by its config and alias, which the Sprites of
// tests running in parallel would otherwise share.
func (f *fakeSSH) ownSSH() workers.SSH {
	s := f.ssh()
	s.Config = filepath.Join(f.dir, "ssh_config")
	return s
}

// slowTokens gives a token once let is closed, and says on asked each time it is asked for one.
type slowTokens struct{ asked, let chan struct{} }

func (s slowTokens) CanGive(context.Context, workers.Sprite, bool) bool { return true }

func (s slowTokens) Token(context.Context, workers.Sprite, bool) (string, error) {
	s.asked <- struct{}{}
	<-s.let
	return "fm2_new", nil
}

// A job's start beside a renewal takes the token the renewal gives: one is minted, not two.
func TestAStartBesideARenewalMintsOneToken(t *testing.T) {
	t.Parallel()
	f := spriteWorker(t, true, true)
	f.tool("sprite", "tmux", "exit 0")
	f.file("sprite", "home/"+workers.HoldRefusedFile, "")
	ssh := f.ownSSH()
	toks := slowTokens{asked: make(chan struct{}, 2), let: make(chan struct{})}
	ssh.Tokens = toks
	errs := make(chan error, 2)
	hold := func() { errs <- ssh.HoldAwake(context.Background(), "sprite", "") }
	go hold()
	<-toks.asked
	go hold()
	select {
	case <-toks.asked:
		t.Error("a second token asked for beside the first")
	case <-time.After(500 * time.Millisecond):
	}
	close(toks.let)
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if len(toks.asked) != 0 {
		t.Error("a second token asked for after the first")
	}
}

// A job's hold loop runs with a token revoked before it started: it marks the token refused, the Sprite is given a new one
// while the job runs, and the same loop holds the Sprite awake with it. The token is in no log and on no command line.
func TestARunningLoopTakesTheNewToken(t *testing.T) {
	t.Parallel()
	f := spriteWorker(t, true, false)
	f.tool("sprite", "tmux", "exit 0") // the loop's session is there
	home := filepath.Join(f.dir, "sprite", "home")
	if err := os.WriteFile(filepath.Join(home, "windows"), []byte("0::home\n0::widgets-3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "fly-fails"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	holdLoop(t, home)
	mark := filepath.Join(home, workers.HoldRefusedFile)
	waitFor(t, "the refused mark", func() bool { _, err := os.Stat(mark); return err == nil })

	if err := os.Remove(filepath.Join(home, "fly-fails")); err != nil { // the new token is good
		t.Fatal(err)
	}
	ssh := f.ownSSH()
	ssh.Tokens = tokensFrom{tok: "fm2_new", given: new([]workers.Sprite)}
	if err := ssh.HoldAwake(context.Background(), "sprite", "cf-sock"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a hold with the new token", func() bool {
		return slices.Contains(flyCalls(home), "fm2_new sprites keep-awake --for 1h my-box")
	})
	log, _ := os.ReadFile(filepath.Join(home, ".code-factory", "keep-awake.log"))
	if strings.Contains(string(log)+strings.Join(f.calls(), "\n"), "fm2_new") {
		t.Error("the token in a log or on a command line")
	}
}

// A new token gets failures of its own before it is marked refused: the old one's aren't counted.
func TestANewTokensFirstFailureDoesntMarkIt(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	for name, body := range map[string]string{"windows": "0::home\n0::widgets-3\n", "fly-fails": ""} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	holdLoop(t, home)
	mark := filepath.Join(home, workers.HoldRefusedFile)
	marked := func() bool { _, err := os.Stat(mark); return err == nil }
	waitFor(t, "the old token's mark", marked)
	if err := os.WriteFile(filepath.Join(home, workers.HoldTokenFile), []byte("fm2_new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the new token's mark", marked)
	n := 0
	for _, c := range flyCalls(home) {
		if strings.HasPrefix(c, "fm2_new ") {
			n++
		}
	}
	if n < 3 {
		t.Errorf("marked refused after %d failed holds with the new token", n)
	}
}

// A new token put there with no loop started to use it leaves the refused mark, so the Sprite is tried again.
func TestTheMarkStaysUntilALoopRuns(t *testing.T) {
	t.Parallel()
	f := spriteWorker(t, true, true)
	f.file("sprite", "home/"+workers.HoldRefusedFile, "")
	mark := filepath.Join(f.dir, "sprite", "home", workers.HoldRefusedFile)
	ssh := f.ownSSH()
	ssh.Tokens = tokensFrom{tok: "fm2_new", given: new([]workers.Sprite)}
	f.tool("sprite", "tmux", "exit 1")
	if err := ssh.HoldAwake(context.Background(), "sprite", ""); err == nil {
		t.Error("no error with no loop started")
	}
	if _, err := os.Stat(mark); err != nil {
		t.Errorf("the mark is gone with no loop: %v", err)
	}
	f.tool("sprite", "tmux", "exit 0")
	if err := ssh.HoldAwake(context.Background(), "sprite", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the mark is still there with a loop running")
	}
}

// With no fly on the Sprite every hold fails, whatever the token: none is minted to replace it.
func TestNoTokenIsMintedForASpriteWithoutFly(t *testing.T) {
	t.Parallel()
	f := spriteWorker(t, false, true)
	f.file("sprite", "home/"+workers.HoldRefusedFile, "")
	f.flyHere(true)
	if err := f.ownSSH().HoldAwake(context.Background(), "sprite", ""); err == nil || !strings.Contains(err.Error(), "fly isn't on sprite") {
		t.Errorf("error %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "fly.log")); err == nil {
		t.Errorf("fly here was called: %q", f.flyLog())
	}
}
