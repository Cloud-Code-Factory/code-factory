package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Grants are the job grants of cloud workers (ADR 0013): a job there reaches GitHub with tokens its worker
// exchanges its grant for, never a gh sign-in there. A self-run worker's jobs get none.
type Grants interface {
	// Cloud says whether the worker alias is a cloud worker, whose jobs get a grant.
	Cloud(alias string) bool
	// Grant is a new grant for job (its id) on the cloud worker alias, for repo (owner/name).
	Grant(ctx context.Context, alias, repo, job string) (machine.Grant, error)
	// Revoke revokes job's grant on the cloud worker alias, also once that is out of the config; one already gone, or on
	// a worker that isn't a cloud worker, is no error.
	Revoke(ctx context.Context, alias, job string) error
}

// useGrant gives job, starting on worker, its grant when worker is a cloud worker, and says whether it did. A grant
// that can't be had refuses the start (WorkerNotReady): nothing was claimed, and the item stays queued. A blank
// terminal on a cloud worker gets one the same way, its id as the job (what names it: "job" or "terminal").
func (m *Manager) useGrant(ctx context.Context, begun *machine.Start, worker, repo, job, what string) (bool, error) {
	if worker == "" || m.Grants == nil || !m.Grants.Cloud(worker) {
		return false, nil
	}
	g, err := m.Grants.Grant(ctx, worker, repo, job)
	if err != nil {
		return false, RefusedBy(worker, "worker "+worker, workers.It(fmt.Sprintf("can't reach GitHub for this %s: %v", what, err)))
	}
	if err := begun.UseGrant(ctx, job, g); err != nil {
		m.endGrant(context.WithoutCancel(ctx), worker, job)
		if errors.Is(err, machine.ErrUnreachable) {
			return false, RefusedBy(worker, "worker "+worker, workers.It(fmt.Sprintf("is unreachable: %v", err)))
		}
		return false, RefusedBy(worker, "worker "+worker, workers.Says(err.Error()))
	}
	return true, nil
}

// endGrant revokes job's grant (or a blank terminal's, by its id) on the cloud worker alias, and removes its files there. Neither is the job's failure:
// a grant the Mac can't revoke still lapses at its longest life, and a worker that can't be reached keeps only a
// grant that no longer works.
func (m *Manager) endGrant(ctx context.Context, alias, job string) {
	m.revokeGrant(ctx, alias, job)
	m.dropGrant(ctx, alias, job)
}

// endGrantSoon is endGrant on its own, for a job that has just ended.
func (m *Manager) endGrantSoon(ctx context.Context, alias, job string) {
	done := make(chan struct{})
	m.grantMu.Lock()
	if m.grantEnds == nil {
		m.grantEnds = map[string]chan struct{}{}
	}
	m.grantEnds[job] = done
	m.grantMu.Unlock()
	go func() {
		defer func() {
			m.grantMu.Lock()
			if m.grantEnds[job] == done {
				delete(m.grantEnds, job)
			}
			m.grantMu.Unlock()
			close(done)
		}()
		m.endGrant(ctx, alias, job)
	}()
}

// awaitGrantEnd waits until an end of job's grant that is under way is over, or ctx ends: a resumed job gets a new grant
// under the same id, which that would revoke too.
func (m *Manager) awaitGrantEnd(ctx context.Context, job string) {
	m.grantMu.Lock()
	done := m.grantEnds[job]
	m.grantMu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// revokeGrant revokes job's grant on the cloud worker alias at Code Factory Cloud; one it can't revoke lapses at its
// longest life.
func (m *Manager) revokeGrant(ctx context.Context, alias, job string) {
	if m.Grants == nil || alias == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := m.Grants.Revoke(ctx, alias, job); err != nil {
		slog.Warn("revoking a grant: it lapses at its longest life", "worker", alias, "job", job, "error", err)
	}
}

// dropGrant removes job's grant folder from the cloud worker alias.
func (m *Manager) dropGrant(ctx context.Context, alias, job string) {
	if m.Grants == nil || !m.Grants.Cloud(alias) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := m.machineFor(alias).DropGrant(ctx, job); err != nil {
		slog.Warn("removing a grant from its worker", "worker", alias, "job", job, "error", err)
	}
}
