package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
)

// githubError is a request refused because GitHub couldn't be asked: configError answers it 502.
type githubError struct{ msg string }

func (e githubError) Error() string { return e.msg }

// repoToAdd is the repo req names, for Add repo and Finish setup alike: the name it is saved under, and its folder, ""
// for one added by its GitHub name, which has its own clone. A request has the name or the folder; both, or neither, is
// Invalid. The name comes back with an error too, once it is known.
func repoToAdd(ctx context.Context, req RepoAdd) (name, folder string, err error) {
	byName, byFolder := strings.TrimSpace(req.Name) != "", strings.TrimSpace(req.folder()) != ""
	switch {
	case byName && byFolder:
		return "", "", config.Invalid{Msg: "give the repo's GitHub name or its folder, not both"}
	case byName:
		name, err = nameOnGitHub(ctx, req.Name)
		return name, "", err
	case byFolder:
		folder, name, err = config.Checkout(req.folder())
		return name, folder, err
	}
	return "", "", config.Invalid{Msg: "give the repo's GitHub name or its folder"}
}

// nameOnGitHub asks GitHub about the repo typed names (config.GitHubName) and returns the name it has there. A repo that
// jobs couldn't work in, as gh's sign-in can't see it or push to it, or it is archived, is Invalid, and a GitHub that
// couldn't be asked a githubError; both say why.
func nameOnGitHub(ctx context.Context, typed string) (string, error) {
	name, err := config.GitHubName(typed)
	if err != nil {
		return "", err
	}
	r, err := tracker.ReadRepo(ctx, name)
	switch {
	case errors.Is(err, tracker.ErrNoRepo):
		return name, config.Invalid{Msg: name + " doesn't exist on GitHub, or gh's sign-in on the Mac can't see it"}
	case err != nil:
		return name, githubError{"couldn't check " + name + " on GitHub: " + err.Error()}
	case r.Archived:
		return r.Name, config.Invalid{Msg: r.Name + " is archived on GitHub, so nothing can be pushed to it"}
	case !r.CanPush:
		return r.Name, config.Invalid{Msg: "gh's sign-in on the Mac can't push to " + r.Name + ", which its jobs need"}
	}
	return r.Name, nil
}

// gitHubRepos lists the repos gh's sign-in can push to (GET /api/github-repos), for Add repo's name field to search:
// the last pushed to first, those the config has marked. It needs no config. 502, with what gh said, when they can't be
// read. From a remote device only with the live terminal allowed, as adding one is (ADR 0009).
func (s *Server) gitHubRepos(w http.ResponseWriter, r *http.Request) {
	names, err := tracker.MyRepos(r.Context())
	if err != nil {
		configError(w, githubError{err.Error()})
		return
	}
	added := map[string]bool{}
	for _, repo := range s.cfg.RepoList() {
		added[strings.ToLower(repo.Name)] = true
	}
	list := make([]GitHubRepo, len(names))
	for i, name := range names {
		list[i] = GitHubRepo{Name: name, Added: added[strings.ToLower(name)]}
	}
	writeJSON(w, http.StatusOK, list)
}
