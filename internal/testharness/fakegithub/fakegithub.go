// Package fakegithub is GitHub as tests see it: the `gh` command (Main, built as internal/testharness/fakegh) and GitHub's
// API over HTTP (Handler), which answer from the same world, the issues in $FAKE_GH_DIR/issues.json. Each appends every
// call it gets, as a JSON array of gh's arguments, to $FAKE_GH_DIR/calls.jsonl: a read over HTTP is on record as the
// `gh api` call that makes the same one. gh's own are in $FAKE_GH_DIR/runs.jsonl too.
//
// They answer only the calls code-factory makes; anything else fails naming the call, so a test fails loudly
// when the server starts using one the fake doesn't know yet. Add calls here as tickets need them.
package fakegithub

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Issue is one issue as the fake keeps it.
type Issue struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	State     string   `json:"state"` // OPEN or CLOSED
	Labels    []string `json:"labels"`
	Author    string   `json:"author,omitempty"` // its login; none for a deleted account
	Assignees []string `json:"assignees,omitempty"`
	Body      string   `json:"body,omitempty"`
	BlockedBy []int    `json:"blockedBy,omitempty"` // native dependencies, served by gh api .../dependencies/blocked_by
	SubIssues []int    `json:"subIssues,omitempty"` // served by gh api .../sub_issues
	// Created is when it was created; zero is long ago.
	Created time.Time `json:"created,omitzero"`
	// RefuseComments makes every gh issue comment on it fail.
	RefuseComments bool `json:"refuseComments,omitempty"`
	// RefuseClose makes every gh issue close of it fail, and RefuseEdits every gh issue edit.
	RefuseClose bool `json:"refuseClose,omitempty"`
	RefuseEdits bool `json:"refuseEdits,omitempty"`
	// IgnoreAssignees leaves its assignees as they are when one is added, with no error, as GitHub does for a login that
	// can't be assigned in the repo.
	IgnoreAssignees bool `json:"ignoreAssignees,omitempty"`
	// Status is its status's name; empty is Backlog, or Done once closed.
	Status   string    `json:"status,omitempty"`
	Comments []Comment `json:"comments,omitempty"` // posted with gh issue comment, kept until deleted

	pr bool // an open pull request, listed among the issues by the REST issues list
}

