package tracker

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// groups builds the repo's issue groups from its open issues (oldest first), and says why each issue that would be
// available is held out: a blocker that isn't ready, one left for an earlier group, or a spec with no tickets yet. A group starts from the repo's
// issues per group of the oldest available issues (seeds) and holds at most twice that with their blockers (limit).
func (t *tracker) groups(list []ghIssue) ([]Item, []Held, error) {
	seedsPer := t.repo.GroupSize()
	limit := 2 * seedsPer
	var candidates []int
	var held []Held
	for _, is := range list {
		if t.unsplit(is.Number) {
			h, err := t.heldUnsplit(is.Number)
			if err != nil {
				return nil, nil, err
			}
			held = append(held, h)
			continue
		}
		if t.whyNot(is.Number) != "" {
			continue
		}
		reason, err := t.blockedBecause(is.Number, nil)
		if err != nil {
			return nil, nil, err
		}
		if reason != "" {
			held = append(held, Held{Number: is.Number, Title: is.Title, Reason: reason})
			continue
		}
		candidates = append(candidates, is.Number)
	}

	var items []Item
	grouped := map[int]bool{} // in an earlier group
	waits := map[int]int{}    // issue -> its blocker in an earlier group
	for {
		var group []int
		seeds := 0
		for _, c := range candidates {
			if grouped[c] || slices.Contains(group, c) {
				continue
			}
			if _, ok := waits[c]; ok {
				continue
			}
			chain := t.chain(c)
			// The nearest blocker in an earlier group: the chain runs from the farthest blocker to c.
			if b := lastIndex(chain, func(n int) bool { return grouped[n] }); b >= 0 {
				waits[c] = chain[b]
				continue
			}
			cut := false
			for _, n := range chain {
				if slices.Contains(group, n) {
					continue
				}
				if len(group) == limit {
					cut = true
					break
				}
				group = append(group, n)
			}
			seeds++
			if cut || seeds == seedsPer || len(group) == limit {
				break
			}
		}
		if len(group) == 0 {
			break
		}
		it := Item{Kind: Issues, Stamp: t.stamp(group...), Comments: t.comments(group...)}
		for _, n := range group {
			grouped[n] = true
			it.Issues = append(it.Issues, Issue{Number: n, Title: t.open[n].Title})
		}
		items = append(items, it)
	}
	for _, c := range candidates {
		if b, ok := waits[c]; ok && !grouped[c] {
			held = append(held, Held{Number: c, Title: t.open[c].Title,
				Reason: fmt.Sprintf("waits for #%d, in an earlier group", b)})
		}
	}
	slices.SortFunc(held, func(a, b Held) int { return a.Number - b.Number })
	return items, held, nil
}

// whyNot says why an open issue can't go in a group by itself, or is "".
func (t *tracker) whyNot(n int) string {
	if t.unsplit(n) {
		return "is a spec with no tickets yet"
	}
	return t.unfit(n)
}

// unfit is whyNot, but for a spec with no tickets yet (unsplit).
func (t *tracker) unfit(n int) string {
	is := t.open[n]
	l := t.repo.Labels
	// First, so that what it blocks says what has to happen: a human or waiting issue seldom has the ready label.
	if why := t.aside(n); why != "" {
		return why
	}
	if why := t.places[n].why(); why != "" {
		return why
	}
	switch {
	case !is.has(l.Ready):
		return "isn't labelled " + l.Ready
	}
	return t.unavailable(is)
}

// blockedBecause says why n's blockers keep it out, or is "": every open blocker, and theirs in turn, must be
// available. path is the chain of issues being checked, to find a cycle.
func (t *tracker) blockedBecause(n int, path []int) (string, error) {
	bs, err := t.blockersOf(n)
	if err != nil {
		return "", err
	}
	path = append(path, n)
	for _, b := range bs {
		if slices.Contains(path, b) {
			return fmt.Sprintf("its blockers form a cycle through #%d", b), nil
		}
		if why := t.whyNot(b); why != "" {
			return fmt.Sprintf("blocked by #%d, which %s", b, why), nil
		}
		why, err := t.blockedBecause(b, path)
		if err != nil {
			return "", err
		}
		if why != "" {
			if len(path) == 1 {
				return fmt.Sprintf("blocked by #%d, which is held out: %s", b, why), nil
			}
			return why, nil
		}
	}
	return "", nil
}

// chain is n with its blockers, in dependency order: every issue after the ones blocking it, older blockers first.
// blockedBecause has read every blocker already and found no cycle.
func (t *tracker) chain(n int) []int {
	var out []int
	var visit func(int)
	visit = func(i int) {
		if slices.Contains(out, i) {
			return
		}
		for _, b := range t.blockers[i] {
			visit(b)
		}
		out = append(out, i)
	}
	visit(n)
	return out
}

// readBlockers reads the blockers of ns, side by side (readsAtOnce at a time): every open issue that could go in a
// group by itself (every issue blockedBecause looks at the blockers of, since it goes no further than a blocker that
// couldn't), and every ready ticket of a spec that could be picked but the human and waiting ones (every one buildable
// looks at the blockers of).
func (t *tracker) readBlockers(ns []int) error {
	bss := make([][]int, len(ns))
	if err := fanOut(t.ctx, len(ns), func(ctx context.Context, i int) error {
		var err error
		bss[i], err = t.readBlockersOf(ctx, ns[i])
		return err
	}); err != nil {
		return err
	}
	for i, n := range ns {
		t.blockers[n] = bss[i]
	}
	return nil
}

