package machine

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
)

// Kept is what a session that ended has left on its machine to go on from.
type Kept struct {
	Transcript int64 // how many bytes its transcript has (Session.From)
	Spool      int64 // how many bytes its job's spool has: every hook up to there is from before
}

// ErrNotKept is a session that can't go on: its worktree or its transcript is gone.
var ErrNotKept = errors.New("not kept")

type notKept string

func (e notKept) Error() string { return string(e) }
func (e notKept) Unwrap() error { return ErrNotKept }

// Kept looks for what session s would go on from: its worktree, a git one still, and its transcript. Without either it
// is ErrNotKept, saying which. spool is its job's spool on a worker, or "". It is one read (Machine.Transcript's).
func (m Machine) Kept(ctx context.Context, s Session, spool string) (Kept, error) {
	p := s.path()
	if p == "" {
		return Kept{}, notKept("it kept no worktree or no session")
	}
	git := path.Join(s.Worktree, ".git")
	parts := []part{{path: git}, {path: p}}
	if m.a.remote() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, readLimit)
		defer cancel()
	} else if real, err := filepath.EvalSymlinks(s.Worktree); err == nil && real != s.Worktree {
		// Claude Code names the transcript's folder for the folder as it is once links are followed.
		s.Worktree = real
		parts = append(parts, part{path: s.path()})
	}
	transcripts := len(parts) - 1
	if spool != "" {
		parts = append(parts, part{path: spool})
	}
	gots, err := m.a.read(ctx, parts)
	if err != nil {
		return Kept{}, m.failed("looking for its worktree and transcript", err)
	}
	if len(gots) != len(parts) {
		return Kept{}, fmt.Errorf("looking for its worktree and transcript%s: %d answers for %d files", m.a.on(), len(gots), len(parts))
	}
	if gots[0].size < 0 {
		return Kept{}, notKept(fmt.Sprintf("its worktree %s is gone%s", path.Dir(git), m.a.on()))
	}
	k := Kept{Transcript: -1}
	for _, g := range gots[1 : 1+transcripts] {
		k.Transcript = max(k.Transcript, g.size)
	}
	if k.Transcript < 0 {
		return Kept{}, notKept(fmt.Sprintf("its session's transcript is gone%s", m.a.on()))
	}
	if spool != "" {
		k.Spool = max(gots[len(gots)-1].size, 0)
	}
	return k, nil
}
