package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// ghCalls counts the gh calls made so far with an argument holding part.
func ghCalls(s *testharness.Server, part string) int {
	n := 0
	for _, call := range s.Calls() {
		if strings.Contains(strings.Join(call, " "), part) {
			n++
		}
	}
	return n
}

const (
	queueReads   = "/issues?state=open"
	commentReads = "/comments?per_page="
)

// passes waits until the queue was read from GitHub twice more, so that a whole pass came after the call.
func passes(s *testharness.Server) {
	want := ghCalls(s, queueReads) + 2
	s.WaitFor("two more queue reads", func() bool { return ghCalls(s, queueReads) >= want })
}

// autoFailedItem has Auto start #7, the only item, and its job fail with no pull request; Auto has seen the item since,
// and waits.
func autoFailedItem(t *testing.T) *testharness.Server {
	t.Helper()
	s := autoRepo(t, 1, []testharness.Issue{{Number: 7, Title: "Fix the gauge", Labels: []string{"ready-for-agent"}}}, testharness.Options{})
	setAuto(t, s, true)
	s.WaitFor("Auto's job", func() bool { return len(autoNow(t, s).Jobs) == 1 })
	j := autoNow(t, s).Jobs[0]
	s.WaitFor("the session", func() bool { return strings.Contains(s.Screen(j.Name), "fake claude: session") })
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("the pull request step", func() bool { return typed(s, j.SessionID, "/code-factory:pull-request") })
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("failed", func() bool { return jobByID(s, j.ID).Status == "failed" })
	passes(s)
	if n := len(autoNow(t, s).Jobs); n != 1 {
		t.Fatalf("%d jobs with nothing changed, want 1", n)
	}
	return s
}

// startsAgain waits for Auto's second job, of an item whose first one failed.
func startsAgain(t *testing.T, s *testharness.Server) {
	t.Helper()
	s.WaitFor("Auto to start #7 again", func() bool { return len(autoNow(t, s).Jobs) == 2 })
}

// A comment from someone who isn't a trusted author doesn't start a failed item again, and is looked up once; a
// trusted author's comment after it does.
func TestOnlyATrustedAuthorsCommentStartsAFailedItemAgain(t *testing.T) {
	testharness.Parallel(t)
	s := autoFailedItem(t)
	if n := ghCalls(s, commentReads); n != 0 {
		t.Errorf("%d reads of comments before any was posted", n)
	}
	for i, association := range []string{"NONE", "CONTRIBUTOR"} {
		s.CommentAs("acme/widgets", 7, association, "please run this again")
		s.WaitFor("the comment's author to be read", func() bool { return ghCalls(s, commentReads) == i+1 })
		passes(s)
		if n := len(autoNow(t, s).Jobs); n != 1 {
			t.Fatalf("%d jobs after a comment from %s, want 1", n, association)
		}
		if n := ghCalls(s, commentReads); n != i+1 {
			t.Errorf("%d reads of comments after %d comments", n, i+1)
		}
	}
	s.CommentAs("acme/widgets", 7, "COLLABORATOR", "use the other gauge")
	startsAgain(t, s)
}

// A trusted author's comment after the failure counts whatever GitHub's clock says next to this machine's.
func TestATrustedCommentCountsWithGitHubsClockBehind(t *testing.T) {
	testharness.Parallel(t)
	s := autoFailedItem(t)
	s.CommentAt("acme/widgets", 7, "OWNER", "use the other gauge", time.Now().Add(-time.Hour))
	startsAgain(t, s)
}

// The dispatcher's own claim and release comments are a trusted author's (the operator's), but say nothing new about
// the item: they don't start it again.
func TestClaimAndReleaseCommentsDoNotStartAFailedItemAgain(t *testing.T) {
	testharness.Parallel(t)
	s := autoFailedItem(t)
	own := s.Comments("acme/widgets", 7)
	if len(own) != 2 {
		t.Fatalf("comments of the first job: %q, want its claim and its release", own)
	}
	for i, body := range own {
		s.CommentAs("acme/widgets", 7, "OWNER", body)
		s.WaitFor("the comment to be read", func() bool { return ghCalls(s, commentReads) == i+1 })
	}
	passes(s)
	if n := len(autoNow(t, s).Jobs); n != 1 {
		t.Errorf("%d jobs after claim and release comments, want 1", n)
	}
}

// A label change starts a failed item again, as before.
func TestALabelChangeStartsAFailedItemAgain(t *testing.T) {
	testharness.Parallel(t)
	s := autoFailedItem(t)
	s.SetIssueLabels("acme/widgets", 7, "ready-for-agent", "bug")
	startsAgain(t, s)
}

// A read of a queue with no failed item reads nobody's comments, however many are posted.
func TestAQueueWithNoFailedItemReadsNoComments(t *testing.T) {
	testharness.Parallel(t)
	s := autoRepo(t, 1, []testharness.Issue{{Number: 7, Title: "Fix the gauge", Labels: []string{"ready-for-agent"}}}, testharness.Options{})
	passes(s)
	s.CommentAs("acme/widgets", 7, "NONE", "me too")
	s.CommentAs("acme/widgets", 7, "OWNER", "noted")
	passes(s)
	if n := ghCalls(s, commentReads); n != 0 {
		t.Errorf("%d reads of comments", n)
	}
}
