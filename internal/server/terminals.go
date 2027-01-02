package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

func (s *Server) terminalView(t state.Terminal) BlankTerminal {
	v := BlankTerminal{ID: t.ID, Repo: t.Repo, Kind: t.Kind, Name: t.Name, Title: s.terminalTitle(t), Created: t.Created.Format("2006-01-02T15:04:05Z"),
		Issue: t.Issue, PullRequest: t.PullRequest, Merged: t.Merged, Worker: t.Worker, Notice: t.Notice, Waiting: t.Waiting, WaitKind: t.WaitKind}
	if !t.WaitSince.IsZero() {
		v.WaitSince = t.WaitSince.Format("2006-01-02T15:04:05Z")
	}
	return v
}

// openTerminal opens a blank terminal (a shell in a repo's checkout, a Claude in a worktree of its own): POST /api/terminal {repo, kind: shell|claude}. With issue
// (kind claude), it is that issue's triage terminal, its first prompt /triage <issue>: Start triage, which answers
// the one already open for the issue, if any, rather than open a second. With explain (human or waiting, the list its row is in) it is the issue's explain
// terminal instead, its first prompt code-factory's own explain-issue: Explain, which assigns nobody. Either answers the
// one open, of whichever kind. In a repo set to only assigned to me, a new triage terminal
// also assigns its issue to you when it is nobody's; a failure to is in the terminal's notice. With pullRequest (kind claude) it is that pull request's review terminal in the same way:
// Review, whose session starts by reviewing it, on its own branch (a fork's only as a diff, from the default branch), or with fix Review & fix, which also pushes fixes there (refused for a fork's). 404 for a repo the config hasn't got, 400 for
// another kind, a shell for triage, explaining or a review, an explain that is neither list or has no issue, a negative number or an issue and a pull request together, or fix with no pull request, 409 when the repo's folder is missing or a Claude's worktree can't be
// made, or on a worker when it isn't in the config, can't be reached, or (for a Claude) fails its readiness check for
// the repo's account (nothing opens), and for a pull request that can't be reviewed (jobs.Manager's readForReview). With worker, it opens on that worker (jobs.Manager.OpenTerminal).
func (s *Server) openTerminal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo  string `json:"repo"`
		Kind  string `json:"kind"`
		Issue int    `json:"issue,omitempty"`
		// Explain opens an explain terminal for issue, and is the list its row is in: human or waiting. Left out, an
		// issue's is a triage terminal.
		Explain string `json:"explain,omitempty"`
		// PullRequest opens this pull request's review terminal.
		PullRequest int `json:"pullRequest,omitempty"`
		// Fix has that review fix what it finds and push it to the pull request's branch: Review & fix.
		Fix bool `json:"fix,omitempty"`
		// Worker opens it on the worker with this alias: the repo panel's By hand on menu, as shown; left out, on this
		// machine.
		Worker string `json:"worker,omitempty"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	// It opens even if the page goes away meanwhile, as a job's start does (start).
	t, err := s.Jobs.OpenTerminal(context.WithoutCancel(r.Context()), jobs.TerminalOpening{Repo: req.Repo, Kind: req.Kind,
		Issue: req.Issue, Explain: req.Explain, PullRequest: req.PullRequest, Fix: req.Fix, Worker: req.Worker})
	var unknown jobs.UnknownRepo
	var bad jobs.BadKind
	var badIssue jobs.BadIssueTerminal
	var badReview jobs.BadReview
	var refused jobs.Refused
	switch {
	case err == nil:
		if t.Worker == "" {
			s.Jobs.AskMacTmux(time.Second) // so the state has its processes at once, unless tmux is slow
		}
		writeJSON(w, http.StatusOK, map[string]any{"terminal": s.terminalView(t)})
	case errors.As(err, &unknown):
		httpError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &bad), errors.As(err, &badIssue), errors.As(err, &badReview):
		httpError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &refused):
		refuse(w, err, refused.Msg)
	default:
		httpError(w, http.StatusBadGateway, err.Error())
	}
}

// closeTerminal kills a blank terminal's window: POST /api/terminal/close {id}. 404 for one that isn't listed.
func (s *Server) closeTerminal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	err := s.Jobs.CloseTerminal(r.Context(), req.ID)
	var none jobs.NoTerminal
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"closed": req.ID})
	case errors.As(err, &none):
		httpError(w, http.StatusNotFound, err.Error())
	default:
		httpError(w, http.StatusBadGateway, err.Error())
	}
}

// remoteControl answers Open in Claude: the Remote Control link of the Claude window of ?job=<id> or
// ?terminal=<id> (a blank Claude terminal), {"url": ...}, the session list when its session can't be found; 404 for
// no such job or terminal, or a shell.
func (s *Server) remoteControl(w http.ResponseWriter, r *http.Request) {
	if !s.needJobs(w) {
		return
	}
	var url string
	var ok bool
	if id := r.URL.Query().Get("job"); id != "" {
		url, ok = s.Jobs.JobRemoteControl(r.Context(), id)
	} else if id := r.URL.Query().Get("terminal"); id != "" {
		url, ok = s.Jobs.TerminalRemoteControl(r.Context(), id)
	}
	if !ok {
		httpError(w, http.StatusNotFound, "no Claude window for that job or terminal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}
