// Package claims adds and removes a job's claim on its queue items: the in-progress label and a comment naming the
// job, so that no other job, repo or hand session takes the same work. The issue's status on GitHub follows it, for show
// (status.go). It also assigns an issue being triaged to you.
package claims

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// Marker is the hidden first line of every claim, release and closing comment. The issue reader
// (plugin/scripts/issue-context.ts, CLAIM_MARKER) leaves a comment that starts with it out of what a session reads, so
// it's never taken for a brief: change it in both, and keep the reader knowing the old one.
const Marker = "<!-- code-factory:claim -->"

// Claim puts in-progress on each issue, then a comment naming the job (and no folder: the repo may be public). When a label or a comment
// can't be added, the claim is taken back: the labels already added come off, the comments already posted are
// deleted, and the error says why. It is Left too when a label couldn't be taken back.
// Once claimed, the issues' status is In progress (showClaimed).
func Claim(ctx context.Context, r config.Repo, numbers []int, job string) error {
	for i, n := range numbers {
		if err := gh(ctx, "issue", "edit", strconv.Itoa(n), "--repo", r.Name, "--add-label", r.Labels.InProgress); err != nil {
			return errors.Join(err, takeBack(context.WithoutCancel(ctx), r, numbers[:i]))
		}
	}
	body := fmt.Sprintf("%s\nCode Factory claimed this for job `%s`.", Marker, job)
	var posted []string // the comments' URLs
	for _, n := range numbers {
		url, err := github.Gh(ctx, "issue", "comment", strconv.Itoa(n), "--repo", r.Name, "--body", body)
		if err != nil {
			ctx := context.WithoutCancel(ctx)
			return errors.Join(err, takeBack(ctx, r, numbers), deleteComments(ctx, r, posted))
		}
		posted = append(posted, string(url))
	}
	showClaimed(ctx, r, numbers)
	return nil
}

// Left is a claim that couldn't be taken off whole: in-progress may still be on the issues Numbers, and on no other.
type Left struct {
	Numbers []int
	Err     error
}

func (e Left) Error() string { return e.Err.Error() }
func (e Left) Unwrap() error { return e.Err }

// StillOn is the issues that err, from Claim or Release, says in-progress may still be on.
func StillOn(err error) []int {
	var left Left
	errors.As(err, &left)
	return left.Numbers
}

// takeBack takes in-progress off the issues a claim that failed had put it on; Left when it can't.
func takeBack(ctx context.Context, r config.Repo, numbers []int) error {
	left, err := unlabel(ctx, r, numbers)
	showReleased(ctx, r, without(numbers, left))
	if err != nil {
		return Left{left, fmt.Errorf("its claim may still be on: %w", err)}
	}
	return nil
}

var commentURL = regexp.MustCompile(`#issuecomment-(\d+)\s*$`)

// deleteComments deletes the comments at these URLs (as gh issue comment prints them).
func deleteComments(ctx context.Context, r config.Repo, urls []string) error {
	var errs []error
	for _, u := range urls {
		m := commentURL.FindStringSubmatch(u)
		if m == nil {
			errs = append(errs, fmt.Errorf("can't delete the comment %q: no comment id in it", strings.TrimSpace(u)))
			continue
		}
		errs = append(errs, gh(ctx, "api", fmt.Sprintf("repos/%s/issues/comments/%s", r.Name, m[1]), "--method", "DELETE"))
	}
	return errors.Join(errs...)
}

// Release takes in-progress off each issue, with a comment saying why (stopped, failed, merged), and goes on past a
// failure; the error names each issue GitHub refused, with the first thing it said of it. It is Left when a label stayed.
// An open issue whose label came off goes back to the status Todo (showReleased).
func Release(ctx context.Context, r config.Repo, numbers []int, job, why string) error {
	refused := make([]error, len(numbers))
	var on []int
	for i, n := range numbers {
		var left []int
		left, refused[i] = unlabel(ctx, r, []int{n})
		on = append(on, left...)
	}
	body := releaseBody(job, why)
	for i, n := range numbers {
		if err := gh(ctx, "issue", "comment", strconv.Itoa(n), "--repo", r.Name, "--body", body); refused[i] == nil {
			refused[i] = err
		}
		if refused[i] != nil {
			refused[i] = fmt.Errorf("#%d: %w", n, refused[i])
		}
	}
	showReleased(ctx, r, without(numbers, on))
	err := errors.Join(refused...)
	if len(on) > 0 {
		return Left{on, err}
	}
	return err
}

func releaseBody(job, why string) string {
	return fmt.Sprintf("%s\nCode Factory released this: job `%s` %s.", Marker, job, why)
}

