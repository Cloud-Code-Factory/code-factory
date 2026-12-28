package claims

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// A claim that fails says when the label it had put on couldn't be taken off again.
func TestAFailedClaimSaysWhenItsLabelIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		gh   string // fails for what it matches
		left bool
	}{
		"the comment refused":               {`*" comment "*) exit 1`, false},
		"the comment and the label's off":   {`*" comment "*|*--remove-label*) exit 1`, true},
		"the second label":                  {`*" edit 2 "*--add-label*) exit 1`, false},
		"the second label, the first's off": {`*" edit 2 "*--add-label*|*--remove-label*) exit 1`, true},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\ncase \" $* \" in "+c.gh+" ;; esac\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			r := config.Repo{Name: "acme/widgets"}
			r.Labels.InProgress = "in-progress"
			err := Claim(context.Background(), r, []int{1, 2}, "x")
			if err == nil || errors.Is(err, ErrLeft) != c.left {
				t.Errorf("Claim = %v, want an error, ErrLeft %v", err, c.left)
			}
		})
	}
}
