package config

import (
	"regexp"
	"strings"
)

// webPrefix and gitPrefix are what comes before owner/name in a link to a repo on github.com and in its SSH or git
// clone address.
var (
	webPrefix = regexp.MustCompile(`^(?i:https?://(?:[^@/]+@)?(?:www\.)?github\.com/|(?:www\.)?github\.com/)`)
	gitPrefix = regexp.MustCompile(`^(?i:git@github\.com:|ssh://git@github\.com/|git://github\.com/)`)
)

// GitHubName is the owner/name in what the operator typed or pasted to name a repo on GitHub: owner/name itself, a link
// to the repo or to a page of it, or its HTTPS or SSH clone address. An error is Invalid, and doesn't repeat what was
// typed: a pasted address can hold a password. Whether there is such a repo is GitHub's to say (tracker.ReadRepo).
func GitHubName(typed string) (string, error) {
	rest := strings.TrimSpace(typed)
	if p := webPrefix.FindString(rest); p != "" {
		rest, _, _ = strings.Cut(rest[len(p):], "#")
		rest, _, _ = strings.Cut(rest, "?")
		if parts := strings.SplitN(rest, "/", 3); len(parts) == 3 { // a page of the repo's, such as its issues
			rest = parts[0] + "/" + parts[1]
		}
	} else {
		rest = strings.TrimSuffix(rest[len(gitPrefix.FindString(rest)):], "/")
	}
	name := strings.TrimSuffix(rest, ".git")
	if !validRepoName(name) {
		return "", Invalid{"give the repo's GitHub name as owner/name, or a link to it on github.com"}
	}
	return name, nil
}

// validRepoName says whether name is owner/name as GitHub could have it. One of only dots isn't, and its clone's place
// would be another folder.
func validRepoName(name string) bool {
	owner, repo, _ := strings.Cut(name, "/")
	return repoName.MatchString(name) && strings.Trim(owner, ".") != "" && strings.Trim(repo, ".") != ""
}
