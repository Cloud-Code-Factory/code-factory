package claims

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// A claim that fails says when the label it had put on couldn't be taken off again.
func TestAFailedClaimSaysWhenItsLabelIsLeft(t *testing.T) {
	for name, c := range map[string]struct {
		gh   string // fails for what it matches
		left []int  // the issues whose label stays
	}{
		"the comment refused":               {`*" comment "*) exit 1`, nil},
		"the comment and the label's off":   {`*" comment "*|*--remove-label*) exit 1`, []int{1, 2}},
		"the second label":                  {`*" edit 2 "*--add-label*) exit 1`, nil},
		"the second label, the first's off": {`*" edit 2 "*--add-label*|*--remove-label*) exit 1`, []int{1}},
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
			if err == nil || !slices.Equal(StillOn(err), c.left) {
				t.Errorf("Claim = %v, still on %v, want an error, %v", err, StillOn(err), c.left)
			}
		})
	}
}

// A release that GitHub refuses in part says which labels stayed: a refused comment leaves none.
func TestARefusedReleaseSaysWhichLabelsAreLeft(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \" $* \" in *\" edit 2 \"*|*\" comment 1 \"*) exit 1 ;; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	r := config.Repo{Name: "acme/widgets"}
	r.Labels.InProgress = "in-progress"
	if err := Release(context.Background(), r, []int{1, 2, 3}, "x", "was stopped"); err == nil || !slices.Equal(StillOn(err), []int{2}) {
		t.Errorf("Release = %v, still on %v, want an error, [2]", err, StillOn(err))
	}
}
