package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func canChooseFolder(s *testharness.Server) bool {
	var st struct {
		CanChooseFolder bool `json:"canChooseFolder"`
	}
	s.GetJSON("/api/state", &st)
	return st.CanChooseFolder
}

// The state says whether the server can show the folder picker; a server that can't refuses the request.
func TestTheStateSaysWhetherTheFolderPickerIsThere(t *testing.T) {
	testharness.Parallel(t)
	off := testharness.Start(t, testharness.Options{})
	if canChooseFolder(off) {
		t.Error("canChooseFolder true on a server without the picker")
	}
	if code, out := off.Post("/api/choose-folder", `{}`); code != http.StatusNotFound {
		t.Errorf("choose-folder without the picker: %d %s, want 404", code, out)
	}
	on := testharness.Start(t, testharness.Options{ChooseFolder: true})
	if !canChooseFolder(on) {
		t.Error("canChooseFolder false on a server with the picker")
	}
}

// The chosen folder comes back as a path without its trailing slash. The starting folder is an argument to
// osascript, never part of its script, and is passed only when it exists.
func TestChooseFolderReturnsThePickedFolder(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ChooseFolder: true})
	start := t.TempDir()
	s.SetFolderPicker(testharness.FolderPick{Folder: "/Users/me/code/gears"})

	code, out := s.Post("/api/choose-folder", `{"start":`+quote(start)+`}`)
	var got struct {
		Folder    string `json:"folder"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := json.Unmarshal(out, &got); code != http.StatusOK || err != nil || got.Folder != "/Users/me/code/gears" || got.Cancelled {
		t.Fatalf("choose-folder: %d %s, want the folder", code, out)
	}
	runs := s.FolderPicks()
	if len(runs) != 1 {
		t.Fatalf("picker runs %v, want one", runs)
	}
	args := runs[0]
	if args[len(args)-1] != start {
		t.Errorf("osascript args %q: the starting folder isn't the last argument", args)
	}
	for _, a := range args[:len(args)-1] {
		if strings.Contains(a, start) {
			t.Errorf("the starting folder is in the script: %q", a)
		}
	}

	// A starting folder that doesn't exist isn't passed: the picker opens at its default location.
	s.Post("/api/choose-folder", `{"start":"/no/such/folder"}`)
	if runs := s.FolderPicks(); len(runs) != 2 || slices.Contains(runs[1], "/no/such/folder") {
		t.Errorf("picker runs %q: a missing starting folder was passed", runs)
	}
}

// Cancel in the picker (AppleScript error -128) is not an error: the answer says it was cancelled.
func TestChooseFolderCancelled(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ChooseFolder: true})
	s.SetFolderPicker(testharness.FolderPick{Cancel: true})
	code, out := s.Post("/api/choose-folder", `{}`)
	var got struct {
		Folder    string `json:"folder"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := json.Unmarshal(out, &got); code != http.StatusOK || err != nil || !got.Cancelled || got.Folder != "" {
		t.Errorf("cancelled choose-folder: %d %s, want cancelled", code, out)
	}
}

// Any other failure is a 500 with osascript's reason.
func TestChooseFolderFailureSaysWhy(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ChooseFolder: true})
	s.SetFolderPicker(testharness.FolderPick{Fail: "Not authorized to send Apple events"})
	code, out := s.Post("/api/choose-folder", `{}`)
	if code != http.StatusInternalServerError || !strings.Contains(string(out), "Not authorized to send Apple events") {
		t.Errorf("failed choose-folder: %d %s, want 500 with the reason", code, out)
	}
}

// While a picker is open a second request is refused, and once it closes a new one can open.
func TestChooseFolderRefusesASecondPicker(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ChooseFolder: true})
	s.SetFolderPicker(testharness.FolderPick{Folder: "/Users/me/code/gears", Hold: true})
	first := make(chan int, 1)
	go func() {
		code, _ := s.Post("/api/choose-folder", `{}`)
		first <- code
	}()
	s.WaitFor("the picker to open", s.FolderPickerOpen)

	if code, out := s.Post("/api/choose-folder", `{}`); code != http.StatusConflict {
		t.Errorf("second choose-folder while one is open: %d %s, want 409", code, out)
	}
	s.ReleaseFolderPicker()
	if code := <-first; code != http.StatusOK {
		t.Errorf("first choose-folder: %d, want 200", code)
	}
	s.SetFolderPicker(testharness.FolderPick{Folder: "/Users/me/code/gears"})
	if code, out := s.Post("/api/choose-folder", `{}`); code != http.StatusOK {
		t.Errorf("choose-folder after the first closed: %d %s, want 200", code, out)
	}
}

