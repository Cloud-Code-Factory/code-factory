package server

import (
	"context"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// The Code Factory GitHub App (ADR 0013): jobs on cloud workers reach GitHub only through it, so a repo runs on
// cloud workers only where the account says it is installed. The scheduler asks GitHubAppWhy for each cloud worker;
// the repo's worker setting gets AppMissing, the note with the install link. Both answer from the account as last
// read: read again, in the background, when older than appFresh, and whenever Settings reads it (cloudStatus). Nothing here calls Code
// Factory Cloud unless the config has a cloud worker and this Mac is signed in.

// appFresh is how long the account's App, as last read, is used before it is read again.
const appFresh = 30 * time.Second

// appCache is the account's App as last read, or the error reading it, and when.
type appCache struct {
	mu   sync.Mutex // guards the fields; never held while the account is read
	at   time.Time
	app  *cloud.GitHubApp // nil: signed out, or unreadable (err)
	err  error
	read bool
	// reading is closed when the read under way ends; nil when none is. One read serves every repo's ask.
	reading chan struct{}
}

// noteApp keeps the account's App as just read (a nil account: signed out); err when it couldn't be read.
func (s *Server) noteApp(a *cloud.Account, err error) {
	s.app.mu.Lock()
	defer s.app.mu.Unlock()
	s.setApp(a, err)
}

func (s *Server) setApp(a *cloud.Account, err error) {
	s.app.at, s.app.err, s.app.app, s.app.read = time.Now(), err, nil, true
	if a != nil {
		g := a.App
		g.Repos = append([]string(nil), g.Repos...)
		s.app.app = &g
	}
}

// githubApp is the account's App: nil, with no error, when this Mac isn't signed in to Code Factory Cloud. An answer
// older than appFresh is read again in the background, the last one answered meanwhile; only the first read, with
// no answer yet, is waited for.
func (s *Server) githubApp() (*cloud.GitHubApp, error) {
	s.app.mu.Lock()
	if s.app.read && time.Since(s.app.at) < appFresh {
		defer s.app.mu.Unlock()
		return s.app.app, s.app.err
	}
	s.app.mu.Unlock()
	c := s.cloudClient()
	if c == nil || !c.SignedIn() {
		s.noteApp(nil, nil)
		return nil, nil
	}
	s.app.mu.Lock()
	if s.app.reading == nil {
		done := make(chan struct{})
		s.app.reading = done
		go s.readApp(c, done)
	}
	done := s.app.reading
	if s.app.read {
		defer s.app.mu.Unlock()
		return s.app.app, s.app.err
	}
	s.app.mu.Unlock()
	<-done
	s.app.mu.Lock()
	defer s.app.mu.Unlock()
	return s.app.app, s.app.err
}

// readApp reads the account's App from Code Factory Cloud, with no lock held, keeps it, then closes done.
func (s *Server) readApp(c *cloud.Client, done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a, err := c.Account(ctx)
	s.app.mu.Lock()
	defer s.app.mu.Unlock()
	switch {
	case cloud.Is(err, cloud.CodeSignedOut):
		s.setApp(nil, nil)
	case err != nil:
		s.setApp(nil, err)
	default:
		s.setApp(&a, nil)
	}
	s.app.reading = nil
	close(done)
}

// GitHubAppWhy is why a cloud worker can't take repo's jobs for want of the Code Factory GitHub App, or "" when the
// App is installed on it: the scheduler's GitHubApp.
func (s *Server) GitHubAppWhy(repo string) string {
	app, err := s.githubApp()
	switch {
	case err != nil:
		return "Code Factory Cloud's account can't be read, so whether the Code Factory GitHub App is installed on this repo isn't known: " + err.Error()
	case app == nil:
		return cloud.WhySignedOut
	case !app.InstalledOn(repo):
		return "the Code Factory GitHub App isn't installed on this repo, so its jobs couldn't reach GitHub there: install it on the repo (Settings › Code Factory Cloud)"
	}
	return ""
}

// appView fills in the repo's AppMissing: with a cloud worker in the config and the account read, the note its worker
// setting shows while the App isn't installed on it.
func (s *Server) appView(rs *RepoState, repo config.Repo) {
	if !hasCloudWorker(s.cfg) {
		return
	}
	app, err := s.githubApp()
	if err != nil || app == nil || app.InstalledOn(repo.Name) {
		return
	}
	rs.AppMissing = &AppMissing{InstallURL: app.InstallURL}
}

func hasCloudWorker(cfg *config.Config) bool {
	for _, w := range cfg.WorkerList() {
		if w.Cloud != nil {
			return true
		}
	}
	return false
}
