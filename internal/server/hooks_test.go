package server_test

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// needsYouState is the state as the page reads it, with the Needs you list.
type needsYouState struct {
	Jobs []struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Waiting string `json:"waiting"`
	} `json:"jobs"`
	NeedsYou []struct {
		Job  string `json:"job"`
		Name string `json:"name"`
		Repo string `json:"repo"`
		Why  string `json:"why"`
		Kind string `json:"waitKind"`
	} `json:"needsYou"`
}

func startedJob(t *testing.T) (*testharness.Server, job) {
	t.Helper()
	s, _ := widgets(t, testharness.Options{})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	return s, j
}

// startedJobOnAnAccount is startedJob on a named account, whose config folder is the test's: the fake session
// writes its transcript there, as Claude Code does once a turn has run, and the screen check ends a turn only for a
// session with a transcript.
func startedJobOnAnAccount(t *testing.T) (*testharness.Server, job) {
	t.Helper()
	s, _ := widgets(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	return s, j
}

func status(s *testharness.Server, id string) (string, needsYouState) {
	var st needsYouState
	s.GetJSON("/api/state", &st)
	for _, j := range st.Jobs {
		if j.ID == id {
			return j.Status, st
		}
	}
	return "", st
}

// A session's permission prompt (its Notification hook) puts the job in Needs you, with a macOS notification;
// answering it in the terminal takes it out again.
func TestNotificationHookPutsTheJobInNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	if got, st := status(s, j.ID); got != "working" || len(st.NeedsYou) != 0 {
		t.Fatalf("before: %q %+v", got, st.NeedsYou)
	}

	s.TypeInto(j.Name, "!ask")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	if p := s.HookPosts(); len(p) != 1 || p[0].Event != "Notification" || p[0].Status != http.StatusOK {
		t.Errorf("hook posts: %+v", p)
	}
	_, st := status(s, j.ID)
	if len(st.NeedsYou) != 1 || st.NeedsYou[0].Job != j.ID || st.NeedsYou[0].Name != j.Name || st.NeedsYou[0].Repo != "acme/widgets" ||
		!strings.Contains(st.NeedsYou[0].Why, "permission") {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	s.WaitFor("a notification", func() bool { return len(s.Notifications()) == 1 })
	if n := strings.Join(s.Notifications()[0], " "); !strings.Contains(n, j.Name) || !strings.Contains(n, "permission") {
		t.Errorf("notification: %q", n)
	}

	s.TypeInto(j.Name, "1")
	s.WaitFor("working again", func() bool { got, _ := status(s, j.ID); return got == "working" })
	if _, st := status(s, j.ID); len(st.NeedsYou) != 0 {
		t.Errorf("still in needs you: %+v", st.NeedsYou)
	}
	if n := s.Notifications(); len(n) != 1 {
		t.Errorf("notifications: %q", n)
	}
}

// The Stop hook marks the job's turn as ended; a Stop while the skill's background agents still run doesn't. The
// turn's end is seen by what follows it: with no pull request yet, the flow types /code-factory:pull-request at once
// and the job works on, so turn-ended itself lasts only a few milliseconds, too short to poll for.
func TestStopHookEndsTheTurn(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!stop-bg")
	s.WaitFor("the hook", func() bool { return len(s.HookPosts()) == 1 })
	if got, _ := status(s, j.ID); got != "working" {
		t.Errorf("with a background agent running: %q", got)
	}
	// Its screen reads idle, with "· 1 still running": the screen check doesn't end the turn either.
	time.Sleep(8 * testharness.ScreenCheck)
	if got, _ := status(s, j.ID); got != "working" {
		t.Errorf("with a background agent running, after the screen checks: %q", got)
	}

	s.TypeInto(j.Name, "!stop")
	s.WaitFor("turn ended", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	if tp := s.Typed(j.SessionID); slices.Index(tp, "/code-factory:pull-request") < slices.Index(tp, "!stop") {
		t.Errorf("the turn ended at the Stop with background agents running: typed %q", tp)
	}
	s.WaitFor("working on", func() bool { got, _ := status(s, j.ID); return got == "working" })
	if p := s.HookPosts(); len(p) != 2 || p[1].Event != "Stop" || p[1].Status != http.StatusOK {
		t.Errorf("hook posts: %+v", p)
	}
	if _, st := status(s, j.ID); len(st.NeedsYou) != 0 {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if n := s.Notifications(); len(n) != 0 {
		t.Errorf("notified of a turn's end: %q", n)
	}
}

// A Stop hook that says background agents still run holds the turn open even when the screen doesn't say so (its
// finished line in a form the screen check doesn't know): the screen check doesn't take the idle screen for a lost
// Stop, and the next Stop, once the agents are done, ends the turn.
func TestAStopWithBackgroundAgentsHoldsTheTurnOnAnIdleScreen(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!stop-bg-unseen")
	s.WaitFor("the hook", func() bool { return len(s.HookPosts()) == 1 })
	time.Sleep(10 * testharness.ScreenCheck)
	if got, _ := status(s, j.ID); got != "working" || typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Fatalf("its turn ended while its background agents ran: %q", got)
	}

	s.TypeInto(j.Name, "!stop")
	s.WaitFor("turn ended", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
}

// A Stop hook that never arrived (Claude Code posts it once: code-factory was restarting, or the post failed):
// once the job's screen has read idle for the grace period the screen check ends its turn, and the flow moves on
// as after a real Stop.
func TestScreenCheckEndsATurnWhoseStopWasLost(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJobOnAnAccount(t)
	s.TypeInto(j.Name, "!stop-lost")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.WaitFor("working on it", func() bool { got, _ := status(s, j.ID); return got == "working" })
	if p := s.HookPosts(); len(p) != 0 {
		t.Errorf("a hook arrived: %+v", p)
	}
}

// A session that reads idle but whose screen keeps changing (a long tool run printing with no working line) hasn't
// ended its turn: the screen check waits for a screen that stays the same for the grace period.
func TestScreenCheckWaitsForAQuietScreen(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJobOnAnAccount(t)
	s.TypeInto(j.Name, "!quiet-run")
	time.Sleep(10 * testharness.ScreenCheck)
	if got, _ := status(s, j.ID); got != "working" || typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Fatalf("its turn ended while its screen still changed: %q", got)
	}
	s.TypeInto(j.Name, "!stop-lost")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
}

// A session still starting (a cold machine, a changelog to show) reads idle, its screen still, before its first prompt
// is submitted: with no transcript yet it has had no turn to end, so however long that lasts the job stays working
// and the flow types nothing into it. Once its turn has run, a lost Stop ends it as before.
func TestAStillStartupScreenWithNoTranscriptIsntAnEndedTurn(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJobOnAnAccount(t)
	s.TypeInto(j.Name, "!starting")
	time.Sleep(15 * testharness.ScreenCheck)
	if got, _ := status(s, j.ID); got != "working" || typed(s, j.SessionID, "/code-factory:pull-request") {
		t.Fatalf("a session that hadn't started its first turn was taken for an ended one: %q", got)
	}
	s.TypeInto(j.Name, "!stop-lost")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
}

// A session that has fired a hook has started, so no transcript found (one somewhere code-factory doesn't look, as
// for a long worktree path Claude Code hashes) doesn't hold its turn open: a lost Stop ends it after the normal
// grace, as with a transcript.
func TestALostStopEndsATurnWithNoTranscriptOnceAHookFired(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJobOnAnAccount(t)
	s.TypeInto(j.Name, "!stop-lost-untranscribed")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
}

// With no Stop, the turn's last line comes from the session's transcript, in its account's config folder: here a
// merge step that ends stuck, with the merge skill's reason.
func TestALostStopTakesItsLastLineFromTheTranscript(t *testing.T) {
	testharness.Parallel(t)
	folder := testharness.GitRepo(t)
	s, _ := widgets(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: folder, Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %q", code, msg)
	}
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branchOf(s, j.ID), State: "OPEN"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("awaiting merge", func() bool { return jobByID(s, j.ID).Status == "awaiting-merge" })
	if code, b := s.Post("/api/merge", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, b)
	}
	s.TypeInto(j.Name, `!stop-lost Three fix rounds spent.\nMERGE STUCK: CI test job still fails after 3 rounds`)
	s.WaitFor("stuck", func() bool { return jobByID(s, j.ID).Status == "merge-stuck" })
	if _, st := status(s, j.ID); len(st.NeedsYou) != 1 || st.NeedsYou[0].Why != "CI test job still fails after 3 rounds" {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	if p := s.HookPosts(); len(p) != 1 {
		t.Errorf("hook posts: %+v", p)
	}
}

// Without a hook, the screen check still sees a waiting prompt: needs you and a notification, and out again once
// it is answered.
func TestScreenCheckSeesAPromptWithoutAHook(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!ask-quiet")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	if p := s.HookPosts(); len(p) != 0 {
		t.Fatalf("a hook fired: %+v", p)
	}
	if _, st := status(s, j.ID); len(st.NeedsYou) != 1 || !strings.Contains(st.NeedsYou[0].Why, "prompt") {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	s.WaitFor("a notification", func() bool { return len(s.Notifications()) == 1 })

	s.TypeInto(j.Name, "1")
	s.WaitFor("working again", func() bool { got, _ := status(s, j.ID); return got == "working" })
}

// Only the job's own session may post its hooks: its hook token, which no other job and no page has.
func TestHookNeedsTheJobsToken(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	body := `{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"x"}`
	for name, try := range map[string]struct{ path, token string }{
		"no token":         {"/hook/" + j.ID, ""},
		"the page's token": {"/hook/" + j.ID, s.Token},
		"no such job":      {"/hook/nope", s.Token},
	} {
		r := s.Request("POST", try.path, strings.NewReader(body))
		r.Header.Del("Authorization")
		if try.token != "" {
			r.Header.Set("Authorization", "Bearer "+try.token)
		}
		if code, b := s.Do(r); code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	r := s.Request("POST", "/hook/"+j.ID, strings.NewReader(body))
	r.Host = "evil.example"
	if code, _ := s.Do(r); code != http.StatusForbidden {
		t.Errorf("another Host: %d", code)
	}
	if got, _ := status(s, j.ID); got != "working" {
		t.Errorf("status %q after refused hooks", got)
	}
}

// A first session in a folder its account hasn't trusted stops at Claude Code's folder-trust check, where no hook
// fires: the screen check puts the job in Needs you (wait kind trust, naming the folder, noting that trusting
// covers the repository) with a notification. code-factory never answers it; you do, and the job works again.
func TestScreenCheckSeesTheFolderTrustCheck(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!trust")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	if p := s.HookPosts(); len(p) != 0 {
		t.Fatalf("a hook fired: %+v", p)
	}
	var st struct {
		Jobs []struct {
			ID       string `json:"id"`
			Worktree string `json:"worktree"`
			WaitKind string `json:"waitKind"`
		} `json:"jobs"`
		NeedsYou []struct {
			Job      string `json:"job"`
			Why      string `json:"why"`
			WaitKind string `json:"waitKind"`
			Note     string `json:"note"`
		} `json:"needsYou"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 1 || st.Jobs[0].WaitKind != "trust" || st.Jobs[0].Worktree == "" {
		t.Fatalf("jobs: %+v", st.Jobs)
	}
	if n := st.NeedsYou; len(n) != 1 || n[0].Job != j.ID || n[0].WaitKind != "trust" ||
		!strings.Contains(n[0].Why, "trust") || !strings.Contains(n[0].Why, st.Jobs[0].Worktree) ||
		!strings.Contains(n[0].Note, "whole repository") {
		t.Errorf("needs you: %+v", n)
	}
	s.WaitFor("a notification", func() bool { return len(s.Notifications()) == 1 })
	if n := strings.Join(s.Notifications()[0], " "); !strings.Contains(n, j.Name) || !strings.Contains(n, "trust") {
		t.Errorf("notification: %q", n)
	}

	// You answer it, through /api/send as through the terminal (TestTheTrustCheckAnsweredInTheTerminal).
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"1"}`); code != http.StatusOK {
		t.Fatalf("send into the trust check: %d %s", code, b)
	}
	s.WaitFor("working again", func() bool { got, _ := status(s, j.ID); return got == "working" })
	if _, st := status(s, j.ID); len(st.NeedsYou) != 0 {
		t.Errorf("still in needs you: %+v", st.NeedsYou)
	}
}

// An account that hasn't finished Claude Code's first-run setup on the Mac opens the job's session on the welcome
// and its theme picker, where no hook fires: the screen check puts the job in Needs you (wait kind setup, not an
// ordinary question), with a note saying the account isn't set up here and how to fix it. code-factory never answers
// it; your own send can, and the job works again.
func TestScreenCheckSeesClaudeCodesFirstRunSetup(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!first-run")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	var st struct {
		Jobs []struct {
			ID       string `json:"id"`
			WaitKind string `json:"waitKind"`
		} `json:"jobs"`
		NeedsYou []struct {
			Job      string `json:"job"`
			Why      string `json:"why"`
			WaitKind string `json:"waitKind"`
			Note     string `json:"note"`
		} `json:"needsYou"`
	}
	s.GetJSON("/api/state", &st)
	if len(st.Jobs) != 1 || st.Jobs[0].WaitKind != "setup" {
		t.Fatalf("jobs: %+v", st.Jobs)
	}
	if n := st.NeedsYou; len(n) != 1 || n[0].Job != j.ID || n[0].WaitKind != "setup" ||
		!strings.Contains(n[0].Why, "first-run setup") || !strings.Contains(n[0].Note, "the Mac") ||
		!strings.Contains(n[0].Note, "sign in") {
		t.Errorf("needs you: %+v", n)
	}
	if code, b := s.Post("/api/send", `{"id":"`+j.ID+`","text":"1"}`); code != http.StatusOK {
		t.Fatalf("send into the first-run setup: %d %s", code, b)
	}
	s.WaitFor("working again", func() bool { got, _ := status(s, j.ID); return got == "working" })
}

// The setup's "Select login method" screen reads idle, stays still and has no transcript: the job stays in Needs you
// however long you take, it doesn't fail, its window stays, and the flow types nothing into it. Answered in the
// terminal, the job works again.
func TestALoginScreenKeepsTheJobInNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!login")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	time.Sleep(15 * testharness.ScreenCheck)
	if got, _ := status(s, j.ID); got != "needs-you" || typed(s, j.SessionID, "/code-factory:pull-request") ||
		!strings.Contains(s.Screen(j.Name), "Select login method") {
		t.Fatalf("status %q on the login screen; screen %q", got, s.Screen(j.Name))
	}
	if _, st := status(s, j.ID); len(st.NeedsYou) != 1 || st.NeedsYou[0].Kind != "setup" {
		t.Errorf("needs you: %+v", st.NeedsYou)
	}
	s.TypeInto(j.Name, "1")
	s.WaitFor("working again", func() bool { got, _ := status(s, j.ID); return got == "working" })
}

