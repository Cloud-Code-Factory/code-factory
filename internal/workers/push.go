package workers

// Whether a worker's GitHub sign-in can push to the repos that may run on workers, which a job there needs before it can
// open its pull request. GitHub is asked for them all in one query, so the check takes as long with many repos as with
// one, and what it doesn't answer holds nothing back.
//
// It tells what the sign-in's account may do in a repo (GraphQL's viewerPermission), and a repo the sign-in can't see at
// all, as a private one a fine-grained token leaves out. It can't tell that a fine-grained token lacks a permission the
// account has (Contents only to read), nor that it leaves out a public repo, which every token can read: GitHub answers
// both with the account's permission.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// pushWait is how many seconds the worker waits for GitHub's answer. A GitHub that doesn't answer mustn't use up the
// check's own time, which would make the worker Unreachable.
const pushWait = 20

// reposOf are the repos of accounts, each once, sorted.
func reposOf(accounts []Account) []string {
	var out []string
	for _, a := range accounts {
		out = append(out, a.Repos...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// pushProbe is the part of the check's script that asks what gh's sign-in may do in repos: GitHub's answer between
// push-begin and push-end lines. "" when there are none to ask for.
func pushProbe(repos []string) string {
	var q strings.Builder
	for i, r := range repos {
		if owner, name, ok := strings.Cut(r, "/"); ok && plainName(owner) && plainName(name) {
			fmt.Fprintf(&q, ` r%d:repository(owner:"%s",name:"%s"){viewerPermission}`, i, owner, name)
		}
	}
	if q.Len() == 0 {
		return ""
	}
	// The gh api user before it has already renewed a sign-in that expires, which must not be interrupted.
	return fmt.Sprintf(`echo push-begin
gh api graphql --hostname github.com -f query=%s 2>/dev/null </dev/null &
p=$!
(sleep %d && kill "$p") >/dev/null 2>&1 &
w=$!
wait "$p" 2>/dev/null
kill "$w" 2>/dev/null
echo; echo push-end
`, shellQuote("{"+q.String()+" }"), pushWait)
}

// plainName says whether s can be an owner's or a repo's name on GitHub: nothing else goes in the query.
func plainName(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-", c))
	})
}

// cantPush are those of repos that GitHub's answer to pushProbe says the sign-in can't push to: it may only read or
// triage there, or can't see the repo. Any other answer, or none, says nothing of a repo.
func cantPush(answer string, repos []string) map[string]bool {
	var a struct {
		Data   map[string]*struct{ ViewerPermission string }
		Errors []struct {
			Type string
			Path []any
		}
	}
	if json.Unmarshal([]byte(answer), &a) != nil {
		return nil
	}
	out := map[string]bool{}
	for i, r := range repos {
		alias := fmt.Sprintf("r%d", i)
		if got := a.Data[alias]; got != nil {
			out[r] = got.ViewerPermission == "READ" || got.ViewerPermission == "TRIAGE"
			continue
		}
		for _, e := range a.Errors {
			if e.Type == "NOT_FOUND" && len(e.Path) == 1 && e.Path[0] == alias {
				out[r] = true
			}
		}
	}
	return out
}

// addPush adds the problem of accounts' repos the GitHub sign-in can't push to, if there are any: one problem that names
// them, as one sign-in fixes it.
func (r *Readiness) addPush(accounts []Account) {
	var repos []string
	for _, a := range accounts {
		for _, repo := range a.Repos {
			if r.found.cantPush[repo] {
				repos = append(repos, repo)
			}
		}
	}
	if len(repos) > 0 {
		r.add(Problem{Kind: ProblemGitHubPush, Repos: repos, Text: fmt.Sprintf(
			"the GitHub sign-in on %s can't push to %s: none of %s jobs run there until gh is signed in with access to push",
			r.found.alias, strings.Join(repos, " or "), map[bool]string{true: "its", false: "their"}[len(repos) == 1])})
	}
}
