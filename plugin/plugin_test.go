package plugin

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWriteOutWritesThePluginWithoutTests(t *testing.T) {
	dir := t.TempDir()
	p, err := WriteOut(dir, "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "plugin", "v1.2.3"); p != want {
		t.Fatalf("WriteOut = %q, want %q", p, want)
	}
	for _, f := range []string{".claude-plugin/plugin.json", "skills/merge/SKILL.md", "skills/implement-issues/SKILL.md", "skills/explain-issue/SKILL.md",
		"skills/implement-spec/LICENSE-mattpocock-skills",
		"scripts/merge-gate.ts", "scripts/wait-for-checks.ts", "scripts/needs-node.sh", "scripts/run.sh", "scripts/repo-node.sh", "package.json"} {
		if _, err := os.Stat(filepath.Join(p, f)); err != nil {
			t.Errorf("%s isn't written: %v", f, err)
		}
	}
	info, err := os.Stat(filepath.Join(p, "scripts", "merge-gate.ts"))
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("scripts/merge-gate.ts isn't executable: %v %v", info.Mode(), err)
	}
	_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(p, path)
		switch {
		case strings.HasSuffix(rel, ".test.ts"), strings.HasSuffix(rel, ".test.mjs"), d.Name() == "testdata",
			d.Name() == "tests", d.Name() == "node_modules", d.Name() == "package-lock.json",
			strings.HasSuffix(rel, ".go"):
			t.Errorf("%s is written", rel)
		}
		return nil
	})
}

func TestWriteOutLeavesTheSameVersionAlone(t *testing.T) {
	dir := t.TempDir()
	p, err := WriteOut(dir, "v1")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(p, "marker")
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteOut(dir, "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("the same version was written again")
	}
	p2, err := WriteOut(dir, "v2")
	if err != nil || p2 != filepath.Join(dir, "plugin", "v2") {
		t.Fatalf("WriteOut v2 = %q, %v", p2, err)
	}
	if _, err := os.Stat(filepath.Join(p2, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatal("v2 isn't written")
	}
}

func TestADevOrDirtyBuildGetsAFolderPerContent(t *testing.T) {
	for _, v := range []string{"dev", "v1.2.3-4-gabc1234-dirty"} {
		dir := t.TempDir()
		p, err := WriteOut(dir, v)
		if err != nil {
			t.Fatal(err)
		}
		if name := filepath.Base(p); !strings.HasPrefix(name, v+"-") || len(name) <= len(v)+1 {
			t.Fatalf("a %s build's plugin folder is %q, want %s-<hash>", v, name, v)
		}
		marker := filepath.Join(p, "marker")
		if err := os.WriteFile(marker, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		// The same build again: its folder is left alone, so a live job's --plugin-dir never changes under it.
		if p2, err := WriteOut(dir, v); err != nil || p2 != p {
			t.Fatalf("WriteOut again = %q, %v; want %q", p2, err, p)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("a %s build's unchanged plugin was written again", v)
		}
		// A rebuild with other contents: a new folder, and the old one is untouched.
		old := source
		source = fstest.MapFS{
			".claude-plugin/plugin.json": {Data: []byte(`{"name":"changed"}`)},
			"skills/x/SKILL.md":          {Data: []byte("changed")},
		}
		p3, err := WriteOut(dir, v)
		source = old
		if err != nil {
			t.Fatal(err)
		}
		if p3 == p || !strings.HasPrefix(filepath.Base(p3), v+"-") {
			t.Fatalf("changed contents wrote to %q (first was %q)", p3, p)
		}
		if _, err := os.Stat(filepath.Join(p3, ".claude-plugin", "plugin.json")); err != nil {
			t.Fatalf("the changed %s plugin isn't written", v)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("the first %s plugin folder was touched", v)
		}
	}
}

func TestAnInterruptedWriteDoesntCount(t *testing.T) {
	dir := t.TempDir()
	// What a crash part-way leaves: a temporary folder with some of the files.
	tmp := filepath.Join(dir, "plugin", tmpPrefix+"v1-123")
	if err := os.MkdirAll(filepath.Join(tmp, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := WriteOut(dir, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatal("the plugin isn't written")
	}
	// A version folder without plugin.json isn't a written plugin either.
	half := filepath.Join(dir, "plugin", "v2")
	if err := os.MkdirAll(half, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteOut(dir, "v2"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(half, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatal("a half-written version folder was trusted")
	}
}

func TestWriteOutRefusesABadVersion(t *testing.T) {
	for _, v := range []string{"", ".", "..", "a/b", tmpPrefix + "x"} {
		if _, err := WriteOut(t.TempDir(), v); err == nil {
			t.Errorf("WriteOut(%q): no error", v)
		}
	}
}

func TestCleanDeletesOtherVersionsButKeepsThoseInUse(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, v := range []string{"v1", "v2", "v3"} {
		p, err := WriteOut(dir, v)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	tmp := filepath.Join(dir, "plugin", tmpPrefix+"v4-1")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	// v3 is this version's; a live job still uses v1; v2 goes, and so does the leftover temporary folder.
	if err := Clean(dir, paths[2], []string{paths[0], "/somewhere/else/plugin"}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{paths[0]: true, paths[1]: false, paths[2]: true, tmp: false} {
		_, err := os.Stat(p)
		if got := err == nil; got != want {
			t.Errorf("%s kept = %v, want %v", p, got, want)
		}
	}
}

func TestCleanComparesAbsolutePaths(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	var paths []string
	for _, v := range []string{"v1", "v2", "v3"} {
		p, err := WriteOut("state", v)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	// A relative state folder; the live job recorded v1's folder as an absolute path, this version's is relative.
	live := filepath.Join(base, "state", "plugin", "v1")
	if err := Clean("state", filepath.Join("state", "plugin", "v3"), []string{live}); err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]bool{"v1": true, "v2": false, "v3": true} {
		_, err := os.Stat(filepath.Join(base, "state", "plugin", v))
		if got := err == nil; got != want {
			t.Errorf("%s kept = %v, want %v", v, got, want)
		}
	}
}

func TestCleanWithNoPluginFolder(t *testing.T) {
	if err := Clean(t.TempDir(), "", nil); err != nil {
		t.Fatal(err)
	}
}