// ReleaseEach is Release that can be tried again: an issue's comment is posted only once its label is off, and done is
// called with each issue whose claim is wholly off, so the caller leaves it out next time. It goes on past a failure.
func ReleaseEach(ctx context.Context, r config.Repo, numbers []int, job, why string, done func(number int)) error {
	var errs []error
	for _, n := range numbers {
		_, err := unlabel(ctx, r, []int{n})
		if err == nil {
			showReleased(ctx, r, []int{n}) // before done, after which this issue isn't tried again
			err = gh(ctx, "issue", "comment", strconv.Itoa(n), "--repo", r.Name, "--body", releaseBody(job, why))
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		done(n)
	}
	return errors.Join(errs...)
}

// Issue is what Look saw of an issue.
type Issue struct {
	Closed  bool
	Claimed bool // it has the repo's in-progress label, whoever put it there
}

// Look reads issue number from GitHub now.
func Look(ctx context.Context, r config.Repo, number int) (Issue, error) {
	out, err := github.Gh(ctx, "issue", "view", strconv.Itoa(number), "--repo", r.Name, "--json", "state,labels")
	if err != nil {
		return Issue{}, err
	}
	var is struct {
		State  string `json:"state"`
		Labels []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := json.Unmarshal(out, &is); err != nil {
		return Issue{}, fmt.Errorf("gh issue view: %w", err)
	}
	got := Issue{Closed: is.State == "CLOSED"}
	for _, l := range is.Labels {
		got.Claimed = got.Claimed || strings.EqualFold(l.Name, r.Labels.InProgress)
	}
	return got, nil
}

// noMentions is a session's words with no @name GitHub would notify: a zero-width space follows each @.
func noMentions(s string) string { return strings.ReplaceAll(s, "@", "@\u200b") }

// CloseBuilt closes an issue job found already built, as completed, after a comment that gives its reason. An issue
// closed already is left as it is. commented says an earlier try posted the comment; posted is called once this one has.
func CloseBuilt(ctx context.Context, r config.Repo, number int, job, why string, commented bool, posted func()) error {
	n := strconv.Itoa(number)
	out, err := github.Gh(ctx, "issue", "view", n, "--repo", r.Name, "--json", "state")
	if err != nil {
		return err
	}
	var is struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(out, &is); err != nil {
		return fmt.Errorf("gh issue view: %w", err)
	}
	if is.State == "CLOSED" {
		return nil
	}
	if !commented {
		body := fmt.Sprintf("%s\nCode Factory closed this: job `%s` found it already built. %s", Marker, job, noMentions(why))
		if err := gh(ctx, "issue", "comment", n, "--repo", r.Name, "--body", body); err != nil {
			return err
		}
		posted()
	}
	return gh(ctx, "issue", "close", n, "--repo", r.Name, "--reason", "completed")
}

// AssignIfNobodys assigns issue number, when it has no assignee, to the login gh is signed in as here, as login gives it:
// the one the queue compares assignees with (github.Login). An assignee it has is left as it is, with nothing written.
// GitHub ignores a login that can't be assigned in the repo and answers as if all went well, so only its answer naming the
// login counts.
func AssignIfNobodys(ctx context.Context, r config.Repo, number int, login func(context.Context) (string, error)) error {
	type user struct {
		Login string `json:"login"`
	}
	type issue struct {
		Assignees []user `json:"assignees"`
	}
	read := func(v any, args ...string) error {
		out, err := github.Gh(ctx, args...)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(out, v); err != nil {
			return fmt.Errorf("gh %s %s: %w", args[0], args[1], err)
		}
		return nil
	}
	var now issue
	if err := read(&now, "issue", "view", strconv.Itoa(number), "--repo", r.Name, "--json", "assignees"); err != nil {
		return err
	}
	if len(now.Assignees) > 0 {
		return nil
	}
	me, err := login(ctx)
	if err != nil {
		return err
	}
	// Not gh issue edit, which doesn't say who the issue is assigned to afterwards.
	var after issue
	if err := read(&after, "api", fmt.Sprintf("repos/%s/issues/%d/assignees", r.Name, number), "--method", "POST",
		"-f", "assignees[]="+me); err != nil {
		return err
	}
	if !slices.Contains(after.Assignees, user{me}) {
		return fmt.Errorf("GitHub didn't take %s as an assignee", me)
	}
	return nil
}

// unlabel takes in-progress off numbers, going on past a failure: left are those GitHub refused, first what it said of
// the first.
func unlabel(ctx context.Context, r config.Repo, numbers []int) (left []int, first error) {
	for _, n := range numbers {
		if err := gh(ctx, "issue", "edit", strconv.Itoa(n), "--repo", r.Name, "--remove-label", r.Labels.InProgress); err != nil {
			left = append(left, n)
			first = cmp.Or(first, err)
		}
	}
	return left, first
}

// without is numbers but for those in left.
func without(numbers, left []int) []int {
	return slices.DeleteFunc(slices.Clone(numbers), func(n int) bool { return slices.Contains(left, n) })
}

func gh(ctx context.Context, args ...string) error {
	_, err := github.Gh(ctx, args...)
	return err
}
