package tracker

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A spec with no tickets yet (/to-spec published it, and /to-tickets hasn't split it) has no sub-issues, so it would
// pass for a plain issue. Its body tells: it has every one of specHeadings, which /to-spec's template always writes.
// The headings are only ever a reason to hold an issue out, never to start one, so it doesn't matter who wrote them.

// specHeadings are the headings a spec's body has, in lower case.
var specHeadings = []string{"user stories", "implementation decisions"}

// noTicketsYet is why a spec with no tickets yet is held out, and how to go on.
const noTicketsYet = "a spec with no tickets yet: split it with /to-tickets"

// unsplit says whether n would be available by itself but for being a spec with no tickets yet: it never had a
// sub-issue (one whose sub-issues are all closed is a plain issue), and its body reads as a spec's.
func (t *tracker) unsplit(n int) bool {
	return t.unfit(n) == "" && t.tree[n].subIssues == 0 && readsAsSpec(t.open[n].Body)
}

// heldUnsplit is n, a spec with no tickets yet, as held out. Start anyway is offered unless it is blocked: its session
// would leave it out for that.
func (t *tracker) heldUnsplit(n int) (Held, error) {
	bs, err := t.blockersOf(n)
	if err != nil {
		return Held{}, err
	}
	h := Held{Number: n, Title: t.open[n].Title, Reason: noTicketsYet, StartAnyway: len(bs) == 0}
	if len(bs) > 0 {
		h.Reason += fmt.Sprintf(". It is also blocked by #%d", bs[0])
	}
	return h, nil
}

var (
	hashHeading = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$`)
	underline   = regexp.MustCompile(`^ {0,3}(?:=+|-+)[ \t]*$`)
	fence       = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")
	comment     = regexp.MustCompile(`^ {0,3}<!--`)
	indented    = regexp.MustCompile(`^(?: {4}| {0,3}\t)`)
)

// readsAsSpec says whether body has every one of specHeadings as a whole Markdown heading, of any level and in any
// case, outside code blocks, quotes and HTML comments (such as an issue template's).
func readsAsSpec(body string) bool {
	found := map[string]bool{}
	head := func(text string) { found[strings.ToLower(strings.Join(strings.Fields(text), " "))] = true }
	open := ""         // the fence of the code block the line is in
	var para []string  // the paragraph so far: an underline right after makes it a heading
	commented := false // the line is in an HTML comment, which runs to the end of the line that closes it
	for line := range strings.Lines(body) {
		line = strings.TrimRight(line, "\r\n")
		if commented || open == "" && comment.MatchString(line) {
			commented, para = !strings.Contains(line, "-->"), nil
			continue
		}
		f := fence.FindStringSubmatch(line)
		if open != "" {
			if f != nil && strings.HasPrefix(f[1], open) && strings.TrimSpace(f[2]) == "" {
				open = ""
			}
			continue
		}
		h := hashHeading.FindStringSubmatch(line)
		switch {
		case f != nil && (f[1][0] == '~' || !strings.Contains(f[2], "`")): // "```x```" on one line is no fence
			open, para = f[1], nil
		case h != nil:
			head(h[1])
			para = nil
		case len(para) > 0 && underline.MatchString(line):
			head(strings.Join(para, " "))
			para = nil
		case strings.TrimSpace(line) == "", len(para) == 0 && indented.MatchString(line):
			para = nil
		default:
			para = append(para, line)
		}
	}
	return !slices.ContainsFunc(specHeadings, func(h string) bool { return !found[h] })
}

// ticketsSettle is how long after its newest open ticket was created a spec settles: /to-tickets creates the tickets
// one at a time, so until then more, and their blockers, may be on the way.
const ticketsSettle = 5 * time.Minute

// Settling says whether the item is a spec whose tickets may still be on the way as of now: Auto leaves it alone until
// they settle, and Start by hand doesn't wait.
func (it Item) Settling(now time.Time) bool {
	return !it.NewestTicket.IsZero() && now.Before(it.NewestTicket.Add(ticketsSettle))
}
