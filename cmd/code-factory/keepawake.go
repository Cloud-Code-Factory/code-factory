package main

import (
	"context"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// keepAwakeTokens is where a Sprite worker's keep-awake token comes from: for a cloud worker, Code Factory Cloud,
// at the config's address with the token in dir; for a self-run Sprite, fly here or SPRITE_TOKEN, as before.
func keepAwakeTokens(cfg *config.Config, dir string) workers.TokenSource {
	client := func() *cloud.Client { return &cloud.Client{Address: cfg.RemoteAccess().Relay.Cloud(), Dir: dir} }
	return workers.CloudTokens{
		Worker: func(alias string) (string, bool) {
			w, ok := cfg.Worker(alias)
			if !ok || w.Cloud == nil {
				return "", false
			}
			return w.Cloud.ID, true
		},
		SignedIn: func() bool { return client().SignedIn() },
		Mint:     func(ctx context.Context, id string) (string, error) { return client().KeepAwakeToken(ctx, id) },
	}
}
