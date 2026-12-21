package state

import (
	"path/filepath"
	"testing"
)

// Whether you were asked about Open at login is kept in the state file: once asked, a restart still knows.
func TestLoginItemAskedIsKeptInTheStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.LoginItemAsked() {
		t.Fatal("asked before anyone asked")
	}
	if err := s.SetLoginItemAsked(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.LoginItemAsked() {
		t.Error("the state file forgot the ask")
	}
}
