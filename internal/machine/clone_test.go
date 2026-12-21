package machine

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A first clone on a worker that failed keeps the tail of what gh said; any other error isn't one.
func TestCloneFailedKeepsTheTailOfWhatGhSaid(t *testing.T) {
	err := fmt.Errorf("on mini: exit status 1 GraphQL: Could not resolve to a Repository with the name 'o/r'.\n%s", cloneFailedMark)
	cf, ok := cloneFailed("mini", err)
	if !ok || cf.Error() != "the clone on mini failed: GraphQL: Could not resolve to a Repository with the name 'o/r'." {
		t.Errorf("cloneFailed: %v %q", ok, cf.Error())
	}
	long := fmt.Errorf("on mini: exit status 1 %s\n%s", strings.Repeat("x", 2*cloneFailedTail), cloneFailedMark)
	if cf, _ := cloneFailed("mini", long); !strings.HasSuffix(cf.Error(), ": …"+strings.Repeat("x", cloneFailedTail)) {
		t.Errorf("a long one: %q", cf.Error())
	}
	if _, ok := cloneFailed("mini", errors.New("on mini: exit status 128 fatal: not a git repository")); ok {
		t.Error("a fetch's error read as a failed clone")
	}
}
