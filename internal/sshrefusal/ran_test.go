package sshrefusal

import (
	"strings"
	"testing"
)

// The mark is taken out wherever ssh's own lines leave it, however the output is cut up; the rest is passed on whole.
func TestRanWriter(t *testing.T) {
	for name, c := range map[string]struct {
		said, want string
		ran        bool
	}{
		"ran":                    {ranMark + "\nout\n", "out\n", true},
		"after a warning":        {"a warning\n" + ranMark + "\nout", "a warning\nout", true},
		"never ran":              {"SSH exec failed: x\n", "SSH exec failed: x\n", false},
		"the mark within a line": {"x " + ranMark + "\n", "x " + ranMark + "\n", false},
		"the mark's start":       {ranMark[:9], ranMark[:9], false},
		"only the first":         {ranMark + "\n" + ranMark + "\n", ranMark + "\n", true},
		"nothing":                {"", "", false},
	} {
		for _, size := range []int{1, 7, 1000} {
			var got strings.Builder
			w := &RanWriter{W: &got}
			for rest := c.said; rest != ""; {
				n := min(size, len(rest))
				if wrote, err := w.Write([]byte(rest[:n])); wrote != n || err != nil {
					t.Fatalf("%s: wrote %d of %d: %v", name, wrote, n, err)
				}
				rest = rest[n:]
			}
			w.Flush()
			if got.String() != c.want || w.Ran != c.ran {
				t.Errorf("%s, by %d: %q, ran %v", name, size, got.String(), w.Ran)
			}
		}
		if got, ran := CutRan(c.said); got != c.want || ran != c.ran {
			t.Errorf("%s: CutRan %q, %v", name, got, ran)
		}
	}
}
