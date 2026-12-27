package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// readingState is the state as the page reads it while a repo's first queue read is under way.
type readingState struct {
	Repos []struct {
		Name         string      `json:"name"`
		Queue        []queueItem `json:"queue"`
		Error        string      `json:"error"`
		QueueReading bool        `json:"queueReading"`
	} `json:"repos"`
}

// timed runs f and says how long it took.
func timed(f func()) time.Duration {
	t0 := time.Now()
	f()
	return time.Since(t0)
}

// answersWhileHeld sends a request while every gh call is held (HoldGh) and decodes its answer into v, failing the test
// if the answer waits for GitHub. The limit is only for that failure: a request that doesn't wait can take any time.
func answersWhileHeld(t *testing.T, s *testharness.Server, method, path string, body, v any) {
	t.Helper()
	const limit = 60 * time.Second // under the server's own limit on a gh call (2 minutes), after which it would answer
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	var sent io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		sent = bytes.NewReader(b)
	}
	r := s.Request(method, path, sent).WithContext(ctx)
	r.Header.Set("Origin", s.URL)
	var out []byte
	resp, err := http.DefaultClient.Do(r)
	if err == nil {
		defer resp.Body.Close()
		out, err = io.ReadAll(resp.Body)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%s %s waits for GitHub: no answer within %v while every gh call was held", method, path, limit)
	}
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, out)
	}
	if err := json.Unmarshal(out, v); err != nil {
		t.Fatalf("%s %s: %v in %s", method, path, err, out)
	}
}

// gearsBeingRead looks at the state while every gh call is held, and fails the test unless acme/gears is its one repo
// and its queue is being read (no queue, no error).
func gearsBeingRead(t *testing.T, s *testharness.Server) {
	t.Helper()
	var st readingState
	answersWhileHeld(t, s, "GET", "/api/state", nil, &st)
	if len(st.Repos) != 1 || st.Repos[0].Name != "acme/gears" {
		t.Fatalf("repos while gh is held: %+v", st.Repos)
	}
	if r := st.Repos[0]; !r.QueueReading || r.Error != "" || len(r.Queue) != 0 {
		t.Errorf("while gh is held: %+v, want its queue being read", r)
	}
}

// Add repo answers as soon as the config is written, without waiting on GitHub: the state shows the new repo at
// once with its queue being read (no queue, no error), two looks at it start one read, and once the read lands the
// queue shows and the reading flag is gone.
func TestAddRepoAnswersAtOnceAndReadsTheQueueInTheBackground(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Refresh: time.Hour, Issues: map[string][]testharness.Issue{"acme/gears": withTickets(
		testharness.Issue{Number: 4, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}},
	)}})
	// The server's first pass done (it has no repos then), so that the one read counted below is the add's: a pass
	// still under way as the repo is added (its accounts' check slow under load) would read the new repo too.
	s.WaitFor("the first pass", func() bool {
		var st struct {
			QueuesReadAt string `json:"queuesReadAt"`
		}
		s.GetJSON("/api/state", &st)
		return st.QueuesReadAt != ""
	})
	folder := checkout(t, "git@github.com:acme/gears.git")
	release := s.HoldGh()
	var added struct{}
	answersWhileHeld(t, s, "POST", "/api/repos", map[string]any{"folder": folder}, &added)
	for range 2 {
		gearsBeingRead(t, s)
	}
	release()

	r := repoOf(t, s, "acme/gears") // once the read lands
	if got := specNumbers(r.Queue); !slices.Equal(got, []int{4}) || r.Error != "" {
		t.Errorf("queue %v (error %q), want spec 4", got, r.Error)
	}
	var st readingState
	s.StateNow(&st)
	if st.Repos[0].QueueReading {
		t.Error("still reading once the queue showed")
	}
	if n := issueLists(s); n != 1 {
		t.Errorf("%d queue reads of the new repo, want 1", n)
	}
}

// A first read that fails shows its error once it lands, as any read's does, and the reading flag is gone.
func TestAFirstReadThatFailsShowsItsError(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Refresh: time.Hour,
		GhFailures: map[string]string{"acme/gone": "GraphQL: Could not resolve to a Repository with the name 'acme/gone'."}})
	mustPost(t, s, "/api/repos", map[string]any{"folder": checkout(t, "git@github.com:acme/gone.git")})
	var st readingState
	s.GetJSON("/api/state", &st)
	if r := st.Repos[0]; r.QueueReading || r.Error == "" {
		t.Errorf("after a failed first read: %+v", r)
	}
}

// The setup wizard's Finish answers without waiting on the queue read too.
func TestFinishSetupAnswersAtOnce(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true, Refresh: time.Hour,
		Issues: map[string][]testharness.Issue{"acme/gears": withTickets(testharness.Issue{Number: 4, Title: "Spec: cogs", Labels: []string{"ready-for-agent"}})}})
	folder := checkout(t, "git@github.com:acme/gears.git")
	release := s.HoldGh()
	var finished struct{}
	answersWhileHeld(t, s, "POST", "/api/setup", map[string]any{"repo": map[string]any{"folder": folder}}, &finished)
	gearsBeingRead(t, s)
	release()
	if got := specNumbers(repoOf(t, s, "acme/gears").Queue); !slices.Equal(got, []int{4}) {
		t.Errorf("queue %v once read, want spec 4", got)
	}
}

// A queue read makes its per-issue gh calls side by side: with every call slow, a repo with many specs
// and ready issues reads in a few calls' time, not their sum, and its queue is what it always was.
func TestAQueueReadMakesItsCallsSideBySide(t *testing.T) {
	testharness.Serial(t) // it times requests, which other tests' load would slow
	const delay = 200 * time.Millisecond
	var issues []testharness.Issue
	for n := 1; n <= 16; n++ {
		issues = append(issues, testharness.Issue{Number: n, Title: fmt.Sprintf("Spec %d", n), Labels: []string{"ready-for-agent"}})
	}
	for n := 17; n <= 32; n++ {
		is := testharness.Issue{Number: n, Title: fmt.Sprintf("Issue %d", n), Labels: []string{"ready-for-agent"}}
		if n > 17 {
			is.BlockedBy = []int{n - 1}
		}
		issues = append(issues, is)
	}
	s := testharness.Start(t, testharness.Options{GhDelay: delay, Refresh: time.Hour,
		Issues: map[string][]testharness.Issue{"acme/gears": withTickets(issues...)}})
	mustPost(t, s, "/api/repos", map[string]any{"folder": checkout(t, "git@github.com:acme/gears.git")})
	var r repoView
	// One by one: the list, the tree, 32 blocked_by (16 issues, 16 spec tickets) and 3 labels, 37 calls (the tree names
	// the sub-issues).
	if took := timed(func() { r = repoOf(t, s, "acme/gears") }); took > 15*delay {
		t.Errorf("the first read took %v with gh taking %v a call", took, delay)
	}
	if got := specNumbers(r.Queue); len(got) != 16 || got[0] != 1 || got[15] != 16 {
		t.Errorf("specs %v, want 1 to 16", got)
	}
	// The issues chain 17 <- 18 <- ... <- 32: one group, the rest waiting for it (groups_test.go has the rules).
	if len(r.Queue) != 17 || r.Queue[16].Kind != "issues" {
		t.Errorf("queue %+v, want 16 specs and a group", r.Queue)
	}
}
