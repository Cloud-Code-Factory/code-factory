package refusals

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeT records whether Check failed, so a test can check a mismatch fails without failing itself.
type fakeT struct {
	testing.TB
	failed string
}

func (f *fakeT) Helper()                        {}
func (f *fakeT) Errorf(format string, a ...any) { f.failed = format }
func (f *fakeT) Fatalf(format string, a ...any) { f.failed = format }

func TestCheckComparesWithTheRecording(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stopNotRunning.json"), []byte("{\n  \"status\": 409,\n  \"error\": \"job w isn't running: it's stopped\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	same := &fakeT{TB: t}
	check(same, dir, false, "stopNotRunning", 409, []byte(`{"error":"job w isn't running: it's stopped"}`+"\n"))
	if same.failed != "" {
		t.Errorf("the same refusal failed: %s", same.failed)
	}
	for name, tc := range map[string]struct {
		code int
		body string
	}{
		"another sentence": {409, `{"error":"job w isn't running"}`},
		"another status":   {400, `{"error":"job w isn't running: it's stopped"}`},
		"no error":         {409, `{}`},
	} {
		ft := &fakeT{TB: t}
		check(ft, dir, false, "stopNotRunning", tc.code, []byte(tc.body))
		if ft.failed == "" {
			t.Errorf("%s: no failure", name)
		}
	}
	missing := &fakeT{TB: t}
	check(missing, dir, false, "nope", 409, []byte(`{"error":"x"}`))
	if missing.failed == "" {
		t.Error("no recording: no failure")
	}
}

func TestCheckWritesTheRecordingUnderUpdate(t *testing.T) {
	dir := t.TempDir()
	ft := &fakeT{TB: t}
	check(ft, dir, true, "stopNotRunning", 409, []byte(`{"error":"job w isn't running: it's \"stopped\""}`))
	if ft.failed != "" {
		t.Fatalf("update failed: %s", ft.failed)
	}
	b, err := os.ReadFile(filepath.Join(dir, "stopNotRunning.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"status\": 409,\n  \"error\": \"job w isn't running: it's \\\"stopped\\\"\"\n}\n"
	if string(b) != want {
		t.Errorf("recording:\n%s\nwant:\n%s", b, want)
	}
	again := &fakeT{TB: t}
	check(again, dir, false, "stopNotRunning", 409, []byte(`{"error":"job w isn't running: it's \"stopped\""}`))
	if again.failed != "" {
		t.Errorf("the written recording doesn't match: %s", again.failed)
	}
}

// A value a test can't fix, such as its temp folder, is replaced before the sentence is compared or recorded.
func TestCheckReplacesWhatChangesEachRun(t *testing.T) {
	dir := t.TempDir()
	ft := &fakeT{TB: t}
	check(ft, dir, true, "notACheckout", 400, []byte(`{"error":"/tmp/x123/repo isn't a git checkout"}`), "/tmp/x123", "/code")
	again := &fakeT{TB: t}
	check(again, dir, false, "notACheckout", 400, []byte(`{"error":"/tmp/y456/repo isn't a git checkout"}`), "/tmp/y456", "/code")
	if ft.failed != "" || again.failed != "" {
		t.Fatalf("failed: %q %q", ft.failed, again.failed)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "notACheckout.json")); !strings.Contains(string(b), `"/code/repo isn't a git checkout"`) {
		t.Errorf("recording: %s", b)
	}
}

// A refusal that isn't one (a 2xx) is no recording.
func TestCheckFailsOnSuccess(t *testing.T) {
	ft := &fakeT{TB: t}
	check(ft, t.TempDir(), true, "ok", 200, []byte(`{"error":"x"}`))
	if ft.failed == "" {
		t.Error("a 200 was recorded")
	}
}

func TestTheFolderIsTheConsoles(t *testing.T) {
	dir, err := folder()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.ToSlash(dir), "web/src/test/refusals") {
		t.Errorf("folder: %s", dir)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Error(err)
	}
}
