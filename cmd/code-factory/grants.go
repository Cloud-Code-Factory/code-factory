package main

import (
	"context"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/machine"
)

// cloudGrants are the job grants of cloud workers, from Code Factory Cloud at the config's address with the
// token in dir.
type cloudGrants struct {
	cfg *config.Config
	dir string
	// made has the cloud worker's ID of each grant made since the start, by job: its worker may be out of the config by the
	// time it is revoked, and back later, when Code Factory Cloud couldn't delete it.
	made *sync.Map
}

func (g cloudGrants) client() *cloud.Client {
	return &cloud.Client{Address: g.cfg.RemoteAccess().Relay.Cloud(), Dir: g.dir}
}

// cloudWorker is the Code Factory Cloud ID of the cloud worker alias; false for any other worker.
func cloudWorker(cfg *config.Config, alias string) (string, bool) {
	w, ok := cfg.Worker(alias)
	if !ok || w.Cloud == nil {
		return "", false
	}
	return w.Cloud.ID, true
}

func (g cloudGrants) Cloud(alias string) bool {
	_, ok := cloudWorker(g.cfg, alias)
	return ok
}

func (g cloudGrants) Grant(ctx context.Context, alias, repo, job string) (machine.Grant, error) {
	id, _ := cloudWorker(g.cfg, alias)
	jg, err := g.client().JobGrant(ctx, id, repo, job)
	if err != nil {
		return machine.Grant{}, err
	}
	g.made.Store(job, id)
	return machine.Grant{Address: jg.ExchangeAddress, Secret: jg.Secret}, nil
}

func (g cloudGrants) Revoke(ctx context.Context, alias, job string) error {
	id, ok := cloudWorker(g.cfg, alias)
	if made, was := g.made.LoadAndDelete(job); was {
		id, ok = made.(string), true
	}
	if !ok {
		return nil
	}
	return g.client().RevokeJobGrant(ctx, id, job)
}