// Comment is a comment posted on an issue.
type Comment struct {
	ID   int    `json:"id"`
	Body string `json:"body"`
	// Association is its author's author_association; empty is OWNER, as those code-factory posts are the operator's.
	Association string    `json:"association,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// World is everything the fake serves, by repo (owner/name): its issues, or the error every call about it fails with.
// Me is the signed-in login (gh api user).
type World struct {
	Issues   map[string][]Issue `json:"issues"`
	Failures map[string]string  `json:"failures"`
	Pulls    map[string][]PR    `json:"pulls"`
	// PRFailures makes every gh pr call about a repo, and every query for its pull requests, fail with this message.
	PRFailures map[string]string `json:"prFailures"`
	Me         string            `json:"me"`
	// MyTeams are the teams Me is in. TeamsError makes teams unreadable to the sign-in: a team's review request answers
	// null with this error beside it, and the search for the pull requests Me's teams are asked to review fails with it.
	MyTeams    []string `json:"myTeams"`
	TeamsError string   `json:"teamsError"`
	// Labels are each repo's labels; a repo with no entry has every label (and gh label create says it exists).
	Labels map[string][]string `json:"labels"`
	// GraphQLErrors makes the sub-issue query about a repo answer with this error in its errors field (and no data),
	// as GitHub does for a field the token or the GitHub version doesn't offer; gh prints the answer, says the
	// error on stderr and exits 1, as the real one does.
	GraphQLErrors map[string]string `json:"graphqlErrors"`
	// StatusFailures makes every query about a repo's issue statuses fail with this message, as on a GitHub without them.
	StatusFailures map[string]string `json:"statusFailures,omitempty"`
	// Clones are the folders gh repo clone clones each repo from, by repo name (a worker's checkout, ADR 0007).
	Clones map[string]string `json:"clones"`
	// SignInRefused makes GitHub refuse gh's sign-in on the Mac, as one revoked since.
	SignInRefused bool `json:"signInRefused,omitempty"`
	// WorkerSignedOut leaves gh on the fake worker signed out: it works there only with a token (signIn).
	WorkerSignedOut bool `json:"workerSignedOut,omitempty"`
	// WorkerExpired leaves gh on the fake worker with a sign-in GitHub no longer takes.
	WorkerExpired bool `json:"workerExpired,omitempty"`
	// WorkerLogin is who gh auth login signed gh on the fake worker in as; empty is Me.
	WorkerLogin string `json:"workerLogin,omitempty"`
	// WorkerTokens are the tokens GitHub takes from gh auth login --with-token, each with its login.
	WorkerTokens map[string]string `json:"workerTokens,omitempty"`
	// Permissions is what the sign-in may do in a repo (GraphQL's viewerPermission), by login then repo: WRITE where none
	// is given, and "" for a repo it can't see.
	Permissions map[string]map[string]string `json:"permissions,omitempty"`
	// RepoNames is the name GitHub gives a repo asked for by another one, and Archived are the repos archived there.
	RepoNames map[string]string `json:"repoNames,omitempty"`
	Archived  []string          `json:"archived,omitempty"`
	// MyRepos are the repos the sign-in has access to, and MyReposError what listing them fails with.
	MyRepos      []MyRepo `json:"myRepos,omitempty"`
	MyReposError string   `json:"myReposError,omitempty"`
	// DelayMs makes every call wait this many milliseconds before it answers, as a slow GitHub does.
	DelayMs int `json:"delayMs"`
	// MacToken is the token gh on the Mac is signed in with, and the only one GitHub takes over HTTP; empty is DefaultToken.
	MacToken string `json:"macToken,omitempty"`
	// MacSignedOut leaves gh on the Mac signed out.
	MacSignedOut bool `json:"macSignedOut,omitempty"`

	// Limit is GitHub's rate limit, which refuses reads over HTTP; nil: none.
	Limit *RateLimit `json:"limit,omitempty"`

	out io.Writer // where an answer goes: gh's stdout, or the HTTP answer
}

// RateLimit is how GitHub refuses the reads whose gh arguments, joined with spaces, have On in them ("": every one).
type RateLimit struct {
	Status  int               `json:"status"` // 0: 403
	Headers map[string]string `json:"headers,omitempty"`
	On      string            `json:"on,omitempty"`
}

// RateLimitSays starts what GitHub says to a read that RateLimit refuses.
const RateLimitSays = "You have exceeded a secondary rate limit"

// PR is one pull request as the fake keeps it.
type PR struct {
	Number int    `json:"number"`
	Head   string `json:"headRefName"`
	State  string `json:"state"` // OPEN, MERGED or CLOSED
	URL    string `json:"url"`
	// CrossRepository: its head is in another repository (a fork).
	CrossRepository bool     `json:"isCrossRepository"`
	BranchGone      bool     `json:"branchGone,omitempty"` // its branch was deleted since
	Commits         []string `json:"commits,omitempty"`    // the commits it has, oldest first
	Title           string   `json:"title,omitempty"`
	Author          string   `json:"author,omitempty"` // its login; none for a deleted account
	Bot             bool     `json:"bot,omitempty"`    // the author is a bot
	Draft           bool     `json:"draft,omitempty"`
	// Checks is its head commit's checks rollup and Review its review decision, as GraphQL names them (SUCCESS,
	// CHANGES_REQUESTED); empty is none.
	Checks string `json:"checks,omitempty"`
	Review string `json:"review,omitempty"`
	// Assignees are the logins it is assigned to, and Reviewers and ReviewerTeams the logins and the teams its review is
	// requested from.
	Assignees     []string `json:"assignees,omitempty"`
	Reviewers     []string `json:"reviewers,omitempty"`
	ReviewerTeams []string `json:"reviewerTeams,omitempty"`
	// Closes are the issues it closes, and MergedAt is when it merged.
	Closes   []int     `json:"closes,omitempty"`
	MergedAt time.Time `json:"mergedAt,omitzero"`
}

// Main is the fake gh.
func Main() {
	defer func() {
		if p := recover(); p != nil {
			msg, ok := p.(failure)
			if !ok {
				panic(p)
			}
			exit(string(msg))
		}
	}()
	dir := os.Getenv("FAKE_GH_DIR")
	if dir == "" {
		fail("FAKE_GH_DIR isn't set")
	}
	args := os.Args[1:]
	record(dir, "calls.jsonl", args)
	record(dir, "runs.jsonl", args)
	waitWhileHeld(dir, "hold")
	w := readWorld(dir)
	time.Sleep(time.Duration(w.DelayMs) * time.Millisecond)
	if len(args) >= 2 && args[0] == "auth" && args[1] == "login" { // before signIn: it is for a gh that isn't
		authLogin(dir, w, args[2:])
		return
	}
	if slices.Equal(args, []string{"config", "get", "http_unix_socket"}) { // before signIn, as it needs none: it isn't set
		return
	}
	me := signIn(dir, w, args)
	if writes(args) {
		lockWorld(dir)
		w = readWorld(dir)
	}
	switch {
	case len(args) >= 2 && args[0] == "auth" && args[1] == "status":
		authStatus(me)
	case len(args) >= 2 && args[0] == "auth" && args[1] == "token":
		authToken(w, args[2:])
	case len(args) >= 2 && args[0] == "auth" && args[1] == "setup-git":
		setupGit(me, args[2:])
	case len(args) >= 2 && args[0] == "config" && args[1] == "set":
		configSet(args[2:])
	case len(args) >= 2 && args[0] == "api" && args[1] == "user" && len(args) > 2:
		userLogin(me, args[2:])
	case len(args) >= 2 && args[0] == "pr" && args[1] == "create":
		prCreate(dir, w, args[2:])
	case len(args) >= 3 && args[0] == "issue" && args[1] == "edit":
		issueEdit(dir, w, args[2], args[3:])
	case len(args) >= 3 && args[0] == "issue" && args[1] == "comment":
		issueComment(dir, w, args[2], args[3:])
	case len(args) >= 3 && args[0] == "issue" && args[1] == "view":
		issueView(w, args[2], args[3:])
	case len(args) >= 3 && args[0] == "issue" && args[1] == "close":
		issueClose(dir, w, args[2], args[3:])
	case len(args) >= 3 && args[0] == "label" && args[1] == "create":
		labelCreate(dir, w, args[2], args[3:])
	case len(args) >= 2 && args[0] == "pr" && args[1] == "list":
		prList(w, args[2:])
	case len(args) >= 4 && args[0] == "repo" && args[1] == "clone":
		holdHalfway(dir, args[3])
		repoClone(w, args[2], args[3], args[4:])
	case len(args) >= 2 && args[0] == "api" && args[1] == "graphql":
		if setsStatus(args) {
			setStatuses(dir, w, args[2:])
			return
		}
		graphql(w, me, args[2:])
	case len(args) >= 2 && args[0] == "api" && slices.Contains(args, "DELETE"):
		deleteComment(dir, w, args[1:])
	case len(args) >= 2 && args[0] == "api" && slices.Contains(args, "POST"):
		addAssignee(dir, w, args[1], args[2:])
	case len(args) >= 2 && args[0] == "api":
		api(w, me, args[1:])
	default:
		fail("fake gh doesn't know: gh " + strings.Join(args, " "))
	}
}

func readWorld(dir string) (w World) {
	w.out = os.Stdout
	if b, err := os.ReadFile(filepath.Join(dir, "issues.json")); err == nil {
		if err := json.Unmarshal(b, &w); err != nil {
			fail("issues.json: " + err.Error())
		}
	}
	return w
}

// writes says whether the call changes the world.
func writes(args []string) bool {
	if len(args) < 2 {
		return false
	}
	switch args[0] {
	case "issue":
		return args[1] != "view"
	case "label", "pr":
		return args[1] == "create"
	case "api":
		return setsStatus(args) || args[1] != "graphql" && (slices.Contains(args, "DELETE") || slices.Contains(args, "POST"))
	}
	return false
}

// lockWorld keeps every other call that writes the world, and the test's own edits (testharness.lockWorld), out until this
// one ends: each reads it, changes it and writes it back whole, so one of two at once would be lost.
func lockWorld(dir string) {
	fd, err := syscall.Open(filepath.Join(dir, "issues.lock"), syscall.O_CREAT|syscall.O_RDWR|syscall.O_CLOEXEC, 0o600)
	if err == nil {
		err = syscall.Flock(fd, syscall.LOCK_EX)
	}
	if err != nil {
		fail("locking the world: " + err.Error())
	}
}

// waitWhileHeld waits for as long as the test holds every gh call ($FAKE_GH_DIR/hold is there, testharness.HoldGh) or
// every clone (hold-clones, testharness.HoldClones), and leaves its process ID in $FAKE_GH_DIR/held, so that the test can see it end.
func waitWhileHeld(dir, file string) {
	if !held(dir, file) {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "held", strconv.Itoa(os.Getpid())), nil, 0o600); err != nil {
		fail(err.Error())
	}
	for held(dir, file) {
		time.Sleep(20 * time.Millisecond)
	}
}

// holdHalfway holds a clone into the folder to, half made, for as long as the test does (testharness.HoldClones).
func holdHalfway(dir, to string) {
	if _, err := os.Stat(filepath.Join(dir, "hold-clones")); err != nil {
		return
	}
	half := filepath.Join(to, ".git", "objects")
	if err := os.MkdirAll(half, 0o700); err != nil {
		fail(err.Error())
	}
	if err := os.WriteFile(filepath.Join(half, "half"), []byte("half"), 0o600); err != nil {
		fail(err.Error())
	}
	waitWhileHeld(dir, "hold-clones")
	if err := os.RemoveAll(to); err != nil {
		fail(err.Error())
	}
}

// repoClone answers gh repo clone REPO DIR [-- git flags]: a git clone of the repo's folder in Clones. Given REPO as its
// address on GitHub, as the Mac gives it, it clones that address, which the harness's global git config leads to that
// folder, so the clone's origin is the address, as with the real gh.
func repoClone(w World, repo, dir string, rest []string) {
	repo, byAddress := strings.CutPrefix(repo, "https://github.com/")
	src, ok := w.Clones[repo]
	if byAddress {
		src = "https://github.com/" + repo + ".git"
	}
	if !ok {
		fail("GraphQL: Could not resolve to a Repository with the name '" + repo + "'.")
	}
	args := []string{"clone"}
	if len(rest) > 0 && rest[0] == "--" {
		args = append(args, rest[1:]...)
	}
	cmd := exec.Command("git", append(args, src, dir)...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		fail("git clone: " + err.Error())
	}
}

var labelPath = regexp.MustCompile(`^repos/([^/]+/[^/]+)/labels/([^/?]+)$`)

// label answers gh api repos/R/labels/NAME: the label, or a 404 as gh prints it when the repo hasn't got it. A repo
// with no labels of its own in the world has every label.
func label(w World, m []string) {
	repo := m[1]
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	name, err := url.PathUnescape(m[2])
	if err != nil {
		fail("bad label name " + m[2])
	}
	if have, ok := w.Labels[repo]; ok && !slices.Contains(have, name) {
		fail("gh: Not Found (HTTP 404)")
	}
	_ = json.NewEncoder(w.out).Encode(map[string]string{"name": name})
}

var contentsPath = regexp.MustCompile(`^repos/([^/]+/[^/]+)/contents/([^?]+)$`)

// contents answers gh api repos/R/contents/PATH from the branch checked out in the repo's folder in Clones, its default
// one: a file, a folder's list, or a 404 for what isn't there.
func contents(w World, repo, path string) {
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	show := func(what string) []byte {
		src, ok := w.Clones[repo]
		if !ok {
			fail("gh: Not Found (HTTP 404)")
		}
		out, err := exec.Command("git", "-C", src, "cat-file", what, "HEAD:"+path).Output()
		if err != nil {
			fail("gh: Not Found (HTTP 404)")
		}
		return out
	}
	var out any = []map[string]string{{"type": "file", "name": "a file of the folder"}}
	if strings.TrimSpace(string(show("-t"))) == "blob" {
		out = map[string]any{"type": "file", "path": path, "encoding": "base64", "content": show("blob")}
	}
	_ = json.NewEncoder(w.out).Encode(out)
}

// labelCreate adds a label to a repo with labels of its own in the world; one it has already (or any, for a repo with every label)
// fails as gh does.
func labelCreate(dir string, w World, name string, args []string) {
	f := flags(args, "--repo", "--color", "--description")
	repo := one(f, "--repo")
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	have, ok := w.Labels[repo]
	if !ok || slices.Contains(have, name) {
		fail(fmt.Sprintf("label with name \"%s\" already exists; use `--force` to update its color and description", name))
	}
	w.Labels[repo] = append(have, name)
	save(dir, w)
	fmt.Printf("✓ Label %q created in %s\n", name, repo)
}

// flags reads --flag value and --flag=value pairs; any flag not in known fails the call.
func flags(args []string, known ...string) map[string][]string {
	m := map[string][]string{}
	for i := 0; i < len(args); i++ {
		flag, val, hasVal := strings.Cut(args[i], "=")
		if !hasVal && i+1 < len(args) {
			val = args[i+1]
			i++
		}
		if !slices.Contains(known, flag) {
			fail("fake gh doesn't know " + flag)
		}
		m[flag] = append(m[flag], val)
	}
	return m
}

// issueEdit adds and removes labels, and keeps the change: the next issue list sees it.
func issueEdit(dir string, w World, number string, args []string) {
	f := flags(args, "--repo", "--add-label", "--remove-label")
	repo := one(f, "--repo")
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	n, _ := strconv.Atoi(number)
	i := slices.IndexFunc(w.Issues[repo], func(is Issue) bool { return is.Number == n })
	if i < 0 {
		fail(fmt.Sprintf("GraphQL: Could not resolve to an issue or pull request with the number of %d.", n))
	}
	is := &w.Issues[repo][i]
	if is.RefuseEdits {
		fail("GraphQL: You can't edit this issue right now.")
	}
	for _, v := range f["--add-label"] {
		for _, l := range strings.Split(v, ",") {
			if !slices.Contains(is.Labels, l) {
				is.Labels = append(is.Labels, l)
			}
		}
	}
	for _, v := range f["--remove-label"] {
		for _, l := range strings.Split(v, ",") {
			is.Labels = slices.DeleteFunc(is.Labels, func(x string) bool { return x == l })
		}
	}
	save(dir, w)
	fmt.Printf("https://github.com/%s/issues/%d\n", repo, n)
}

// findIssue is the index of repo's issue number; the call fails when the repo's do, or there is none.
func findIssue(w World, repo, number string) int {
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	i := slices.IndexFunc(w.Issues[repo], func(is Issue) bool { return strconv.Itoa(is.Number) == number })
	if i < 0 {
		fail("GraphQL: Could not resolve to an issue or pull request with the number of " + number + ".")
	}
	return i
}

var assigneesPath = regexp.MustCompile(`^repos/([^/]+/[^/]+)/issues/(\d+)/assignees$`)

// addAssignee answers gh api repos/R/issues/N/assignees --method POST -f assignees[]=LOGIN with the issue as it is
// then, as GitHub does, and keeps the change.
func addAssignee(dir string, w World, path string, args []string) {
	m := assigneesPath.FindStringSubmatch(path)
	if m == nil {
		fail("fake gh doesn't know: gh api --method POST " + path)
	}
	f := flags(args, "--method", "-f")
	login, ok := strings.CutPrefix(one(f, "-f"), "assignees[]=")
	if !ok || login == "" {
		fail("fake gh adds an assignee only with -f assignees[]=LOGIN")
	}
	is := &w.Issues[m[1]][findIssue(w, m[1], m[2])]
	if is.RefuseEdits {
		fail("gh: Must have push access to repository (HTTP 403)")
	}
	if !is.IgnoreAssignees && !slices.Contains(is.Assignees, login) {
		is.Assignees = append(is.Assignees, login)
		save(dir, w)
	}
	_ = json.NewEncoder(w.out).Encode(map[string]any{"number": is.Number, "assignees": logins(is.Assignees)})
}

// logins are users as GitHub lists them.
func logins(of []string) []map[string]string {
	out := []map[string]string{}
	for _, l := range of {
		out = append(out, map[string]string{"login": l})
	}
	return out
}

// issueView answers gh issue view N --repo R --json state, state,labels or assignees.
func issueView(w World, number string, args []string) {
	f := flags(args, "--repo", "--json")
	repo := one(f, "--repo")
	is := w.Issues[repo][findIssue(w, repo, number)]
	out := map[string]any{"state": state(is)}
	switch fields := one(f, "--json"); fields {
	case "state":
	case "assignees":
		out = map[string]any{"assignees": logins(is.Assignees)}
	case "state,labels":
		labels := []map[string]string{}
		for _, l := range is.Labels {
			labels = append(labels, map[string]string{"name": l})
		}
		out["labels"] = labels
	default:
		fail("fake gh doesn't serve the issue fields " + fields)
	}
	_ = json.NewEncoder(w.out).Encode(out)
}

// issueClose answers gh issue close N --repo R --reason completed: the issue is closed from then on.
func issueClose(dir string, w World, number string, args []string) {
	f := flags(args, "--repo", "--reason")
	repo := one(f, "--repo")
	if one(f, "--reason") != "completed" {
		fail("fake gh closes an issue only as completed")
	}
	is := &w.Issues[repo][findIssue(w, repo, number)]
	if is.RefuseClose {
		fail("GraphQL: You can't close this issue right now.")
	}
	is.State, is.Status = "CLOSED", "" // GitHub makes it Done
	save(dir, w)
}

// save writes the world back, whole: the next call sees the change.
func save(dir string, w World) {
	b, _ := json.Marshal(w)
	tmp := filepath.Join(dir, "issues.json.fake")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		fail(err.Error())
	}
	if err := os.Rename(tmp, filepath.Join(dir, "issues.json")); err != nil {
		fail(err.Error())
	}
}

// issueComment keeps the comment on the issue, with a new id, and prints its URL as gh does.
func issueComment(dir string, w World, number string, args []string) {
	f := flags(args, "--repo", "--body")
	repo := one(f, "--repo")
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	body := one(f, "--body")
	if body == "" {
		fail("gh issue comment without --body")
	}
	n, _ := strconv.Atoi(number)
	i := slices.IndexFunc(w.Issues[repo], func(is Issue) bool { return is.Number == n })
	if i < 0 {
		fail(fmt.Sprintf("GraphQL: Could not resolve to an issue or pull request with the number of %d.", n))
	}
	if w.Issues[repo][i].RefuseComments {
		fail("GraphQL: You can't comment on this issue right now.")
	}
	id := 1000
	for _, is := range w.Issues[repo] {
		for _, c := range is.Comments {
			id = max(id, c.ID+1)
		}
	}
	w.Issues[repo][i].Comments = append(w.Issues[repo][i].Comments, Comment{ID: id, Body: body, CreatedAt: time.Now()})
	save(dir, w)
	fmt.Printf("https://github.com/%s/issues/%d#issuecomment-%d\n", repo, n, id)
}

var commentPath = regexp.MustCompile(`^repos/([^/]+/[^/]+)/issues/comments/(\d+)$`)

// deleteComment answers `gh api --method DELETE repos/R/issues/comments/ID` (or -X DELETE): the comment goes.
func deleteComment(dir string, w World, args []string) {
	var path string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--method", "-X":
			i++
		default:
			path = args[i]
		}
	}
	m := commentPath.FindStringSubmatch(path)
	if m == nil {
		fail("fake gh doesn't know: gh api DELETE " + path)
	}
	repo := m[1]
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	id, _ := strconv.Atoi(m[2])
	for i := range w.Issues[repo] {
		is := &w.Issues[repo][i]
		if j := slices.IndexFunc(is.Comments, func(c Comment) bool { return c.ID == id }); j >= 0 {
			is.Comments = slices.Delete(is.Comments, j, j+1)
			save(dir, w)
			return
		}
	}
	fail(`{"message":"Not Found","status":"404"}`)
}

func one(f map[string][]string, flag string) string {
	if v := f[flag]; len(v) == 1 {
		return v[0]
	}
	fail("gh: want exactly one " + flag)
	return ""
}

func state(is Issue) string {
	if is.State == "" {
		return "OPEN"
	}
	return is.State
}

var apiIssuePath = regexp.MustCompile(`^repos/([^/]+/[^/]+)/issues/(\d+)/(dependencies/blocked_by|sub_issues)(?:\?per_page=(\d+))?$`)

// api answers the REST calls code-factory makes: the signed-in user, an issue's native blockers and a spec's
// sub-issues, each listed as the REST API does (number, title, state in lower case). Lists come a page at a time
// (30, or ?per_page= up to 100): without --paginate only the first page, with it every page, each as its own JSON
// array one after the other, as gh prints them.
func api(w World, me string, args []string) {
	var path string
	paginate := false
	for _, a := range args {
		switch {
		case a == "--paginate":
			paginate = true
		case strings.HasPrefix(a, "-") || path != "":
			fail("fake gh api doesn't know " + a)
		default:
			path = a
		}
	}
	if path == "/" {
		apiRoot(w)
		return
	}
	if path == "user" {
		if me == "" {
			fail("gh: not signed in")
		}
		_ = json.NewEncoder(w.out).Encode(map[string]string{"login": me})
		return
	}
	if q, ok := strings.CutPrefix(path, "user/repos?"); ok {
		myRepos(w, me, q, paginate)
		return
	}
	if m := labelPath.FindStringSubmatch(path); m != nil {
		label(w, m)
		return
	}
	if m := contentsPath.FindStringSubmatch(path); m != nil {
		contents(w, m[1], m[2])
		return
	}
	if m := issuesPath.FindStringSubmatch(path); m != nil {
		issuesREST(w, m, paginate)
		return
	}
	if m := issueCommentsPath.FindStringSubmatch(path); m != nil {
		issueComments(w, m, paginate)
		return
	}
	m := apiIssuePath.FindStringSubmatch(path)
	if m == nil {
		fail("fake gh doesn't know: gh api " + path)
	}
	repo := m[1]
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	n, _ := strconv.Atoi(m[2])
	i := slices.IndexFunc(w.Issues[repo], func(is Issue) bool { return is.Number == n })
	if i < 0 {
		fail(`{"message":"Not Found","status":"404"}`)
	}
	refs := w.Issues[repo][i].BlockedBy
	if m[3] == "sub_issues" {
		refs = w.Issues[repo][i].SubIssues
	}
	perPage := 30
	if m[4] != "" {
		perPage, _ = strconv.Atoi(m[4])
		perPage = min(max(perPage, 1), 100)
	}
	out := []map[string]any{}
	for _, r := range refs {
		st, title := "open", ""
		if j := slices.IndexFunc(w.Issues[repo], func(is Issue) bool { return is.Number == r }); j >= 0 {
			st, title = strings.ToLower(state(w.Issues[repo][j])), w.Issues[repo][j].Title
		}
		out = append(out, map[string]any{"number": r, "title": title, "state": st, "repository_url": "https://api.github.com/repos/" + repo})
	}
	pages(w, out, perPage, paginate)
}

var issueCommentsPath = regexp.MustCompile(`^repos/([^/]+/[^/]+)/issues/(\d+)/comments\?per_page=(\d+)$`)

// issueComments answers gh api repos/R/issues/N/comments?per_page=P: the issue's comments, oldest first, with times in whole seconds, as the REST API lists them.
func issueComments(w World, m []string, paginate bool) {
	if msg, ok := w.Failures[m[1]]; ok {
		fail(msg)
	}
	n, _ := strconv.Atoi(m[2])
	i := slices.IndexFunc(w.Issues[m[1]], func(is Issue) bool { return is.Number == n })
	if i < 0 {
		fail(`{"message":"Not Found","status":"404"}`)
	}
	perPage, _ := strconv.Atoi(m[3])
	out := []map[string]any{}
	for _, c := range w.Issues[m[1]][i].Comments {
		at := c.CreatedAt.UTC().Truncate(time.Second)
		by := c.Association
		if by == "" {
			by = "OWNER"
		}
		out = append(out, map[string]any{"id": c.ID, "body": c.Body, "author_association": by, "created_at": at.Format(time.RFC3339)})
	}
	pages(w, out, min(max(perPage, 1), 100), paginate)
}

// pages prints a REST list a page at a time: without paginate only the first page, with it every page, each as its
// own JSON array one after the other, as gh prints them.
func pages(w World, out []map[string]any, perPage int, paginate bool) {
	enc := json.NewEncoder(w.out)
	for page := 0; ; page += perPage {
		_ = enc.Encode(out[page:min(page+perPage, len(out))])
		if !paginate || page+perPage >= len(out) {
			return
		}
	}
}

var issuesPath = regexp.MustCompile(`^repos/([^/]+/[^/]+)/issues\?state=open&per_page=(\d+)$`)

// createdAt is when the issue was created, in whole seconds as the REST API gives it.
func createdAt(is Issue) time.Time {
	if is.Created.IsZero() {
		return time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	return is.Created.UTC().Truncate(time.Second)
}

// issuesREST answers gh api repos/R/issues?state=open&per_page=N: the repo's open issues, newest first, as the REST
// API lists them (labels and assignees as objects), with its open pull requests among them, each marked with a
// pull_request field, as GitHub does. per_page is at most 100.
func issuesREST(w World, m []string, paginate bool) {
	repo := m[1]
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	perPage, _ := strconv.Atoi(m[2])
	perPage = min(max(perPage, 1), 100)
	out := []map[string]any{}
	issues := slices.Clone(w.Issues[repo])
	for _, pr := range w.Pulls[repo] {
		if pr.State == "OPEN" && !slices.ContainsFunc(issues, func(is Issue) bool { return is.Number == pr.Number }) {
			issues = append(issues, Issue{Number: pr.Number, Title: "PR " + pr.Head, State: "OPEN", pr: true})
		}
	}
	sort.Slice(issues, func(a, b int) bool { return issues[a].Number > issues[b].Number })
	for _, is := range issues {
		if state(is) != "OPEN" {
			continue
		}
		labels := []map[string]string{}
		for _, l := range is.Labels {
			labels = append(labels, map[string]string{"name": l})
		}
		assignees := []map[string]string{}
		for _, a := range is.Assignees {
			assignees = append(assignees, map[string]string{"login": a})
		}
		var user any // null for a deleted account
		if is.Author != "" {
			user = map[string]string{"login": is.Author}
		}
		var body any
		if is.Body != "" {
			body = is.Body
		}
		item := map[string]any{"number": is.Number, "title": is.Title, "state": "open", "labels": labels,
			"user": user, "assignees": assignees, "body": body, "comments": len(is.Comments), "created_at": createdAt(is)}
		if is.pr {
			item["pull_request"] = map[string]string{"url": fmt.Sprintf("https://api.github.com/repos/%s/pulls/%d", repo, is.Number)}
		}
		out = append(out, item)
	}
	pages(w, out, perPage, paginate)
}

// graphql answers the GraphQL queries code-factory makes: a repo's open pull requests (openPulls), those whose review is
// requested from Me (reviewSearch), those from a branch (branchPulls), its issues' statuses (issueStatuses), one pull request (onePull), and its open issues, each with its sub-issue summary (total, and closed as completed) and its parent, all on one page. The variables come as -F owner=O -F name=N, or with -f.
func graphql(w World, me string, args []string) {
	f := flags(slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--paginate" }), "-f", "-F", "--hostname")
	vars := map[string]string{}
	for _, kv := range f["-F"] {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	for _, kv := range f["-f"] {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	query := vars["query"]
	if strings.Contains(query, "isArchived") {
		repoDetails(w, me, vars["owner"]+"/"+vars["name"])
		return
	}
	if strings.Contains(query, "planningStatuses") {
		issueStatuses(w, vars["owner"]+"/"+vars["name"], query)
		return
	}
	if strings.Contains(query, "viewerPermission") {
		permissions(w, me, query)
		return
	}
	if strings.Contains(query, "headRefName: $branch") {
		branchPulls(w, vars["owner"]+"/"+vars["name"], query, vars["branch"], vars["endCursor"])
		return
	}
	if strings.Contains(query, "pullRequests(") {
		openPulls(w, vars["owner"]+"/"+vars["name"], query, vars["endCursor"], slices.Contains(args, "--paginate"))
		return
	}
	if strings.Contains(query, "search(") {
		reviewSearch(w, vars["search"])
		return
	}
	if strings.Contains(query, "pullRequest(number: $number)") {
		onePull(w, vars["owner"]+"/"+vars["name"], vars["number"])
		return
	}
	if !strings.Contains(query, "subIssuesSummary") || !strings.Contains(query, "parent") {
		fail("fake gh doesn't know the GraphQL query " + query)
	}
	repo := vars["owner"] + "/" + vars["name"]
	if msg, ok := w.Failures[repo]; ok {
		fail(msg)
	}
	if msg, ok := w.GraphQLErrors[repo]; ok {
		_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"repository": nil},
			"errors": []map[string]any{{"type": "UNDEFINED", "message": msg}}})
		fail("gh: " + msg)
	}
	issues := w.Issues[repo]
	find := func(n int) int { return slices.IndexFunc(issues, func(is Issue) bool { return is.Number == n }) }
	nodes := []map[string]any{}
	for _, is := range issues {
		if state(is) != "OPEN" {
			continue
		}
		completed := 0
		for _, n := range is.SubIssues {
			if j := find(n); j >= 0 && state(issues[j]) == "CLOSED" {
				completed++
			}
		}
		var parent any
		for _, p := range issues {
			if slices.Contains(p.SubIssues, is.Number) {
				parent = map[string]any{"number": p.Number, "repository": map[string]string{"nameWithOwner": repo}}
			}
		}
		nodes = append(nodes, map[string]any{"number": is.Number,
			"subIssuesSummary": map[string]int{"total": len(is.SubIssues), "completed": completed}, "parent": parent})
	}
	_ = json.NewEncoder(w.out).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{
		"issues": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": false, "endCursor": nil}}}}})
}

// authStatus is `gh auth status`, which a worker's readiness check asks: signed in to github.com as Me, or not signed
// in (exit 1) when Me is unset, as gh api user is.
func authStatus(me string) {
	if me == "" {
		fail("You are not logged into any GitHub hosts. To log in, run: gh auth login")
	}
	fmt.Printf("github.com\n  ✓ Logged in to github.com account %s (keyring)\n  - Active account: true\n"+
		"  - Git operations protocol: https\n  - Token: gho_************************************\n", me)
}

func record(dir, file string, args []string) {
	b, _ := json.Marshal(args)
	f, err := os.OpenFile(filepath.Join(dir, file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err.Error())
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// failure is what a call fails with, as gh prints it on stderr.
type failure string

func fail(msg string) { panic(failure(msg)) }

func exit(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	if strings.HasPrefix(msg, "To get started with GitHub CLI") {
		os.Exit(4) // gh's own exit code when nobody is signed in
	}
	os.Exit(1)
}
