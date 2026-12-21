package server_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// readState is the state's last GitHub read and each repo's queue.
type readState struct {
	QueuesReadAt string `json:"queuesReadAt"`
	Repos        []struct {
		Queue []queueItem `json:"queue"`
	} `json:"repos"`
}

// The refresh icon's POST /api/refresh answers once a pass that began after it has read GitHub: an issue labelled on
// GitHub since the last pass is in the queue when it answers, with no wait for the refresh, and the state's last-read
// time is that pass's.
func TestRefreshReadsGitHubNow(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:   []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		Issues:  map[string][]testharness.Issue{"acme/widgets": withTickets(testharness.Issue{Number: 3, Title: "Spec: gears", Labels: []string{"ready-for-agent"}})},
		Refresh: time.Hour,
	})
	var st readState
	s.GetJSON("/api/state", &st)
	s.WaitFor("the first pass's read time", func() bool { s.StateNow(&st); return st.QueuesReadAt != "" })
	first, err := time.Parse(time.RFC3339, st.QueuesReadAt)
	if err != nil {
		t.Fatalf("queuesReadAt %q: %v", st.QueuesReadAt, err)
	}

	for _, is := range withTickets(testharness.Issue{Number: 5, Title: "Spec: levers", Labels: []string{"ready-for-agent"}}) {
		s.AddIssue("acme/widgets", is)
	}
	time.Sleep(time.Second) // the read times differ by the second
	asked := time.Now().Truncate(time.Second)
	code, b := s.Post("/api/refresh", `{}`)
	if code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, b)
	}
	var answer struct {
		QueuesReadAt string `json:"queuesReadAt"`
	}
	if err := json.Unmarshal(b, &answer); err != nil {
		t.Fatal(err)
	}
	s.StateNow(&st)
	if got := specNumbers(st.Repos[0].Queue); !slices.Equal(got, []int{3, 5}) {
		t.Errorf("queue %v once the refresh answered, want specs 3 and 5", got)
	}
	read, err := time.Parse(time.RFC3339, st.QueuesReadAt)
	if err != nil || read.Before(asked) || !read.After(first) {
		t.Errorf("queuesReadAt %q after a refresh asked at %v (the first read %v)", st.QueuesReadAt, asked, first)
	}
	if answer.QueuesReadAt != st.QueuesReadAt {
		t.Errorf("the refresh answered %q, the state says %q", answer.QueuesReadAt, st.QueuesReadAt)
	}
}

// Before the first pass has read GitHub the state has no read time.
func TestNoReadTimeBeforeTheFirstRead(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:   []testharness.Repo{{Name: "acme/widgets", Folder: t.TempDir()}},
		Issues:  map[string][]testharness.Issue{"acme/widgets": withTickets(testharness.Issue{Number: 3, Title: "Spec: gears", Labels: []string{"ready-for-agent"}})},
		GhDelay: time.Second, Refresh: time.Hour,
	})
	var st readState
	s.StateNow(&st)
	if st.QueuesReadAt != "" {
		t.Errorf("queuesReadAt %q before the first read ended", st.QueuesReadAt)
	}
}

// Without a config the refresh is refused, as every action that needs one is.
func TestRefreshNeedsAConfig(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{NoConfig: true})
	code, b := s.Post("/api/refresh", `{}`)
	if code != http.StatusConflict {
		t.Errorf("refresh with no config: %d %s", code, b)
	}
	refusals.Check(t, "refreshNoConfig", code, b)
}
