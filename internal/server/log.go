package server

import (
	"errors"
	"log/slog"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// logAction logs one of your actions in the console once the server has answered it: Info when it was done, Info
// with why when it was refused (jobs.Refused, an unknown job, a config edit its checks refuse: nothing touched), Warn with the error when it failed part way.
func logAction(action string, err error, args ...any) {
	var refused jobs.Refused
	var notFound jobs.NotFound
	var cfgNotFound config.NotFound
	var invalid config.Invalid
	var conflict config.Conflict
	switch {
	case err == nil:
		slog.Info("console: "+action, args...)
	case errors.As(err, &refused):
		slog.Info("console: "+action+" refused", append(args, "why", refused.Msg)...)
	case errors.As(err, &notFound), errors.As(err, &cfgNotFound), errors.As(err, &invalid), errors.As(err, &conflict):
		slog.Info("console: "+action+" refused", append(args, "why", err.Error())...)
	default:
		slog.Warn("console: "+action+" failed", append(args, "error", err.Error())...)
	}
}

// jobArgs are a job's fields for an action's line: its name and repo, or the id asked for when there is no such job.
func jobArgs(j state.Job, id string) []any {
	if j.ID == "" {
		return []any{"job", id}
	}
	return []any{"job", j.Name, "repo", j.Repo}
}