// aCycle ends buildable's reason for a ticket whose blockers form a cycle.
const aCycle = ", and their blockers form a cycle"

// outsideTheSpec ends buildable's reason for a ticket that waits, directly or through other tickets, on an open
// blocker outside the spec.
const outsideTheSpec = ", outside the spec"

// noneBuildable says why none of ready (a spec's ready tickets, oldest first) can start, naming the first's reason,
// or is "" when one can. tickets are all the spec's open tickets. outside says whether one of them waits on a blocker
// outside the spec, so that blocker closing could let it start.
func (t *tracker) noneBuildable(tickets, ready []int) (why string, outside bool) {
	seen := map[int]string{}
	for _, n := range ready {
		w := t.buildable(n, tickets, nil, seen)
		if w == "" {
			return "", false
		}
		if why == "" {
			why = fmt.Sprintf("#%d %s", n, w)
		}
		outside = outside || strings.HasSuffix(w, outsideTheSpec)
	}
	return why, outside
}

// buildable says why the spec ticket n can't start, by implement-spec's rule, or is "" when it can: it has the ready
// label and is no human or waiting issue, none of its open blockers is outside the spec (tickets), and each inside it can start itself. path is the
// chain of tickets being checked, to find a cycle; seen is the answers so far, so a web of tickets blocking each other
// is walked once (a ticket that meets a cycle is in one, or waits on one, whatever path reached it). readBlockers has
// read the blockers of every ready ticket that is no human or waiting issue.
func (t *tracker) buildable(n int, tickets, path []int, seen map[int]string) string {
	if why, ok := seen[n]; ok {
		return why
	}
	why := t.buildableNow(n, tickets, path, seen)
	seen[n] = why
	return why
}

func (t *tracker) buildableNow(n int, tickets, path []int, seen map[int]string) string {
	if why := t.aside(n); why != "" {
		return why
	}
	if l := t.repo.Labels.Ready; !t.open[n].has(l) {
		return "isn't labelled " + l
	}
	path = append(path, n)
	for _, b := range t.blockers[n] {
		switch {
		case !slices.Contains(tickets, b):
			if why := t.aside(b); why != "" {
				return fmt.Sprintf("is blocked by #%d, which %s%s", b, why, outsideTheSpec)
			}
			return fmt.Sprintf("is blocked by #%d%s", b, outsideTheSpec)
		case slices.Contains(path, b):
			return fmt.Sprintf("is blocked by #%d%s", b, aCycle)
		}
		if why := t.buildable(b, tickets, path, seen); why != "" {
			if strings.HasSuffix(why, aCycle) {
				return fmt.Sprintf("is blocked by #%d%s", b, aCycle)
			}
			return fmt.Sprintf("is blocked by #%d, which %s", b, why)
		}
	}
	return ""
}

// blockersOf is n's open blockers, oldest first, as readBlockers read them (or read now).
func (t *tracker) blockersOf(n int) ([]int, error) {
	if bs, ok := t.blockers[n]; ok {
		return bs, nil
	}
	bs, err := t.readBlockersOf(t.ctx, n)
	if err != nil {
		return nil, err
	}
	t.blockers[n] = bs
	return bs, nil
}

// readBlockersOf reads n's open blockers, oldest first: GitHub's native dependencies and the issues a `Blocked by`
// line in its body names.
func (t *tracker) readBlockersOf(ctx context.Context, n int) ([]int, error) {
	native, err := github.List[apiIssue](ctx, fmt.Sprintf("repos/%s/issues/%d/dependencies/blocked_by", t.repo.Name, n))
	if err != nil {
		return nil, err
	}
	var bs []int
	for _, b := range native {
		bs = append(bs, b.Number)
	}
	bs = append(bs, blockedByLines(t.repo.Name, t.open[n].Body)...)
	bs = slices.DeleteFunc(bs, func(b int) bool {
		_, open := t.open[b]
		return !open || b == n
	})
	slices.Sort(bs)
	bs = slices.Compact(bs)
	return bs, nil
}

var (
	blockedByLine = regexp.MustCompile(`(?im)^[\s>*_-]*blocked by\b(.*)$`)
	issueRef      = regexp.MustCompile(`(?:^|[^\w&])#(\d+)\b|github\.com/([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/issues/(\d+)`)
)

// blockedByLines is the issues of this repo named on the body's `Blocked by` lines (or a link to issue 12).
func blockedByLines(repo, body string) []int {
	var ns []int
	for _, line := range blockedByLine.FindAllStringSubmatch(body, -1) {
		for _, m := range issueRef.FindAllStringSubmatch(line[1], -1) {
			s := m[1]
			if s == "" {
				if m[2] != repo {
					continue
				}
				s = m[3]
			}
			if n, err := strconv.Atoi(s); err == nil {
				ns = append(ns, n)
			}
		}
	}
	return ns
}

func lastIndex(s []int, f func(int) bool) int {
	for i := len(s) - 1; i >= 0; i-- {
		if f(s[i]) {
			return i
		}
	}
	return -1
}
