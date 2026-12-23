// Package claims adds and removes a job's claim on its queue items: the in-progress label and a comment naming the
// job, so that no other job, repo or hand session takes the same work.
package claims

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Marker is the hidden first line of every claim and release comment. The issue reader
// (plugin/scripts/issue-context.ts, CLAIM_MARKER) leaves a comment that starts with it out of what a session reads, so
// it's never taken for a brief: change it in both, and keep the reader knowing the old one.
const Marker = "<!-- code-factory:claim -->"

// Claim puts in-progress on each issue, then a comment naming the job (and no folder: the repo may be public). When a label or a comment
// can't be added, the claim is taken back: the labels already added come off, the comments already posted are
// deleted, and the error says why.
func Claim(ctx context.Context, r config.Repo, numbers []int, job string) error {
	for i, n := range numbers {
		if err := gh(ctx, "issue", "edit", strconv.Itoa(n), "--repo", r.Name, "--add-label", r.Labels.InProgress); err != nil {
			_ = unlabel(context.WithoutCancel(ctx), r, numbers[:i])
			return err
		}
	}
	body := fmt.Sprintf("%s\nCode Factory claimed this for job `%s`.", Marker, job)
	var posted []string // the comments' URLs
	for _, n := range numbers {
		url, err := ghOut(ctx, "issue", "comment", strconv.Itoa(n), "--repo", r.Name, "--body", body)
		if err != nil {
			ctx := context.WithoutCancel(ctx)
			return errors.Join(err, unlabel(ctx, r, numbers), deleteComments(ctx, r, posted))
		}
		posted = append(posted, url)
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
		errs = append(errs, gh(ctx, "api", "--method", "DELETE", fmt.Sprintf("repos/%s/issues/comments/%s", r.Name, m[1])))
	}
	return errors.Join(errs...)
}

// Release takes in-progress off each issue, with a comment saying why (stopped, failed, merged), and goes on past a
// failure; the first error comes back.
func Release(ctx context.Context, r config.Repo, numbers []int, job, why string) error {
	err := unlabel(ctx, r, numbers)
	body := fmt.Sprintf("%s\nCode Factory released this: job `%s` %s.", Marker, job, why)
	for _, n := range numbers {
		if e := gh(ctx, "issue", "comment", strconv.Itoa(n), "--repo", r.Name, "--body", body); e != nil && err == nil {
			err = e
		}
	}
	return err
}

func unlabel(ctx context.Context, r config.Repo, numbers []int) error {
	var first error
	for _, n := range numbers {
		if err := gh(ctx, "issue", "edit", strconv.Itoa(n), "--repo", r.Name, "--remove-label", r.Labels.InProgress); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func gh(ctx context.Context, args ...string) error {
	_, err := ghOut(ctx, args...)
	return err
}

// ghOut runs gh and returns what it printed; a failure says what gh said on stderr.
func ghOut(ctx context.Context, args ...string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("gh %s %s: %s", args[0], args[1], msg)
	}
	return string(out), nil
}
