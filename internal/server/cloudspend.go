package server

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Spend cap and availability of cloud workers: a cloud worker's card shows its usage this month and, while the
// account says cloud workers aren't available (signed out, not included, the spend cap reached), why it takes no job, on
// every device. The account is read again whenever Settings › Workers or Code Factory Cloud loads, which Settings does
// while it is open; placement asks CloudWhy before each start on a cloud worker.
//
// The usage is also in the state and in the wall display's summary, for every device that may read them. They serve what
// was last read (cloud.Usage): in the background (WatchCloudUsage), or for the Mac's Settings › Workers.

// cloudAvailability is the account's last word on cloud workers, made on first use.
func (s *Server) cloudAvailability() *cloud.Availability {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if s.cloudAvail == nil {
		s.cloudAvail = &cloud.Availability{Client: s.cloudClient}
	}
	return s.cloudAvail
}

// CloudWhy is why cloud workers take no job now, "" when they can (placement.Checker.CloudWhy): fresh reads the
// account again. An account that can use them isn't enough: this Mac must also be able to reach them (CloudSSHWhy).
func (s *Server) CloudWhy(ctx context.Context, fresh bool) string {
	why := s.cloudAvailability().Why(ctx, fresh)
	if why == "" && s.CloudSSHWhy != nil {
		return s.CloudSSHWhy(ctx, fresh) // the account was just seen to be good: a refusal may be over
	}
	return why
}

// cloudAccount reads the account, keeping what it says of cloud workers for the scheduler.
func (s *Server) cloudAccount(ctx context.Context) (cloud.Account, error) {
	return s.cloudAvailability().Account(ctx)
}

// WatchCloudUsage reads the cloud workers' usage now and then whenever it is due (cloud.Usage.Due), until ctx ends, looking
// every so often whether it is: a sign-in or a first cloud worker then needn't wait for the next read.
func (s *Server) WatchCloudUsage(ctx context.Context, every time.Duration) {
	for {
		s.RefreshCloudUsage(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// RefreshCloudUsage reads the cloud workers' usage if it is due, the config has a cloud worker and this Mac is signed in to
// Code Factory Cloud.
func (s *Server) RefreshCloudUsage(ctx context.Context) {
	if u := s.cloudUsage(); s.hasCloudWorker() && u.Due() {
		readCloudUsage(ctx, u)
	}
}

// readCloudUsage reads the usage. A read that fails leaves what was read before it, so it only goes in the debug log.
func readCloudUsage(ctx context.Context, u *cloud.Usage) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := u.Read(ctx); err != nil {
		slog.Debug("reading the cloud workers' usage", "error", cloud.LogText(err))
	}
}

func (s *Server) hasCloudWorker() bool {
	return slices.ContainsFunc(s.cfg.WorkerList(), func(wk config.Worker) bool { return wk.Cloud != nil })
}

// cloudUsage is the cloud workers' usage as last read, made on first use.
func (s *Server) cloudUsage() *cloud.Usage {
	s.cloudMu.Lock()
	defer s.cloudMu.Unlock()
	if s.usage == nil {
		s.usage = &cloud.Usage{Client: s.cloudClient}
	}
	return s.usage
}

// usageCents is each cloud worker's usage this month by its alias, as last read: none for a worker whose usage isn't
// known, or the operator's own. It calls nothing, and is matched by the worker's ID, so one added under a removed one's
// name doesn't have its usage.
func (s *Server) usageCents() map[string]*int64 {
	if !s.hasCloudWorker() {
		return nil
	}
	byID, out := s.cloudUsage().Cents(), map[string]*int64{}
	for _, wk := range s.cfg.WorkerList() {
		if wk.Cloud == nil {
			continue
		}
		if cents, ok := byID[wk.Cloud.ID]; ok {
			out[wk.Alias] = &cents
		}
	}
	return out
}

// cloudCards fills in the cloud workers' cards: why they take no job, and their usage this month, read again only for the
// Mac (local). fresh reads the account again (the Mac's view read it already).
func (s *Server) cloudCards(ctx context.Context, ws []WorkerView, local, fresh bool) {
	any := false
	for _, w := range ws {
		any = any || w.Cloud
	}
	if !any {
		return
	}
	why := s.CloudWhy(ctx, fresh)
	if local {
		readCloudUsage(ctx, s.cloudUsage())
	}
	usage := s.usageCents()
	for i := range ws {
		w := &ws[i]
		if !w.Cloud {
			continue
		}
		if w.State == "" {
			w.Unavailable = why
		}
		w.UsageCents = usage[w.Alias]
	}
}
