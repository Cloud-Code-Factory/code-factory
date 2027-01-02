// Package tracker is what GitHub says of a repo: what is in its queue, and why an issue is held out of it.
package tracker

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
)

// Numbers is the spec's number, or the group's issue numbers in dependency order.
func (it Item) Numbers() []int {
	if it.Kind == "spec" {
		return []int{it.Number}
	}
	ns := make([]int, len(it.Issues))
	for i, is := range it.Issues {
		ns[i] = is.Number
	}
	return ns
}

// NoTicketCanStart starts the Reason of a spec held because none of its ready tickets can start: each is a human
// or waiting issue, or waits on an open blocker outside the spec or on a ticket that can't start itself.
const NoTicketCanStart = "no ready ticket can start: "

// Heading is the spec's title, or the title of the group's first issue.
func (it Item) Heading() string {
	if it.Kind != Spec && len(it.Issues) > 0 {
		return it.Issues[0].Title
	}
	return it.Title
}

// Title is the title of the item of kind with numbers, or of the held spec a start by hand starts whole (StartAnyway);
// "" when q has neither.
func (q Queue) Title(kind string, numbers []int) string {
	for _, it := range q.Items {
		if it.Kind == kind && slices.Equal(it.Numbers(), numbers) {
			return it.Heading()
		}
	}
	for _, h := range q.Held {
		if slices.Equal([]int{h.Number}, numbers) {
			return h.Title
		}
	}
	return ""
}

// Queue is a repo's queue: its specs (oldest first), then its issue groups, the issues held out, and the labels it
// is missing.
type Queue struct {
	Items []Item
	Held  []Held
	// MissingLabels are the repo's configured labels that GitHub hasn't got: without its claim label, nothing starts.
	MissingLabels []MissingLabel
	// Triage is its triage queue: every open issue with its triage label, oldest first, whatever other labels it has.
	// None of it is work left, and Auto never starts any of it.
	Triage []ListedIssue
	// Human and Waiting are its human and its waiting issues: every open issue with the label, oldest first, whatever other
	// labels it has and wherever it is among sub-issues; one with both is in Waiting alone (config.Labels.Aside). None of
	// either is work left.
	Human, Waiting []ListedIssue
	// Pulls are its open pull requests, newest first, read on the same pass. None of it is work left, and Auto never
	// starts any of it. PullsErr is why they couldn't be read (Pulls is empty then): it says nothing of the rest of the
	// queue, and a queue that couldn't be read still has its Pulls.
	Pulls    []PullRequest
	PullsErr error
	// Started is when the read began: what it says of GitHub is no older than that.
	Started time.Time
	// ReadAt is when the read that worked ended, as the Cache notes it; zero for a queue that couldn't be read.
	ReadAt time.Time
}

// Known is whether q, which came with err, says what is in the queue: it was read or, while GitHub limits requests, it is the
// last one that was.
func (q Queue) Known(err error) bool { return err == nil || !q.ReadAt.IsZero() }

// ListedIssue is one issue of the triage queue, or a human or waiting issue. Mine: the login gh is signed in as on the Mac opened it or is assigned
// to it; false for every issue when that login isn't known.
type ListedIssue struct {
	Issue
	Mine      bool
	CreatedAt time.Time
}

// Kinds of queue item.
const (
	Spec   = "spec"
	Issues = "issues"
)

type ghIssue struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Labels    []ghLabel `json:"labels"`
	Author    ghUser    `json:"user"` // zero for a deleted account, which GitHub answers as null
	Assignees []ghUser  `json:"assignees"`
	Body      string    `json:"body"`
	Comments  int       `json:"comments"` // how many
	CreatedAt time.Time `json:"created_at"`
	// PullRequest is set on the pull requests the REST issues list includes.
	PullRequest *struct{} `json:"pull_request"`
}

type ghLabel struct {
	Name string `json:"name"`
}

type ghUser struct {
	Login string `json:"login"`
}

