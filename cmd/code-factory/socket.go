package main

import (
	"context"
	"log/slog"
	"slices"

	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// The -tmux-socket flag's words. ownSocket is the tmux server the jobs run on (tmux -L code-factory): one of their
// own, so a kill-server, a crash or anything else done to the default server, which busd, other tools and your own
// terminals share, leaves the jobs alone.
const (
	autoSocket    = "auto"    // ownSocket, unless jobs from before still run on the default server (chooseSocket)
	defaultSocket = "default" // the default tmux server, shared with everything else
	ownSocket     = "code-factory"
)

// chooseSocket is the tmux socket (tmux -L) code-factory runs on for flag: "" for the default server. auto is
// ownSocket, except while a running job's window is still on the default server, where an older code-factory put
// it: moving would fail every such job, so this run stays there, and a later restart with none left moves.
func chooseSocket(ctx context.Context, flag string, store *state.Store, shared *tmux.Tmux) string {
	switch flag {
	case autoSocket:
	case defaultSocket, "":
		return ""
	default:
		return flag
	}
	ws, err := shared.Windows(ctx, sessions.TmuxSession)
	if err != nil {
		slog.Warn("tmux: reading the default server for jobs from before", "error", err.Error())
	}
	n := 0
	for _, j := range store.Jobs() {
		if jobs.Running(j) && j.Worker == "" && slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.ID == j.Window }) {
			n++
		}
	}
	if n > 0 {
		slog.Info("tmux: jobs from before still run on the default tmux server, so Code Factory stays on it until a restart finds none there",
			"jobs", n, "own server", ownSocket)
		return ""
	}
	return ownSocket
}
