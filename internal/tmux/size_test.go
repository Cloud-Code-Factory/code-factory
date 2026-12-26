package tmux

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A client's name whose answer is lost on the way, as a worker's can be, is there to ask for again, and is forgotten
// once read.
func TestClientNameSurvivesALostAnswer(t *testing.T) {
	tm, _ := privateTmux(t, [2]string{"work", "cat"})
	ctx := context.Background()
	if _, err := tm.Run(ctx, "set-option", "-t", "=jobs:", clientOption("x"), "/dev/pts/5"); err != nil {
		t.Fatal(err)
	}
	loses := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(loses, []byte("#!/bin/sh\ntmux \"$@\" >/dev/null\nexit 255\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if name, err := (&Tmux{Bin: loses, Socket: tm.Socket}).ClientName(ctx, "jobs", "x"); err == nil {
		t.Fatalf("a lost answer gave %q and no error", name)
	}
	for _, want := range []string{"/dev/pts/5", ""} {
		if name, err := tm.ClientName(ctx, "jobs", "x"); err != nil || name != want {
			t.Fatalf("ClientName: %q, %v; want %q", name, err, want)
		}
	}
}
