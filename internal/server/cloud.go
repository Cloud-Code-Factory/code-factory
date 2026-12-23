package server

import (
	"context"
	"net/http"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
)

// The Mac's Cloud tab in Settings: sign in with GitHub's device flow, see the account, sign out. Every
// route is the Mac's only (macOnly): a remote device can't link this Mac to an account, and its Cloud tab only links to
// the account page (RemoteStatus.CloudAccountPage). Without a token, nothing here
// calls Code Factory Cloud: GET /api/cloud then answers from the token file alone.

// cloudSignIns is the console's sign-in under way, or the way the last one ended.
type cloudSignIns struct {
	cur     *CloudSignIn
	macName string // the name it sent; "" none
	cancel  context.CancelFunc
}

// cloudClient is Code Factory Cloud's client, at the config's address; nil when the server has no CloudDir, or while
// Code Factory Cloud has no address (config.Relay.CloudAvailable), so nothing here calls the placeholder.
func (s *Server) cloudClient() *cloud.Client {
	relay := s.cfg.RemoteAccess().Relay
	if s.CloudDir == "" || !relay.CloudAvailable() {
		return nil
	}
	return &cloud.Client{Address: relay.Cloud(), Dir: s.CloudDir, MacName: s.MacName}
}

// cloudStatus is the section's status: the account read from Code Factory Cloud only when this Mac holds a token, and
// the Mac's name only when it doesn't.
func (s *Server) cloudStatus(ctx context.Context, c *cloud.Client) CloudStatus {
	st := CloudStatus{AccountPage: c.AccountPage()}
	s.cloudMu.Lock()
	if cur := s.cloudSignIn.cur; cur != nil {
		v := *cur
		st.SignIn = &v
	}
	sent := s.cloudSignIn.macName
	s.cloudMu.Unlock()
	macName := func() string {
		if st.SignIn != nil && st.SignIn.State == "pending" {
			return sent
		}
		if s.MacName == nil {
			return ""
		}
		return s.MacName(ctx)
	}
	if !c.SignedIn() {
		st.MacName = macName()
		s.noteApp(nil, nil)
		return st
	}
	accountCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	a, err := s.cloudAccount(accountCtx)
	switch {
	case cloud.Is(err, cloud.CodeSignedOut):
		st.MacName = macName()
		s.noteApp(nil, nil)
	case err != nil:
		st.SignedIn, st.Error = true, err.Error()
		s.noteApp(nil, err)
	default:
		st.SignedIn = true
		st.Account = &CloudAccount{Login: a.Login, ID: a.ID, Relay: a.Relay, RelayHostname: a.RelayHostname,
			Workers: a.Workers, WorkerLimit: a.WorkerLimit,
			SpendCapCents: a.SpendCapCents, UsageCents: a.UsageCents, SpendCapReached: a.AtSpendCap(),
			App: &CloudApp{Installed: a.App.Installed, Repos: append([]string{}, a.App.Repos...), InstallURL: a.App.InstallURL}}
		s.noteApp(&a, nil)
	}
	return st
}

func (s *Server) withCloud(h func(http.ResponseWriter, *http.Request, *cloud.Client)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := s.cloudClient()
		if c == nil {
			httpError(w, http.StatusNotFound, "no Code Factory Cloud here")
			return
		}
		h(w, r, c)
	}
}

func (s *Server) getCloud(w http.ResponseWriter, r *http.Request, c *cloud.Client) {
	writeJSON(w, http.StatusOK, s.cloudStatus(r.Context(), c))
}

// startCloudSignIn starts a device-flow sign-in, in place of any under way, and waits for it in the background: the
// section polls GET /api/cloud for how it ends.
func (s *Server) startCloudSignIn(w http.ResponseWriter, r *http.Request, c *cloud.Client) {
	if c.SignedIn() {
		httpError(w, http.StatusConflict, "this Mac is signed in to Code Factory Cloud already: sign out first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	si, err := c.StartSignIn(ctx)
	cancel()
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	wait, stop := context.WithDeadline(context.Background(), si.Expires.Add(time.Minute))
	cur := &CloudSignIn{State: "pending", UserCode: si.UserCode, VerificationURI: si.VerificationURI}
	s.cloudMu.Lock()
	if s.cloudSignIn.cancel != nil {
		s.cloudSignIn.cancel()
	}
	s.cloudSignIn = cloudSignIns{cur: cur, macName: si.MacName, cancel: stop}
	s.cloudMu.Unlock()
	go func() {
		defer stop()
		_, err := c.FinishSignIn(wait, si)
		s.cloudMu.Lock()
		defer s.cloudMu.Unlock()
		if s.cloudSignIn.cur != cur { // replaced, or signed out meanwhile
			return
		}
		switch {
		case err == nil:
			s.cloudSignIn = cloudSignIns{}
			s.kick() // cloud workers are back
		case cloud.Is(err, cloud.CodeDenied):
			s.cloudSignIn.cur = &CloudSignIn{State: "denied", Error: err.Error()}
		case cloud.Is(err, cloud.CodeExpired):
			s.cloudSignIn.cur = &CloudSignIn{State: "expired", Error: err.Error()}
		case wait.Err() == context.DeadlineExceeded:
			s.cloudSignIn.cur = &CloudSignIn{State: "expired", Error: "The sign-in to Code Factory Cloud expired before the code was entered: sign in again."}
		default:
			s.cloudSignIn.cur = &CloudSignIn{State: "failed", Error: err.Error()}
		}
	}()
	writeJSON(w, http.StatusOK, s.cloudStatus(r.Context(), c))
}

// cloudSignOut ends any sign-in under way, turns the Relay level off (nothing keeps using an account the Mac no longer
// holds), revokes this Mac's token and removes it.
func (s *Server) cloudSignOut(w http.ResponseWriter, r *http.Request, c *cloud.Client) {
	s.cloudMu.Lock()
	if s.cloudSignIn.cancel != nil {
		s.cloudSignIn.cancel()
	}
	s.cloudSignIn = cloudSignIns{}
	s.cloudMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if sw := s.RemoteAccess; sw != nil && sw.Cfg.RemoteAccess().Relay.Enabled {
		// Another level that doesn't start says so in Remote access; only the Relay level left on stops the sign-out.
		if err := sw.SetRelay(ctx, false); err != nil && sw.Cfg.RemoteAccess().Relay.Enabled {
			httpError(w, http.StatusInternalServerError, "turning the Relay level off: "+err.Error())
			return
		}
	}
	if err := c.SignOut(ctx); err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.cloudStatus(r.Context(), c))
}
