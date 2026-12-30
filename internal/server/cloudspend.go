package server

import (
	"context"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
)

// Spend cap and availability of cloud workers: a cloud worker's card shows its usage this month (the Mac's
// console only) and, while the account says cloud workers aren't available (signed out, not included, the spend cap
// reached), why it takes no job (every device). The account is read again whenever Settings › Workers or Code Factory
// Cloud loads, which Settings does while it is open; placement asks CloudWhy before each start on a cloud worker.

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

// cloudCards fills in the cloud workers' cards: why they take no job, and on the Mac (local) their usage this month.
// fresh reads the account again (the Mac's view read it already).
func (s *Server) cloudCards(ctx context.Context, ws []WorkerView, local, fresh bool) {
	any := false
	for _, w := range ws {
		any = any || w.Cloud
	}
	if !any {
		return
	}
	why := s.CloudWhy(ctx, fresh)
	usage := map[string]int64{}
	if c := s.cloudClient(); local && c != nil && c.SignedIn() {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		if list, err := c.Workers(ctx); err == nil {
			for _, cw := range list {
				usage[cw.Name] = cw.UsageCents
			}
		}
		cancel()
	}
	for i := range ws {
		w := &ws[i]
		if !w.Cloud {
			continue
		}
		if w.State == "" {
			w.Unavailable = why
		}
		if u, ok := usage[w.Alias]; ok {
			w.UsageCents = &u
		}
	}
}
