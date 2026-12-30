package fakegithub

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// signIn is how this gh is signed in. With GH_TOKEN set, the token must be one the fake Code Factory Cloud
// minted ($FAKE_GH_DIR/tokens.json, testharness.Cloud.ServeGitHub), not expired by its clock, and the call must be
// about the repo it was minted for: otherwise gh fails as GitHub's answer makes it. Without one, on the Mac with
// MacSignedOut, gh isn't signed in, and with SignInRefused GitHub refuses the sign-in, though gh still hands its token out; on the fake worker with WorkerSignedOut, gh isn't signed in at all, and with WorkerExpired GitHub refuses its sign-in. It returns the login to report.
func signIn(dir string, w World, args []string) string {
	tok := os.Getenv("GH_TOKEN")
	if tok == "" {
		if os.Getenv("FAKE_ON_WORKER") == "" {
			if w.MacSignedOut {
				fail("To get started with GitHub CLI, please run:  gh auth login\n" +
					"Alternatively, populate the GH_TOKEN environment variable with a GitHub API authentication token.")
			}
			if w.SignInRefused && !slices.Equal(args, []string{"auth", "token"}) {
				fail("gh: Bad credentials (HTTP 401)\nTry authenticating with:  gh auth login")
			}
			return w.Me
		}
		if w.WorkerSignedOut {
			fail("You are not logged into any GitHub hosts. To log in, run: gh auth login")
		}
		if w.WorkerExpired {
			fail("gh: Bad credentials (HTTP 401)\nTry authenticating with:  gh auth login")
		}
		if w.WorkerLogin != "" {
			return w.WorkerLogin
		}
		return w.Me
	}
	var file struct {
		Now    time.Time `json:"now"`
		Tokens map[string]struct {
			Repo    string    `json:"repo"`
			Expires time.Time `json:"expires"`
		} `json:"tokens"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, "tokens.json"))
	_ = json.Unmarshal(b, &file)
	t, ok := file.Tokens[tok]
	if !ok || !file.Now.Before(t.Expires) {
		fail("HTTP 401: Bad credentials (https://api.github.com/graphql)\nTry authenticating with:  gh auth login")
	}
	if repo := repoOf(args); repo != "" && !strings.EqualFold(repo, t.Repo) {
		fail(fmt.Sprintf("GraphQL: Could not resolve to a Repository with the name '%s'. (repository)", repo))
	}
	return "operator"
}

// repoOf is the repo (owner/name) a call is about: its --repo (-R), the repo gh repo clone clones, or the repo in a
// gh api path; "" when it names none.
func repoOf(args []string) string {
	for i, a := range args {
		if (a == "--repo" || a == "-R") && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--repo="); ok {
			return v
		}
	}
	if len(args) >= 3 && args[0] == "repo" && args[1] == "clone" {
		return args[2]
	}
	if len(args) >= 2 && args[0] == "api" {
		for _, a := range args[1:] {
			if rest, ok := strings.CutPrefix(strings.TrimPrefix(a, "/"), "repos/"); ok {
				if p := strings.SplitN(rest, "/", 3); len(p) >= 2 {
					return p[0] + "/" + p[1]
				}
			}
		}
	}
	return ""
}

// prCreate answers gh pr create --repo R --head B --title T --body B [--base X]: a new open pull request, its URL
// printed as gh does.
func prCreate(dir string, w World, args []string) {
	f := flags(args, "--repo", "--head", "--title", "--body", "--base")
	repo := one(f, "--repo")
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	if msg, ok := w.PRFailures[repo]; ok {
		fail(msg)
	}
	head := one(f, "--head")
	n := 1
	for _, pr := range w.Pulls[repo] {
		n = max(n, pr.Number+1)
		if pr.Head == head && prState(pr) == "OPEN" {
			fail(fmt.Sprintf("a pull request for branch %q into branch \"main\" already exists:\n%s", head, pr.URL))
		}
	}
	for _, is := range w.Issues[repo] {
		n = max(n, is.Number+1)
	}
	if w.Pulls == nil {
		w.Pulls = map[string][]PR{}
	}
	pr := PR{Number: n, Head: head, State: "OPEN", URL: fmt.Sprintf("https://github.com/%s/pull/%d", repo, n)}
	w.Pulls[repo] = append(slices.Clone(w.Pulls[repo]), pr)
	save(dir, w)
	fmt.Println(pr.URL)
}

var permissionOf = regexp.MustCompile(`(\w+):repository\(owner:"([^"]*)",name:"([^"]*)"\)`)

// permissions answers what the sign-in may do in each repo the query names. As GitHub does, a repo it can't see is null
// with a NOT_FOUND error beside the others' answers, and gh prints them all and exits 1.
func permissions(w World, me, query string) {
	data, errs := map[string]any{}, []map[string]any{}
	for _, m := range permissionOf.FindAllStringSubmatch(query, -1) {
		repo := m[2] + "/" + m[3]
		p, ok := w.Permissions[me][repo]
		if !ok {
			p = "WRITE"
		}
		if p == "" {
			data[m[1]] = nil
			errs = append(errs, map[string]any{"type": "NOT_FOUND", "path": []string{m[1]},
				"message": "Could not resolve to a Repository with the name '" + repo + "'."})
			continue
		}
		data[m[1]] = map[string]string{"viewerPermission": p}
	}
	answer := map[string]any{"data": data}
	if len(errs) > 0 {
		answer["errors"] = errs
	}
	_ = json.NewEncoder(w.out).Encode(answer)
	if len(errs) > 0 {
		fail(fmt.Sprint("gh: ", errs[0]["message"]))
	}
}

// repoDetails answers what GitHub says of one repo: its name there, what the sign-in may do in it and whether it is
// archived. One it can't see is null with a NOT_FOUND error, and gh prints both and exits 1.
func repoDetails(w World, me, repo string) {
	if name, ok := w.RepoNames[repo]; ok {
		repo = name
	}
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	p, ok := w.Permissions[me][repo]
	if !ok {
		p = "WRITE"
	}
	if p == "" {
		msg := "Could not resolve to a Repository with the name '" + repo + "'."
		_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"repository": nil},
			"errors": []map[string]any{{"type": "NOT_FOUND", "path": []string{"repository"}, "message": msg}}})
		fail("gh: " + msg)
	}
	_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{
		"nameWithOwner": repo, "viewerPermission": p, "isArchived": slices.Contains(w.Archived, repo)}}})
}
