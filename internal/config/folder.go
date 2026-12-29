package config

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// CloneFolder is where Code Factory's clone of the repo name (owner/name) is on any machine, from the home folder there.
func CloneFolder(name string) string { return "code-factory/" + name }

// OwnClone says whether the repo has its own clone on the Mac, one Code Factory makes and looks after: the config gives
// it no folder.
func (r Repo) OwnClone() bool { return r.Folder == "" }

// MacFolder is the folder the repo uses on the Mac, the one place that says: the operator's (Folder), or its own
// clone's under the home folder home ("": this process's), which is there only once a start on the Mac has made it
// (package machine). "" when there is no home folder to name.
func (r Repo) MacFolder(home string) string {
	if !r.OwnClone() {
		return r.Folder
	}
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return ""
		}
	}
	return filepath.Join(home, CloneFolder(r.Name))
}

// OnMac says whether the repo's files can be read in its MacFolder: always there when the operator gave the folder, and once
// a start on the Mac made it when it is the repo's own clone.
func (r Repo) OnMac(home string) bool {
	if !r.OwnClone() {
		return true
	}
	_, err := os.Stat(filepath.Join(r.MacFolder(home), ".git"))
	return err == nil
}

// githubRemote is a GitHub remote URL: git@github.com:owner/name(.git), ssh://git@github.com/owner/name(.git) or
// https://github.com/owner/name(.git).
var githubRemote = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com/|https://(?:[^@/]+@)?github\.com/|git://github\.com/)([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// Checkout checks that folder is a git checkout with a GitHub remote, and returns the checkout's top folder and the
// repo's owner/name on GitHub: origin's, or else the first GitHub remote's. An error is Invalid; top is
// given with it when the checkout is there but has no such remote.
func Checkout(folder string) (top, name string, err error) {
	folder = expandHome(strings.TrimSpace(folder))
	if folder == "" {
		return "", "", Invalid{"name the repo's folder"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", folder, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", "", Invalid{folder + " isn't a git checkout"}
	}
	top = strings.TrimSpace(string(out))
	out, err = exec.CommandContext(ctx, "git", "-C", top, "remote").Output()
	if err != nil {
		return "", "", Invalid{"can't list " + top + "'s remotes: " + err.Error()}
	}
	remotes := strings.Fields(string(out))
	for i, r := range remotes { // origin first
		if r == "origin" {
			remotes[0], remotes[i] = remotes[i], remotes[0]
		}
	}
	for _, r := range remotes {
		// The address git uses, then the one written down: the user's url.<base>.insteadOf may turn either into one
		// that isn't GitHub's by its looks.
		for _, args := range [][]string{{"remote", "get-url", r}, {"config", "--get", "remote." + r + ".url"}} {
			url, err := exec.CommandContext(ctx, "git", append([]string{"-C", top}, args...)...).Output()
			if err != nil {
				continue
			}
			if m := githubRemote.FindStringSubmatch(strings.TrimSpace(string(url))); m != nil {
				return top, m[1], nil
			}
		}
	}
	return top, "", Invalid{top + " has no GitHub remote"}
}
