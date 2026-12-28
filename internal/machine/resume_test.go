package machine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// keptJob is a job's worktree on r, with the transcript of its session, on an account of its own, and its spool.
func keptJob(t *testing.T, r rig) (Session, string) {
	t.Helper()
	ctx := context.Background()
	start, err := r.machine.Begin(ctx, What{Kind: Job, Repo: r.repo})
	if err != nil {
		t.Fatal(err)
	}
	defer start.Done()
	wt, err := start.Worktree(ctx, "widgets-spec-3")
	if err != nil {
		t.Fatal(err)
	}
	s := Session{ConfigDir: "~/.claude-work", Worktree: wt.Path, ID: "s1"}
	writeIn(t, filepath.Join(r.home, s.path()), `{"type":"user"}`+"\n")
	spool := filepath.Join(r.home, "spool", "job1.jsonl")
	writeIn(t, spool, "{}\n{}\n")
	return s, spool
}

// What a session goes on from is its worktree and its transcript: one that is gone is named, and otherwise how far the
// transcript and the spool have got is told.
func TestContractWhatIsKeptOfASession(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		s, spool := keptJob(t, r)
		got, err := r.machine.Kept(ctx, s, spool)
		if err != nil || got != (Kept{Transcript: 16, Spool: 6}) {
			t.Fatalf("kept %+v %v", got, err)
		}
		if got, err := r.machine.Kept(ctx, s, ""); err != nil || got.Spool != 0 {
			t.Errorf("with no spool: %+v %v", got, err)
		}
		other := s
		other.ID = "s2"
		if _, err := r.machine.Kept(ctx, other, spool); !errors.Is(err, ErrNotKept) || !strings.Contains(err.Error(), "transcript") {
			t.Errorf("no transcript: %v", err)
		}
		if err := os.RemoveAll(s.Worktree); err != nil {
			t.Fatal(err)
		}
		if _, err := r.machine.Kept(ctx, s, spool); !errors.Is(err, ErrNotKept) || !strings.Contains(err.Error(), s.Worktree) {
			t.Errorf("no worktree: %v", err)
		}
	})
}

func TestWhatIsKeptOnAWorkerThatCantBeReached(t *testing.T) {
	r := workerRig(t)
	r.down(true)
	if _, err := r.machine.Kept(context.Background(), Session{Worktree: "/w", ID: "s1"}, ""); !errors.Is(err, ErrUnreachable) {
		t.Errorf("got %v", err)
	}
}

// A job's window opened to resume has claude go on with the session it names, and begin none.
func TestContractAResumedSessionIsNamedByResume(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		start, err := r.machine.Begin(ctx, What{Kind: Job, Repo: r.repo})
		if err != nil {
			t.Fatal(err)
		}
		defer start.Done()
		wt, err := start.Worktree(ctx, "widgets-spec-3")
		if err != nil {
			t.Fatal(err)
		}
		id := "11111111-2222-4333-8444-555555555555"
		if _, err := start.Open(ctx, Opening{Name: wt.Name, Dir: wt.Path, JobID: "job1", SessionID: id, Resume: true, Prompt: "Carry on.",
			HookToken: "tok123"}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the session to start", func() bool { return len(runs(t, r)) == 1 })
		args := runs(t, r)[0].Args
		if i := slices.Index(args, "--resume"); i < 0 || args[i+1] != id || slices.Contains(args, "--session-id") {
			t.Errorf("args %q", args)
		}
		if !slices.Equal(args[len(args)-2:], []string{"--", "Carry on."}) {
			t.Errorf("its first line: %q", args)
		}
	})
}

// A read from where a session was resumed says nothing of the turns before: it has started once there is a new one, and
// its last text is a new one's.
func TestContractATranscriptReadFromWhereItWasResumed(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		s := Session{ConfigDir: "~/.claude-work", Worktree: "/w/widgets-1", ID: "s1"}
		file := filepath.Join(r.home, s.path())
		entry := func(text string) string {
			return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
		}
		data := `{"type":"user"}` + "\n" + entry("Before.")
		s.From = int64(len(data))
		read := func(what string, started bool, last string) {
			t.Helper()
			for _, asked := range []bool{false, true} {
				got, err := r.machine.Transcript(ctx, s, asked)
				if err != nil || got.Started != started || asked && got.Last != last {
					t.Errorf("%s (last asked: %t): %+v %v", what, asked, got, err)
				}
			}
		}
		writeIn(t, file, data)
		read("resumed, nothing new", false, "")
		data += `{"type":"mode","mode":"auto"}` + "\n"
		writeIn(t, file, data)
		read("a line that is no turn", false, "")
		data += `{"type":"user"}` + "\n"
		writeIn(t, file, data)
		read("its first line taken", true, "")
		data += entry("After.")
		writeIn(t, file, data)
		read("a new turn", true, "After.")
	})
}
