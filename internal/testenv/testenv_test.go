package testenv

import (
	"fmt"
	"testing"
)

// recorder stands in for a test, to see whether RequireTmux skipped it or failed it.
type recorder struct {
	testing.TB
	skipped, failed string
}

func (r *recorder) Helper()           {}
func (r *recorder) Skip(args ...any)  { r.skipped = fmt.Sprint(args...) }
func (r *recorder) Fatal(args ...any) { r.failed = fmt.Sprint(args...) }

func TestRequireTmuxSkipsWithoutTmuxLocally(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(RequireTmuxEnv, "")
	r := &recorder{TB: t}
	RequireTmux(r)
	if r.skipped == "" || r.failed != "" {
		t.Fatalf("want a skip, got skipped=%q failed=%q", r.skipped, r.failed)
	}
}

func TestRequireTmuxFailsWithoutTmuxWhenRequired(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(RequireTmuxEnv, "1")
	r := &recorder{TB: t}
	RequireTmux(r)
	if r.failed == "" || r.skipped != "" {
		t.Fatalf("want a failure, got skipped=%q failed=%q", r.skipped, r.failed)
	}
}

func TestRequireWorkerSkipsWithoutDockerLocally(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(RequireWorkerEnv, "")
	r := &recorder{TB: t}
	RequireWorker(r)
	if r.skipped == "" || r.failed != "" {
		t.Fatalf("want a skip, got skipped=%q failed=%q", r.skipped, r.failed)
	}
}

func TestRequireWorkerFailsWithoutDockerWhenRequired(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv(RequireWorkerEnv, "1")
	r := &recorder{TB: t}
	RequireWorker(r)
	if r.failed == "" || r.skipped != "" {
		t.Fatalf("want a failure, got skipped=%q failed=%q", r.skipped, r.failed)
	}
}

func TestSkipTmuxTakesKeysSkipsLocally(t *testing.T) {
	t.Setenv(RequireTmuxRefusesKeysEnv, "")
	r := &recorder{TB: t}
	SkipTmuxTakesKeys(r)
	if r.skipped == "" || r.failed != "" {
		t.Fatalf("want a skip, got skipped=%q failed=%q", r.skipped, r.failed)
	}
}

func TestSkipTmuxTakesKeysFailsWhenRefusalIsRequired(t *testing.T) {
	t.Setenv(RequireTmuxRefusesKeysEnv, "1")
	r := &recorder{TB: t}
	SkipTmuxTakesKeys(r)
	if r.failed == "" || r.skipped != "" {
		t.Fatalf("want a failure, got skipped=%q failed=%q", r.skipped, r.failed)
	}
}
