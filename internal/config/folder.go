package config

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// githubRemote is a GitHub remote URL: git@github.com:owner/name(.git), ssh://git@github.com/owner/name(.git) or
// https://github.com/owner/name(.git).
var githubRemote = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com/|https://(?:[^@/]+@)?github\.com/|git://github\.com/)([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// Checkout checks that folder is a git checkout with a GitHub remote, and returns the checkout's top folder and the
// repo's owner/name on GitHub: origin's, or else the first GitHub remote's. An error is Invalid.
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
		url, err := exec.CommandContext(ctx, "git", "-C", top, "remote", "get-url", r).Output()
		if err != nil {
			continue
		}
		if m := githubRemote.FindStringSubmatch(strings.TrimSpace(string(url))); m != nil {
			return top, m[1], nil
		}
	}
	return "", "", Invalid{top + " has no GitHub remote"}
}