// The config folder's picker names what it's for and shows hidden folders (config folders are dotfolders); the repo's
// picker, asked for by kind or by leaving the kind out, keeps its own prompt and hides them.
func TestChooseFolderKindSetsThePromptAndHiddenFolders(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ChooseFolder: true, Home: t.TempDir()})
	s.SetFolderPicker(testharness.FolderPick{Folder: "/Users/me/.claude-work"})
	for _, body := range []string{`{"kind":"config"}`, `{"kind":"repo"}`, `{}`} {
		if code, out := s.Post("/api/choose-folder", body); code != http.StatusOK {
			t.Fatalf("choose-folder %s: %d %s", body, code, out)
		}
	}
	runs := s.FolderPicks()
	if len(runs) != 3 {
		t.Fatalf("picker runs %q, want three", runs)
	}
	script := func(run []string) string { return strings.Join(run, "\n") }
	if c := script(runs[0]); !strings.Contains(c, `"Choose the account's Claude config folder"`) || !strings.Contains(c, "with invisibles") {
		t.Errorf("config picker %q: want the config prompt with invisibles", runs[0])
	}
	for _, run := range runs[1:] {
		if c := script(run); !strings.Contains(c, `"Choose the repo's folder"`) || strings.Contains(c, "invisibles") {
			t.Errorf("repo picker %q: want the repo prompt without invisibles", run)
		}
	}
	if code, out := s.Post("/api/choose-folder", `{"kind":"other"}`); code != http.StatusBadRequest {
		t.Errorf("choose-folder of an unknown kind: %d %s, want 400", code, out)
	}
}

// The config folder's picker opens at the typed folder when it exists, with a leading ~ for the home folder, and
// otherwise at the home folder.
func TestChooseConfigFolderStartsAtTheTypedFolderOrHome(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude-work"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := testharness.Start(t, testharness.Options{ChooseFolder: true, Home: home})
	s.SetFolderPicker(testharness.FolderPick{Folder: "/x"})
	cases := []struct{ start, want string }{
		{"~/.claude-work", filepath.Join(home, ".claude-work")},
		{filepath.Join(home, ".claude-work"), filepath.Join(home, ".claude-work")},
		{"", home},
		{"~/.claude-missing", home},
		{"~", home},
	}
	for i, c := range cases {
		s.Post("/api/choose-folder", `{"kind":"config","start":`+quote(c.start)+`}`)
		runs := s.FolderPicks()
		if len(runs) != i+1 {
			t.Fatalf("picker runs %q, want %d", runs, i+1)
		}
		if run := runs[i]; run[len(run)-1] != c.want {
			t.Errorf("start %q: picker opened with %q, want at %q", c.start, run, c.want)
		}
	}
}

// A repo Folder typed with a leading ~ opens the picker there too, and a missing folder at macOS's default (no
// starting folder argument).
func TestChooseRepoFolderExpandsTilde(t *testing.T) {
	testharness.Parallel(t)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "code", "widgets"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := testharness.Start(t, testharness.Options{ChooseFolder: true, Home: home})
	s.SetFolderPicker(testharness.FolderPick{Folder: "/x"})
	s.Post("/api/choose-folder", `{"kind":"repo","start":"~/code/widgets"}`)
	s.Post("/api/choose-folder", `{"kind":"repo","start":"~/code/missing"}`)
	runs := s.FolderPicks()
	if len(runs) != 2 {
		t.Fatalf("picker runs %q, want 2", runs)
	}
	if run := runs[0]; run[len(run)-1] != filepath.Join(home, "code", "widgets") {
		t.Errorf("~/code/widgets: picker opened with %q, want at the expanded folder", run)
	}
	if run := runs[1]; strings.HasPrefix(run[len(run)-1], "/") || strings.HasPrefix(run[len(run)-1], "~") {
		t.Errorf("~/code/missing: picker opened with %q, want no starting folder", run)
	}
}

// One picker at a time holds across kinds: while either is open, a request for the other is refused.
func TestChooseFolderOnePickerAcrossKinds(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ChooseFolder: true, Home: t.TempDir()})
	for _, kinds := range [][2]string{{"config", "repo"}, {"repo", "config"}} {
		s.SetFolderPicker(testharness.FolderPick{Folder: "/x", Hold: true})
		first := make(chan int, 1)
		go func() {
			code, _ := s.Post("/api/choose-folder", `{"kind":"`+kinds[0]+`"}`)
			first <- code
		}()
		s.WaitFor("the picker to open", s.FolderPickerOpen)
		if code, out := s.Post("/api/choose-folder", `{"kind":"`+kinds[1]+`"}`); code != http.StatusConflict {
			t.Errorf("%s picker while a %s one is open: %d %s, want 409", kinds[1], kinds[0], code, out)
		}
		s.ReleaseFolderPicker()
		if code := <-first; code != http.StatusOK {
			t.Errorf("first %s choose-folder: %d, want 200", kinds[0], code)
		}
	}
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
