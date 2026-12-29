package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A repo's settings say whether it uses a folder the operator gave or its own clone, and on the Mac go from one to the
// other.

// switchable is acme/widgets on a folder, a checkout of it that git fetches from origin, which gh clones it from too.
func switchable(t *testing.T) (s *testharness.Server, folder string) {
	t.Helper()
	origin := testharness.GitRepo(t)
	folder = checkout(t, "https://github.com/acme/widgets.git")
	s, _ = widgets(t, testharness.Options{
		Repos:  []testharness.Repo{{Name: "acme/widgets", Folder: folder, SessionsAtOnce: 2}},
		Clones: map[string]string{"acme/widgets": origin},
	})
	return s, folder
}

// inWorktreeOf is whether the worktree wt is folder's.
func inWorktreeOf(folder, wt string) bool {
	return strings.HasPrefix(wt, filepath.Join(folder, ".claude", "worktrees")+string(filepath.Separator))
}

// usesFolder checks the repo's settings: its folder ("" its own clone), and where its own clone is or would be.
func usesFolder(t *testing.T, s *testharness.Server, when, folder string) {
	t.Helper()
	if r := repoOf(t, s, "acme/widgets"); r.Folder != folder || r.CloneFolder != macClone(s) {
		t.Errorf("%s: folder %q, clone at %q; want %q and %q", when, r.Folder, r.CloneFolder, folder, macClone(s))
	}
}

// From a folder to its own clone and back: the switch itself makes and deletes nothing, the next start uses the new
// place, and what runs stays where it started and is cleaned up there.
func TestARepoGoesFromAFolderToItsOwnCloneAndBack(t *testing.T) {
	testharness.Parallel(t)
	s, folder := switchable(t)
	usesFolder(t, s, "at first", folder)
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK || !inWorktreeOf(folder, j.Worktree) {
		t.Fatalf("start: %d %s in %s", code, msg, j.Worktree)
	}
	inFolder := openBlank(t, s, "acme/widgets", "claude")

	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "ownClone": true})
	usesFolder(t, s, "on its own clone", "")
	noMacClone(t, s, "the switch")
	for _, wt := range []string{j.Worktree, termWorktree(folder, inFolder)} {
		if _, err := os.Stat(wt); err != nil {
			t.Errorf("a worktree went with the switch: %v", err)
		}
	}
	inClone := openBlank(t, s, "acme/widgets", "claude")
	if _, err := os.Stat(termWorktree(macClone(s), inClone)); err != nil {
		t.Errorf("the next terminal isn't in the clone: %v", err)
	}

	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "folder": folder})
	usesFolder(t, s, "back on the folder", folder)
	again := openBlank(t, s, "acme/widgets", "claude")
	if _, err := os.Stat(termWorktree(folder, again)); err != nil {
		t.Errorf("the next terminal isn't in the folder: %v", err)
	}
	mustPost(t, s, "/api/terminal/close", map[string]any{"id": inClone.ID})
	if _, err := os.Stat(termWorktree(macClone(s), inClone)); !os.IsNotExist(err) {
		t.Errorf("the closed terminal's worktree is still in the clone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(macClone(s), ".git")); err != nil {
		t.Errorf("the clone went: %v", err)
	}

	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "ownClone": true})
	mustPost(t, s, "/api/terminal/close", map[string]any{"id": inFolder.ID})
	s.SetPRs("acme/widgets", testharness.PR{Number: 12, Head: j.Branch, State: "MERGED"})
	s.TypeInto(j.Name, "!stop")
	s.WaitFor("merged", func() bool { return jobByID(s, j.ID).Status == "merged" })
	for _, wt := range []string{j.Worktree, termWorktree(folder, inFolder)} {
		s.WaitFor(wt+" to go", func() bool { _, err := os.Stat(wt); return os.IsNotExist(err) })
	}
	s.Restart()
	usesFolder(t, s, "after a restart", "")
}

// The other settings of a repo with its own clone save with no folder, and it stays on its clone.
func TestARepoWithItsOwnCloneSavesItsOtherSettings(t *testing.T) {
	testharness.Parallel(t)
	s, _ := ownClone(t, testharness.Options{})
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "sessionsAtOnce": 3, "merge": "auto"})
	usesFolder(t, s, "after the edit", "")
	if r := repoOf(t, s, "acme/widgets"); r.SessionsAtOnce != 3 || r.Merge != "auto" {
		t.Errorf("saved %+v", r)
	}
	noMacClone(t, s, "an edit")
}

// A switch that says both, or neither, or names a folder that isn't a checkout of the repo, changes nothing.
func TestASwitchIsRefusedWhole(t *testing.T) {
	testharness.Parallel(t)
	s, folder := switchable(t)
	refused := func(when string, edit map[string]any) {
		t.Helper()
		edit["name"], edit["sessionsAtOnce"] = "acme/widgets", 7
		b, _ := json.Marshal(edit)
		if code, out := s.Post("/api/repo", string(b)); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", when, code, out)
		}
		if n := repoOf(t, s, "acme/widgets").SessionsAtOnce; n != 2 {
			t.Errorf("%s: the rest was saved: %d sessions at once", when, n)
		}
	}
	refused("both", map[string]any{"folder": folder, "ownClone": true})
	usesFolder(t, s, "after both", folder)
	mustPost(t, s, "/api/repo", map[string]any{"name": "acme/widgets", "ownClone": true})
	refused("off its clone, to no folder", map[string]any{"ownClone": false})
	refused("an empty folder", map[string]any{"folder": ""})
	refused("another repo's checkout", map[string]any{"folder": checkout(t, "git@github.com:acme/gears.git")})
	usesFolder(t, s, "after them all", "")
}