func (is ghIssue) has(label string) bool { return slices.Contains(is.Labels, ghLabel{label}) }

// aside is whether it is a human or a waiting issue, as config.Labels.Aside says: no job starts on one. GitHub has one
// label for a name in any case, and nothing warns of one set in another case than GitHub's.
func (is ghIssue) aside(l config.Labels) (role, label string) {
	return l.Aside(func(label string) bool {
		return slices.ContainsFunc(is.Labels, func(on ghLabel) bool { return strings.EqualFold(on.Name, label) })
	})
}

func (is ghIssue) assignedTo(login string) bool { return slices.Contains(is.Assignees, ghUser{login}) }

// isFor says whether login opened it or is assigned to it.
func (is ghIssue) isFor(login string) bool {
	return login != "" && (is.Author.Login == login || is.assignedTo(login))
}

// Read is the repo's queue, with its open pull requests, read side by side: one failing doesn't fail the other, so the
// queue answered with an error still has its Pulls and PullsErr. But GitHub's rate limit on either is on both: the read's error
// is then the github.RateLimit. skipped is as for readQueue.
func Read(ctx context.Context, r config.Repo, skipped []int) (Queue, error) {
	var (
		pulls    []PullRequest
		pullsErr error
		wg       sync.WaitGroup
	)
	wg.Go(func() { pulls, pullsErr = openPulls(ctx, r.Name) })
	q, err := readQueue(ctx, r, skipped)
	wg.Wait()
	q.Pulls, q.PullsErr = pulls, pullsErr
	if err == nil && github.IsRateLimit(pullsErr) {
		err = pullsErr
	}
	return q, err
}

