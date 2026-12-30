package main

import (
	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// cloudCerts are the certificates ssh reaches cfg's cloud workers with, from Code Factory Cloud at the config's address
// with the token in dir. It has ssh ask it before each connection to one; write writes the ssh config again.
func cloudCerts(cfg *config.Config, dir string, ssh *workers.SSH, write func() error) *workers.CloudCerts {
	c := &workers.CloudCerts{Dir: dir, SSH: ssh, WriteConfig: write,
		Client: func() *cloud.Client {
			relay := cfg.RemoteAccess().Relay
			if !relay.CloudAvailable() {
				return nil
			}
			return &cloud.Client{Address: relay.Cloud(), Dir: dir}
		},
		Workers: func() []string {
			var out []string
			for _, w := range cfg.WorkerList() {
				if w.Cloud != nil {
					out = append(out, w.Alias)
				}
			}
			return out
		}}
	ssh.Certify = c.Ready
	return c
}
