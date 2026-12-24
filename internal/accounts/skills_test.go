package accounts

import (
	"slices"
	"testing"
)

// The plugin counts from any marketplace; the folder of an install for the whole account comes before one project's.
func TestSkillsIn(t *testing.T) {
	for _, c := range []struct {
		name, file string
		installed  bool
		folders    []string
	}{
		{"not JSON", `nope`, false, nil},
		{"another plugin", `{"plugins":{"other@x":[{"scope":"user","installPath":"/o"}],"mattpocock-skills-x@x":[{"installPath":"/x"}]}}`, false, nil},
		{"listed with no install", `{"plugins":{"mattpocock-skills@m":[]}}`, true, nil},
		{"an entry of another shape", `{"plugins":{"mattpocock-skills@m":"?"}}`, true, nil},
		{"a relative folder", `{"plugins":{"mattpocock-skills@m":[{"scope":"user","installPath":"rel"}]}}`, true, nil},
		{"the account's before a project's", `{"plugins":{"mattpocock-skills@a":[{"scope":"project","installPath":"/a"}],"mattpocock-skills@b":[{"scope":"user","installPath":"/b"}]}}`,
			true, []string{"/b", "/a"}},
	} {
		installed, folders := SkillsIn([]byte(c.file))
		if installed != c.installed || !slices.Equal(folders, c.folders) {
			t.Errorf("%s: %v %q, want %v %q", c.name, installed, folders, c.installed, c.folders)
		}
	}
}
