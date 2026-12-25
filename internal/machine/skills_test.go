package machine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A link in the plugin is copied as the file it names, only when that is inside the plugin's folder: nothing else of
// the Mac's goes to a worker by one.
func TestReadSkillsFollowsNoLinkOutOfThePlugin(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	writeIn(t, filepath.Join(outside, "secret"), "secret")
	for _, d := range []string{".claude-plugin", "skills/triage"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeIn(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), "{}")
	writeIn(t, filepath.Join(dir, "skills", "triage", "SKILL.md"), "triage")
	for name, to := range map[string]string{"in.md": "SKILL.md", "gone.md": "nope", "out": filepath.Join(outside, "secret"), "folder": outside} {
		if err := os.Symlink(to, filepath.Join(dir, "skills", "triage", name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "LICENSE")); err != nil {
		t.Fatal(err)
	}
	c, err := readSkills(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range c.files {
		got = append(got, f.name+"="+string(f.data))
	}
	if want := []string{".claude-plugin/plugin.json={}", "skills/triage/SKILL.md=triage", "skills/triage/in.md=triage"}; !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}
