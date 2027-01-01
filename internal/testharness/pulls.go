package testharness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness/fakegithub"
	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
)

// PR is a pull request the fake gh serves.
type PR struct {
	Number int    `json:"number"`
	Head   string `json:"headRefName"` // its branch
	State  string `json:"state"`       // OPEN (the default), MERGED or CLOSED
	URL    string `json:"url,omitempty"`
	// CrossRepository: its head is in another repository (a fork), not in the repo itself.
	CrossRepository bool `json:"isCrossRepository,omitempty"`
	// BranchGone: its branch was deleted since.
	BranchGone bool `json:"branchGone,omitempty"`
	// Commits are the commits it has, oldest first, by ID.
	Commits []string `json:"commits,omitempty"`
	Title   string   `json:"title,omitempty"`
	Author  string   `json:"author,omitempty"` // its login; none for a deleted account
	Bot     bool     `json:"bot,omitempty"`    // the author is a bot
	Draft   bool     `json:"draft,omitempty"`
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

// FailPRs makes every gh pr call about repo, and every query for its pull requests, fail from now on, with msg ("" lets them work again).
func (s *Server) FailPRs(repo, msg string) {
	s.t.Helper()
	s.editWorld("prFailures", func(raw json.RawMessage) any {
		fails := map[string]string{}
		_ = json.Unmarshal(raw, &fails)
		if fails == nil {
			fails = map[string]string{}
		}
		if msg == "" {
			delete(fails, repo)
		} else {
			fails[repo] = msg
		}
		return fails
	})
}

// FailGh makes every gh call about repo fail from now on, with msg on stderr, as Options.GhFailures does from the
// start ("" lets them work again).
func (s *Server) FailGh(repo, msg string) {
	s.t.Helper()
	s.editWorld("failures", func(raw json.RawMessage) any {
		fails := map[string]string{}
		_ = json.Unmarshal(raw, &fails)
		if fails == nil {
			fails = map[string]string{}
		}
		if msg == "" {
			delete(fails, repo)
		} else {
			fails[repo] = msg
		}
		return fails
	})
}

// GitHubRateLimit is how GitHub refuses reads for its rate limit (LimitGitHub).
type GitHubRateLimit = fakegithub.RateLimit

// GitHubRateLimitSays starts what GitHub says to a read it refuses for its rate limit.
const GitHubRateLimitSays = fakegithub.RateLimitSays

// LimitGitHub has GitHub refuse the server's reads for its rate limit from now on, as l says; nil: no more. gh's calls go on
// working.
func (s *Server) LimitGitHub(l *GitHubRateLimit) {
	s.t.Helper()
	s.editWorld("limit", func(json.RawMessage) any { return l })
}

// SetMe changes the login the fake gh is signed in as, as Options.Me sets it from the start; "" makes gh api user fail.
func (s *Server) SetMe(login string) {
	s.t.Helper()
	s.editWorld("me", func(json.RawMessage) any { return login })
}

// RefuseSignIn makes GitHub refuse gh's sign-in on the Mac from now on, whatever the call, or take it again.
func (s *Server) RefuseSignIn(refused bool) {
	s.t.Helper()
	s.editWorld("signInRefused", func(json.RawMessage) any { return refused })
}

// MacToken is the token the fake gh on the Mac is signed in with until SetMacToken changes it.
const MacToken = fakegithub.DefaultToken

// SetMacToken has the fake gh on the Mac signed in with another token from now on: GitHub takes no other.
func (s *Server) SetMacToken(token string) {
	s.t.Helper()
	s.editWorld("macToken", func(json.RawMessage) any { return token })
}

// SignOutGh signs the fake gh on the Mac out, or in again. GitHub goes on taking the token it had.
func (s *Server) SignOutGh(out bool) {
	s.t.Helper()
	s.editWorld("macSignedOut", func(json.RawMessage) any { return out })
}

// SetGhDelay makes every call to GitHub from now on, gh's too, take this long before it answers, as Options.GhDelay does from the start.
func (s *Server) SetGhDelay(d time.Duration) {
	s.t.Helper()
	s.editWorld("delayMs", func(json.RawMessage) any { return d.Milliseconds() })
}

// HoldGh holds every call to GitHub from now on, gh's and over HTTP, which answers only once release is called: what the server does meanwhile, it
// does without GitHub's answer, however slow the machine is. The end of the test releases them too, passed or failed, and
// waits for the held gh processes to be gone.
func (s *Server) HoldGh() (release func()) {
	s.t.Helper()
	return s.holdGh("hold")
}

// HoldClones is HoldGh for gh repo clone alone, held once it has made half of the clone.
func (s *Server) HoldClones() (release func()) {
	s.t.Helper()
	return s.holdGh("hold-clones")
}

// HeldRunning is how many of the gh calls held so far still run.
func (s *Server) HeldRunning() int {
	n := 0
	for _, pid := range s.heldGh() {
		if testwatch.Running(pid) {
			n++
		}
	}
	return n
}

func (s *Server) holdGh(file string) (release func()) {
	s.t.Helper()
	hold := filepath.Join(s.ghDir, file)
	if err := os.MkdirAll(filepath.Join(s.ghDir, "held"), 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(hold, nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
	release = func() {
		s.t.Helper()
		if err := os.Remove(hold); err != nil && !os.IsNotExist(err) {
			s.t.Error(err)
		}
	}
	s.t.Cleanup(func() {
		release()
		for deadline := time.Now().Add(waitLimit); ; time.Sleep(20 * time.Millisecond) {
			left := slices.DeleteFunc(s.heldGh(), func(pid int) bool { return !testwatch.Running(pid) })
			if len(left) == 0 {
				return
			}
			if time.Now().After(deadline) {
				s.t.Errorf("held gh processes still running %v after their release: %v", waitLimit, left)
				return
			}
		}
	})
	return release
}

// heldGh is the process of each call of gh's HoldGh has held so far, the ones released since included.
func (s *Server) heldGh() []int {
	files, _ := os.ReadDir(filepath.Join(s.ghDir, "held"))
	var pids []int
	for _, f := range files {
		if pid, err := strconv.Atoi(f.Name()); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

// lockWorld keeps the fake gh's writes to its world out until unlock, as one landing during an edit here would be lost, or
// lose the edit.
func (s *Server) lockWorld() (unlock func()) {
	s.t.Helper()
	f, err := os.OpenFile(filepath.Join(s.ghDir, "issues.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		s.t.Fatal(err)
	}
	return func() { f.Close() }
}

// editWorld replaces one key of the fake gh's world with what change makes of it, whole (the fake may be reading).
func (s *Server) editWorld(key string, change func(json.RawMessage) any) {
	s.t.Helper()
	defer s.lockWorld()()
	path := filepath.Join(s.ghDir, "issues.json")
	b, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	var w map[string]json.RawMessage
	if err := json.Unmarshal(b, &w); err != nil {
		s.t.Fatal(err)
	}
	if w[key], err = json.Marshal(change(w[key])); err != nil {
		s.t.Fatal(err)
	}
	writeJSON(s.t, path+".new", w)
	if err := os.Rename(path+".new", path); err != nil {
		s.t.Fatal(err)
	}
}

// SetPRs replaces the pull requests the fake gh serves for repo, as GitHub would change them under a running job.
func (s *Server) SetPRs(repo string, prs ...PR) {
	s.t.Helper()
	s.editWorld("pulls", func(raw json.RawMessage) any {
		pulls := map[string][]PR{}
		_ = json.Unmarshal(raw, &pulls)
		if pulls == nil {
			pulls = map[string][]PR{}
		}
		pulls[repo] = prs
		return pulls
	})
}

// CloseIssue closes one of repo's issues in the fake gh, as merging a pull request that fixes it would.
func (s *Server) CloseIssue(repo string, number int) {
	s.t.Helper()
	s.editWorld("issues", func(raw json.RawMessage) any {
		var issues map[string][]Issue
		_ = json.Unmarshal(raw, &issues)
		for i, is := range issues[repo] {
			if is.Number == number {
				issues[repo][i].State, issues[repo][i].Status = "CLOSED", "" // Done
			}
		}
		return issues
	})
}

// SetIssueLabels replaces the labels of one of repo's issues in the fake gh, as triage moving its labels would.
func (s *Server) SetIssueLabels(repo string, number int, labels ...string) {
	s.t.Helper()
	s.editWorld("issues", func(raw json.RawMessage) any {
		var issues map[string][]Issue
		_ = json.Unmarshal(raw, &issues)
		for i, is := range issues[repo] {
			if is.Number == number {
				issues[repo][i].Labels = labels
			}
		}
		return issues
	})
}

// SetSubIssues replaces the sub-issues of one of repo's issues in the fake gh, as splitting it into tickets would.
func (s *Server) SetSubIssues(repo string, number int, subs ...int) {
	s.t.Helper()
	s.editWorld("issues", func(raw json.RawMessage) any {
		var issues map[string][]map[string]any
		if err := json.Unmarshal(raw, &issues); err != nil {
			s.t.Fatal(err)
		}
		for _, is := range issues[repo] {
			if is["number"] == float64(number) {
				is["subIssues"] = subs
			}
		}
		return issues
	})
}

// Pulls are the pull requests the fake gh serves for repo now, those made with gh pr create among them.
func (s *Server) Pulls(repo string) []PR {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.ghDir, "issues.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var w struct {
		Pulls map[string][]PR `json:"pulls"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		s.t.Fatal(err)
	}
	return w.Pulls[repo]
}

// Refuse sets whether the fake gh refuses to close one of repo's issues, and to edit it, from now on; its comments stay.
func (s *Server) Refuse(repo string, number int, closing, edits bool) {
	s.t.Helper()
	s.editWorld("issues", func(raw json.RawMessage) any {
		var issues map[string][]map[string]any
		if err := json.Unmarshal(raw, &issues); err != nil {
			s.t.Fatal(err)
		}
		for _, is := range issues[repo] {
			if is["number"] == float64(number) {
				is["refuseClose"], is["refuseEdits"] = closing, edits
			}
		}
		return issues
	})
}

// SetWorkerLogin changes the login gh on the fake worker is signed in as, which is the Mac's until then.
func (s *Server) SetWorkerLogin(login string) {
	s.t.Helper()
	s.editWorld("workerLogin", func(json.RawMessage) any { return login })
}

// Assignees are the logins one of repo's issues is assigned to in the fake gh now.
func (s *Server) Assignees(repo string, number int) []string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.ghDir, "issues.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var w struct {
		Issues map[string][]Issue `json:"issues"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		s.t.Fatal(err)
	}
	i := slices.IndexFunc(w.Issues[repo], func(is Issue) bool { return is.Number == number })
	if i < 0 {
		s.t.Fatalf("the fake gh has no issue #%d in %s", number, repo)
	}
	return w.Issues[repo][i].Assignees
}

// IssueState is the state the fake gh has for one of repo's issues now: OPEN or CLOSED.
func (s *Server) IssueState(repo string, number int) string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.ghDir, "issues.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var w struct {
		Issues map[string][]Issue `json:"issues"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		s.t.Fatal(err)
	}
	for _, is := range w.Issues[repo] {
		if is.Number == number && is.State != "" {
			return is.State
		}
	}
	return "OPEN"
}
