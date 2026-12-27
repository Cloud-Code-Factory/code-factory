package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// before is a state file as the version before jobs and blank terminals shared one record of a window wrote it: each
// kind of job and terminal, with a window, without, and with one still to end on its worker.
const before = `{
  "jobs": [
    {"id":"j1","repo":"acme/widgets","kind":"spec","numbers":[3],"name":"widgets-spec-3","account":"","status":"working",
     "worker":"mini","window":"@1","pane":"%1","claimed":true,"started":"2026-12-17T12:00:00Z"},
    {"id":"j2","repo":"acme/widgets","kind":"spec","numbers":[4],"name":"widgets-spec-4","account":"","status":"stopped",
     "worker":"mini","killOnReach":"@2","claimed":false,"started":"2026-12-17T12:00:00Z"},
    {"id":"j3","repo":"acme/widgets","kind":"spec","numbers":[5],"name":"widgets-spec-5","account":"","status":"merged",
     "claimed":false,"started":"2026-12-17T12:00:00Z"}
  ],
  "terminals": [
    {"id":"t1","repo":"acme/widgets","kind":"shell","name":"widgets-shell-t1","window":"@3","pane":"%3","created":"2026-12-17T12:00:00Z"},
    {"id":"t2","repo":"acme/widgets","kind":"claude","name":"widgets-triage-9","window":"","pane":"","created":"2026-12-17T12:00:00Z",
     "issue":9,"worktree":"/w/term-t2","branch":"code-factory/term-t2","base":"abc","worker":"mini","killOnReach":"@4"},
    {"id":"t3","repo":"acme/widgets","kind":"claude","name":"widgets-claude-t3","window":"","pane":"","created":"2026-12-17T12:00:00Z",
     "worktree":"/w/term-t3","branch":"code-factory/term-t3","base":"abc","worker":"mini","killOnReach":"unopened"}
  ]
}`

// A window's record is read from, and written to, the keys jobs and blank terminals always had, in place: a file of the
// version before loses nothing, and that version can read what is written.
func TestAWindowsRecordKeepsItsKeysInTheStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]WindowRecord{}
	for _, j := range s.Jobs() {
		got[j.ID] = j.WindowRecord
	}
	for _, x := range s.Terminals() {
		got[x.ID] = x.WindowRecord
	}
	want := map[string]WindowRecord{
		"j1": {Worker: "mini", Window: "@1", Pane: "%1"},
		"j2": {Worker: "mini", KillOnReach: "@2"},
		"j3": {},
		"t1": {Window: "@3", Pane: "%3"},
		"t2": {Worker: "mini", KillOnReach: "@4"},
		"t3": {Worker: "mini", KillOnReach: "unopened"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read %+v\nwant %+v", got, want)
	}

	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var was, is map[string]any
	if err := errors.Join(json.Unmarshal([]byte(before), &was), json.Unmarshal(b, &is)); err != nil {
		t.Fatal(err)
	}
	delete(is, "saved")
	if !reflect.DeepEqual(is, was) {
		t.Errorf("written:\n%v\nwant the same keys and values:\n%v", is, was)
	}
}