// readQueue is the repo's queue, but its open pull requests. skipped are the numbers the operator skipped (specs and
// issues alike): they stay out.
//
// Its reads run side by side where they don't depend on each other (the per-issue ones in readSlots): the signed-in
// user (when it isn't remembered: github.Login), the issue list, the sub-issue tree and the label checks first, then one
// blocked_by call per issue that could go in a group and per ready ticket of a spec that could be picked. The queue is
// the same as one read call by call would make. The tree (places.go) says which issues are specs: without it the read fails.
func readQueue(ctx context.Context, r config.Repo, skipped []int) (Queue, error) {
	started := time.Now()
	var (
		me                         string
		list                       []ghIssue
		tree                       map[int]treeNode
		missing                    []MissingLabel
		userErr, listErr, labelErr error
	)
	var wg sync.WaitGroup
	wg.Go(func() {
		// Every read waits for it, though most only need it for Mine: a stalled one fails rather than hold Auto up.
		timeout := mineTimeout
		if r.OnlyAssignedToMe {
			timeout = callTimeout
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		me, userErr = github.Login(ctx)
	})
	wg.Go(func() {
		list, listErr = openIssues(ctx, r.Name)
	})
	var treeErr error
	wg.Go(func() { tree, treeErr = subIssueTree(ctx, r.Name) })
	wg.Go(func() { missing, labelErr = MissingLabels(ctx, r) })
	wg.Wait()
	if userErr == nil && r.OnlyAssignedToMe {
		// The reads beside it may have found that gh is signed in as someone else since: it is remembered otherwise.
		me, userErr = github.Login(ctx)
	}
	// Without "only assigned to me" the login only says which listed issues are Mine: none is, until a later read.
	if userErr != nil && (r.OnlyAssignedToMe || github.IsRateLimit(userErr)) {
		return Queue{}, userErr
	}
	if listErr != nil {
		return Queue{}, listErr
	}
	if treeErr != nil {
		// Without the tree nothing says which issues are specs, and a spec's sub-issues would go into issue groups
		// that implement-issues refuses to build.
		return Queue{}, fmt.Errorf("reading the sub-issues, which say which issues are specs: %w", treeErr)
	}
	slices.SortFunc(list, func(a, b ghIssue) int { return a.Number - b.Number })
	// The REST list pages by offset: an issue opened or closed while it pages can shift another onto two pages.
	list = slices.CompactFunc(list, func(a, b ghIssue) bool { return a.Number == b.Number })
	t := &tracker{ctx: ctx, repo: r, skipped: skipped, open: map[int]ghIssue{}, tree: tree, blockers: map[int][]int{}}
	if r.OnlyAssignedToMe {
		t.assignee = me
	}
	for _, is := range list {
		t.open[is.Number] = is
	}
	t.places = Places(t.nodes())
	q := Queue{Started: started}
	for _, is := range list {
		listed := ListedIssue{Issue{Number: is.Number, Title: is.Title}, is.isFor(me), is.CreatedAt}
		if is.has(r.Labels.Triage) {
			q.Triage = append(q.Triage, listed)
		}
		switch role, _ := is.aside(r.Labels); role {
		case config.AsideHuman:
			q.Human = append(q.Human, listed)
		case config.AsideWaiting:
			q.Waiting = append(q.Waiting, listed)
		}
	}
	tickets := map[int][]int{} // each spec's open sub-issues, oldest first
	for _, is := range list {
		if p := t.places[is.Number]; p.Kind == PlaceBelowSpec {
			tickets[p.Of] = append(tickets[p.Of], is.Number)
		}
	}
	// The specs that could be picked, whether or not they have the ready label themselves, with their ready tickets, and
	// the blockers to read: every ready ticket of theirs that isn't a human or waiting issue (buildable says why), and every issue that could go in a group
	// by itself (blockedBecause), all side by side. A spec still in the triage queue stays there.
	var specs []ghIssue
	ready := map[int][]int{} // each of specs' ready tickets, oldest first
	var toRead []int
	for _, is := range list {
		if t.whyNot(is.Number) == "" || t.unsplit(is.Number) {
			toRead = append(toRead, is.Number)
		}
		if t.places[is.Number].Kind != PlaceSpec || is.has(r.Labels.Triage) || t.unavailable(is) != "" {
			continue
		}
		specs = append(specs, is)
		for _, n := range tickets[is.Number] {
			if t.open[n].has(r.Labels.Ready) {
				ready[is.Number] = append(ready[is.Number], n)
				if t.aside(n) == "" {
					toRead = append(toRead, n)
				}
			}
		}
	}
	slices.Sort(toRead)
	if err := t.readBlockers(slices.Compact(toRead)); err != nil {
		return Queue{}, err
	}
	var heldSpecs []Held
	for _, is := range specs {
		// Its job builds only the tickets that can start (implement-spec): with none, it would have nothing to build.
		if len(ready[is.Number]) == 0 {
			// Without the ready label either, nothing says the spec is meant to be worked on yet: it isn't listed.
			if is.has(r.Labels.Ready) {
				heldSpecs = append(heldSpecs, Held{Number: is.Number, Title: is.Title,
					Reason: "has no ticket labelled " + r.Labels.Ready})
			}
			continue
		}
		if why, outside := t.noneBuildable(tickets[is.Number], ready[is.Number]); why != "" {
			heldSpecs = append(heldSpecs, Held{Number: is.Number, Title: is.Title, Reason: NoTicketCanStart + why,
				WaitsOutside: outside})
			continue
		}
		all := append([]int{is.Number}, tickets[is.Number]...)
		var newest time.Time
		for _, n := range tickets[is.Number] {
			if at := t.open[n].CreatedAt; at.After(newest) {
				newest = at
			}
		}
		q.Items = append(q.Items, Item{Kind: Spec, Number: is.Number, Title: is.Title,
			Stamp: t.stamp(all...), Comments: t.comments(all...), NewestTicket: newest})
	}
	groups, held, err := t.groups(list)
	if err != nil {
		return Queue{}, err
	}
	q.Items = append(q.Items, groups...)
	q.Held = append(heldSpecs, held...)
	if labelErr != nil {
		return Queue{}, labelErr
	}
	q.MissingLabels = missing
	return q, nil
}

// openIssues is every open issue of the repo (pull requests left out), however many there are.
func openIssues(ctx context.Context, repo string) ([]ghIssue, error) {
	list, err := github.List[ghIssue](ctx, "repos/"+repo+"/issues?state=open")
	return slices.DeleteFunc(list, func(is ghIssue) bool { return is.PullRequest != nil }), err
}

// mineTimeout is the longest a read waits for gh's login when it can do without: only Mine needs it.
const mineTimeout = 15 * time.Second

// readsAtOnce is how many of the per-issue calls run at a time, across every Read under way (several repos read
// at once share them), so as not to meet GitHub's secondary rate limits.
const readsAtOnce = 8

// readSlots are the readsAtOnce slots fanOut's calls take.
var readSlots = make(chan struct{}, readsAtOnce)

// callTimeout is the longest one of fanOut's calls may hold its slot: a call stuck on a stalled network fails
// rather than hold up every other read.
const callTimeout = 2 * time.Minute

// fanOut runs f for 0..n-1, each in one of the readSlots. The first to fail cancels the rest, and its error is the
// answer. f never calls fanOut, so a slot is never held while waiting for another.
func fanOut(ctx context.Context, n int, f func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu    sync.Mutex
		first error
		wg    sync.WaitGroup
	)
	for i := range n {
		took := false
		select {
		case readSlots <- struct{}{}:
			took = true
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			if took {
				<-readSlots // the slot just taken: the slots are shared, so one kept here is gone for every read after
			}
			break
		}
		wg.Go(func() {
			defer func() { <-readSlots }()
			callCtx, done := context.WithTimeout(ctx, callTimeout)
			defer done()
			if err := f(callCtx, i); err != nil {
				mu.Lock()
				if first == nil {
					first = err
					cancel()
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if first == nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return first
}

// treeNode is where an open issue sits among sub-issues: how many it has, how many of them are open, and its parent
// (or 0).
type treeNode struct {
	subIssues     int
	openSubIssues int
	parent        int
}

// subIssueTree is every open issue's place among sub-issues, from one paged GraphQL query, so that finding the
// specs doesn't take a sub_issues call per open issue.
func subIssueTree(ctx context.Context, repo string) (map[int]treeNode, error) {
	owner, name, _ := strings.Cut(repo, "/")
	tree := map[int]treeNode{}
	err := github.Query(ctx, github.Question{Query: subIssueQuery, Vars: map[string]any{"owner": owner, "name": name}},
		func(page subIssuePage) github.PageInfo {
			page.addTo(tree, repo)
			return page.Repository.Issues.PageInfo
		})
	if err != nil {
		return nil, err
	}
	return tree, nil
}

// subIssuePage is a page of subIssueQuery's answer.
type subIssuePage struct {
	Repository struct {
		ID     string `json:"id"`
		Issues struct {
			Nodes []struct {
				Number  int `json:"number"`
				Summary struct {
					Total     int `json:"total"`
					Completed int `json:"completed"`
				} `json:"subIssuesSummary"`
				Parent *struct {
					Number     int `json:"number"`
					Repository struct {
						ID            string `json:"id"`
						NameWithOwner string `json:"nameWithOwner"`
					} `json:"repository"`
				} `json:"parent"`
			} `json:"nodes"`
			PageInfo github.PageInfo `json:"pageInfo"`
		} `json:"issues"`
	} `json:"repository"`
}

// addTo adds the page's issues to repo's tree. A parent in another repo isn't a parent here:
// its number names a different issue. The repos are told apart by node id, which a rename or transfer leaves alone
// (GraphQL answers for a renamed repo under its new name), and by name, against repo, only where an id is missing.
func (p subIssuePage) addTo(tree map[int]treeNode, repo string) {
	here := p.Repository.ID
	for _, n := range p.Repository.Issues.Nodes {
		tn := treeNode{subIssues: n.Summary.Total, openSubIssues: n.Summary.Total - n.Summary.Completed}
		if p := n.Parent; p != nil {
			pr := p.Repository
			sameRepo := pr.ID == here
			if here == "" || pr.ID == "" {
				sameRepo = pr.NameWithOwner == "" || strings.EqualFold(pr.NameWithOwner, repo)
			}
			if sameRepo {
				tn.parent = p.Number
			}
		}
		tree[n.Number] = tn
	}
}

const subIssueQuery = `query($owner: String!, $name: String!, $endCursor: String) {
  repository(owner: $owner, name: $name) {
    id
    issues(first: 100, states: OPEN, after: $endCursor) {
      nodes { number subIssuesSummary { total completed } parent { number repository { id nameWithOwner } } }
      pageInfo { hasNextPage endCursor }
    }
  }
}`

// stamp is Item.Stamp for these issues.
func (t *tracker) stamp(numbers ...int) string {
	var b strings.Builder
	for _, n := range numbers {
		is := t.open[n]
		var labels []string
		for _, l := range is.Labels {
			if l.Name != t.repo.Labels.InProgress {
				labels = append(labels, l.Name)
			}
		}
		slices.Sort(labels)
		fmt.Fprintf(&b, "#%d %q s%d;", n, labels, t.tree[n].openSubIssues)
	}
	return b.String()
}

// comments is Item.Comments for these issues.
func (t *tracker) comments(numbers ...int) map[int]int {
	counts := map[int]int{}
	for _, n := range numbers {
		counts[n] = t.open[n].Comments
	}
	return counts
}

// tracker is one Read's view of the repo.
type tracker struct {
	ctx      context.Context
	repo     config.Repo
	assignee string // only issues assigned to this login can be picked; "" for anyone's
	skipped  []int
	open     map[int]ghIssue  // every open issue, by number
	tree     map[int]treeNode // every open issue's place among sub-issues, as GitHub says it
	places   map[int]Place    // every open issue's place: spec, container, below one, or plain
	blockers map[int][]int    // issue -> its open blockers, as read so far
}

// aside says that open issue n is a human or waiting issue, naming its label, or is "".
func (t *tracker) aside(n int) string {
	role, label := t.open[n].aside(t.repo.Labels)
	if role == "" {
		return ""
	}
	return "has the " + role + " label " + label
}

// unavailable says why an open issue or spec can't be picked, or is "" when it can (its blockers aside).
func (t *tracker) unavailable(is ghIssue) string {
	if why := t.aside(is.Number); why != "" {
		return why
	}
	switch {
	case is.has(t.repo.Labels.InProgress):
		return "is in progress"
	case slices.Contains(t.skipped, is.Number):
		return "is skipped"
	}
	for _, s := range t.repo.SkipLabels {
		if is.has(s) {
			return "has the skip label " + s
		}
	}
	if t.assignee != "" && !is.assignedTo(t.assignee) {
		return "isn't assigned to you"
	}
	return ""
}

type apiIssue struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	// RepositoryURL is the API's address of the repo it is in: a sub-issue can be in another one.
	RepositoryURL string `json:"repository_url"`
}

// OpenSubIssues are the numbers of issue number's open sub-issues that are in repo itself; elsewhere says
// whether it has open ones in another repo.
func OpenSubIssues(ctx context.Context, repo string, number int) (open []int, elsewhere bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	subs, err := github.List[apiIssue](ctx, fmt.Sprintf("repos/%s/issues/%d/sub_issues", repo, number))
	if err != nil {
		return nil, false, err
	}
	for _, is := range subs {
		if is.State != "open" {
			continue
		}
		if _, in, _ := strings.Cut(is.RepositoryURL, "/repos/"); strings.EqualFold(in, repo) {
			open = append(open, is.Number)
		} else {
			elsewhere = true
		}
	}
	return open, elsewhere, nil
}
