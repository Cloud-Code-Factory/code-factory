package plugin

import (
	"os"
	"testing"
)

// The minimum is engines.node in the plugin's package.json: the embedded copy is the file itself.
func TestNodeMinimumIsTheEnginesField(t *testing.T) {
	b, err := os.ReadFile("package.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := nodeMinimum(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := NodeMinimum(); got != want || got == "" {
		t.Errorf("NodeMinimum = %q, want %q", got, want)
	}
	if _, err := nodeMinimum([]byte(`{"engines": {"node": "^20"}}`)); err == nil {
		t.Error("an engines.node that isn't >=X.Y.Z is taken")
	}
}

func TestAtLeast(t *testing.T) {
	for _, c := range []struct {
		have, min string
		want      bool
	}{
		{"v26.15.1", "26.15.1", true},
		{"v26.16.0", "26.15.1", true},
		{"v27.0.0", "26.15.1", true},
		{"v26.15.0", "26.15.1", false},
		{"v20.11.1", "26.15.1", false},
		{"v26.15", "26.15.1", false},
		{"", "26.15.1", false},
		{"garbage", "26.15.1", false},
		// A pre-release or build suffix is dropped, as needs-node.sh drops it.
		{"v26.15.1-rc.1", "26.15.1", true},
		{"v26.15.0-rc.1", "26.15.1", false},
		{"v27.0.0-nightly20261201abc", "26.15.1", true},
		{"v26.15.1+build.5", "26.15.1", true},
		{"v-rc.1", "26.15.1", false},
		{"v26.x.1", "26.15.1", false},
		{"v26..1", "26.15.1", false},
		{"v26.15.1.", "26.15.1", false},
	} {
		if got := AtLeast(c.have, c.min); got != c.want {
			t.Errorf("AtLeast(%q, %q) = %v, want %v", c.have, c.min, got, c.want)
		}
	}
}
