package machine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A session's transcript is where Claude Code keeps it: the account's config folder (~/.claude for the default
// account), projects/, the worktree's path with everything but letters and digits made "-", the session id.
func TestTranscriptPath(t *testing.T) {
	wt := "/Volumes/X/code-factory/.claude/worktrees/acme_issues-3"
	for _, c := range []struct{ configDir, want string }{
		{"", ".claude/projects/-Volumes-X-code-factory--claude-worktrees-acme-issues-3/s1.jsonl"},
		{"~/.claude-work", ".claude-work/projects/-Volumes-X-code-factory--claude-worktrees-acme-issues-3/s1.jsonl"},
		{"/Users/me/.claude-work", "/Users/me/.claude-work/projects/-Volumes-X-code-factory--claude-worktrees-acme-issues-3/s1.jsonl"},
	} {
		if got := (Session{ConfigDir: c.configDir, Worktree: wt, ID: "s1"}).path(); got != c.want {
			t.Errorf("config folder %q: %q, want %q", c.configDir, got, c.want)
		}
	}
	if got := (Session{Worktree: "", ID: "s1"}).path(); got != "" {
		t.Errorf("no worktree: %q", got)
	}
	if got := (Session{Path: "/w/t.jsonl", Worktree: wt, ID: "s1"}).path(); got != "/w/t.jsonl" {
		t.Errorf("a path given: %q", got)
	}
}

// A transcript read says whether the session has started (its transcript is there), stands for how far it and its
// subagents' transcripts have got, and, when asked, gives its last assistant text.
func TestContractATranscriptRead(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		s := Session{ConfigDir: "~/.claude-work", Worktree: "/w/widgets-1", ID: "s1"}
		file := filepath.Join(r.home, ".claude-work", "projects", "-w-widgets-1", "s1.jsonl")
		write := func(p, data string) {
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		none, err := r.machine.Transcript(ctx, s, true)
		if err != nil || none.Started || none.Last != "" {
			t.Fatalf("no transcript yet: %+v %v", none, err)
		}
		entry := func(text string) string {
			return `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
		}
		write(file, `{"type":"user"}`+"\n"+entry("First.")+entry("Done."))
		begun, err := r.machine.Transcript(ctx, s, true)
		if err != nil || !begun.Started || begun.Last != "Done." || begun.Mark == none.Mark {
			t.Fatalf("a transcript: %+v %v", begun, err)
		}
		if quiet, err := r.machine.Transcript(ctx, s, false); err != nil || quiet.Last != "" || quiet.Mark != begun.Mark {
			t.Errorf("not asked for the last text: %+v %v", quiet, err)
		}
		write(filepath.Join(strings.TrimSuffix(file, ".jsonl"), "subagents", "agent-a.jsonl"), "{}\n")
		agent, _ := r.machine.Transcript(ctx, s, false)
		if agent.Mark == begun.Mark {
			t.Error("a subagent's new transcript left the mark as it was")
		}
		write(filepath.Join(strings.TrimSuffix(file, ".jsonl"), "subagents", "agent-a.jsonl"), "{}\n{}\n")
		if grew, _ := r.machine.Transcript(ctx, s, false); grew.Mark == agent.Mark {
			t.Error("a subagent's transcript grew and the mark stayed the same")
		}
		// Only the end is read: an entry cut at its start is skipped.
		write(file, entry("Early.")+strings.Repeat("x", TranscriptTail)+"\n"+entry("Late."))
		if end, _ := r.machine.Transcript(ctx, Session{Path: file}, true); end.Last != "Late." {
			t.Errorf("the end of a long transcript, by its path: %q", end.Last)
		}
		if unknown, err := r.machine.Transcript(ctx, Session{ID: "s1"}, true); err != nil || !unknown.Started {
			t.Errorf("where the transcript is isn't known: %+v %v", unknown, err)
		}
	})
}

// A worker that can't be reached during a read is reported as such.
func TestATranscriptReadOnAWorkerThatCantBeReached(t *testing.T) {
	r := workerRig(t)
	r.down(true)
	if _, err := r.machine.Transcript(context.Background(), Session{Worktree: "/w", ID: "s1"}, true); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a read on a worker that can't be reached: %v", err)
	}
}