// The folder-trust check answered in the job's terminal: the job works again.
func TestTheTrustCheckAnsweredInTheTerminal(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!trust")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	s.TypeInto(j.Name, "1")
	s.WaitFor("working again", func() bool { got, _ := status(s, j.ID); return got == "working" })
	if _, st := status(s, j.ID); len(st.NeedsYou) != 0 {
		t.Errorf("still in needs you: %+v", st.NeedsYou)
	}
}

// notified waits for the session's Notification hook to have been posted.
func notified(t *testing.T, s *testharness.Server) {
	t.Helper()
	s.WaitFor("the Notification hook", func() bool {
		return slices.ContainsFunc(s.HookPosts(), func(p testharness.HookPost) bool { return p.Event == "Notification" })
	})
}

// A session whose turn is over while background shells or a monitor still run (the skills wait on CI and the Claude review in
// them) sits at its prompt, and about a minute later Claude Code sends idle_prompt. Nothing waits on you: the job stays
// working, or merging, and out of Needs you, whether the screen already said they run when the hook arrived or
// says so just after (the hook's settle reads it), or only the last Stop hook did; and a job already in Needs you from idle_prompt goes back on the
// next screen check once its screen says so, even with the finished line wrapped on a narrow pane.
// Once the session says it is done, the flow goes on.
func TestIdlePromptWhileBackgroundTasksRunIsntNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	for _, step := range []string{"working", "merging"} {
		for _, cue := range []string{"!notify-shells idle_prompt", "!notify-shells-wrapped idle_prompt", "!idle-shells-late",
			"!notify-monitor idle_prompt", "!stop-bg-idle", "!notify idle_prompt", "!notify idle_prompt, then !monitor-running"} {
			t.Run(step+" "+cue, func(t *testing.T) {
				var s *testharness.Server
				var j job
				var branch string
				if step == "working" {
					s, j = startedJob(t)
				} else {
					s, j, branch = merging(t)
					s.WaitFor("merging", func() bool { return jobByID(s, j.ID).Status == "merging" })
				}
				cue, then, _ := strings.Cut(cue, ", then ")
				before := len(s.Notifications()) // a merging job's: it waited for the Merge click
				s.TypeInto(j.Name, cue)
				notified(t, s)
				if cue == "!notify idle_prompt" {
					// In Needs you from idle_prompt with nothing running; then the screen says tasks run, with no hook:
					// only the screen check can take it out.
					s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
					if _, st := status(s, j.ID); len(st.NeedsYou) != 1 || st.NeedsYou[0].Kind != "idle_prompt" {
						t.Fatalf("needs you: %+v, want one idle_prompt wait", st.NeedsYou)
					}
					s.TypeInto(j.Name, cmp.Or(then, "!shells-running"))
					s.WaitFor("back to "+step, func() bool { got, _ := status(s, j.ID); return got == step })
				}
				time.Sleep(8 * testharness.ScreenCheck)
				if got, st := status(s, j.ID); got != step || len(st.NeedsYou) != 0 {
					t.Errorf("with background tasks running: %q %+v", got, st.NeedsYou)
				}
				if n := s.Notifications()[before:]; cue != "!notify idle_prompt" && len(n) != 0 {
					t.Errorf("notified: %q", n)
				}

				if step == "working" {
					s.TypeInto(j.Name, "!stop")
					s.WaitFor("turn ended", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
					return
				}
				s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: branch, State: "MERGED"})
				s.TypeInto(j.Name, `!stop MERGED: https://github.com/acme/widgets/pull/12`)
				s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
			})
		}
	}
}

// With nothing left running, idle_prompt still puts a working job in Needs you, and the screen check leaves it there.
func TestIdlePromptWithNothingRunningIsNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	s, j := startedJob(t)
	s.TypeInto(j.Name, "!notify idle_prompt")
	s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
	time.Sleep(8 * testharness.ScreenCheck)
	if got, st := status(s, j.ID); got != "needs-you" || len(st.NeedsYou) != 1 {
		t.Errorf("after the screen checks: %q %+v", got, st.NeedsYou)
	}
}

// A permission prompt on the screen puts a job whose last Stop hook listed running background tasks in Needs you, with
// its hook or without.
func TestAPermissionPromptAfterAStopWithBackgroundTasksIsNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	for _, cue := range []string{"!ask", "!ask-quiet"} {
		t.Run(cue, func(t *testing.T) {
			s, j := startedJob(t)
			s.TypeInto(j.Name, "!stop-bg-idle")
			notified(t, s)
			s.TypeInto(j.Name, cue)
			s.WaitFor("needs you", func() bool { got, _ := status(s, j.ID); return got == "needs-you" })
		})
	}
}

// A permission prompt or a question waits on you whether or not background shells run. That it did is seen by its
// notification: the fake's screen shows no prompt, so the screen check takes the job out of needs you again within a
// second, too soon for a slow machine to be sure of polling it.
func TestAPromptWhileBackgroundShellsRunIsNeedsYou(t *testing.T) {
	testharness.Parallel(t)
	for _, kind := range []string{"permission_prompt", "elicitation_dialog"} {
		t.Run(kind, func(t *testing.T) {
			s, j := startedJob(t)
			s.TypeInto(j.Name, "!notify-shells "+kind)
			s.WaitFor("the notification that it needs you", func() bool {
				return slices.ContainsFunc(s.Notifications(), func(n []string) bool {
					return strings.Contains(strings.Join(n, " "), j.Name+" needs you")
				})
			})
		})
	}
}
