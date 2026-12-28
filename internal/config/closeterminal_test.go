package config_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Closing a terminal asks first unless the file says not to. The choice survives an edit of something else, a reload
// and a restart, and false leaves the field out of the file.
func TestSkipCloseTerminalConfirm(t *testing.T) {
	path := writeConfig(t, `{"repos": []}`)
	load := func() *config.Config {
		t.Helper()
		c, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	inFile := func(want bool) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(b), `"skipCloseTerminalConfirm": true`); got != want {
			t.Errorf("in the file: %v, want %v: %s", got, want, b)
		}
	}
	c := load()
	if c.SkipsCloseTerminalConfirm() {
		t.Error("not set, it doesn't ask")
	}
	if err := c.SetSkipCloseTerminalConfirm(true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetDefaultModel("sonnet"); err != nil {
		t.Fatal(err)
	}
	inFile(true)
	again := load()
	if !c.SkipsCloseTerminalConfirm() || !again.SkipsCloseTerminalConfirm() {
		t.Error("set, it asks after another edit or a restart")
	}
	if err := again.SetSkipCloseTerminalConfirm(false); err != nil {
		t.Fatal(err)
	}
	inFile(false)
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "skipCloseTerminalConfirm") {
		t.Errorf("false is written: %s", b)
	}
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	if c.SkipsCloseTerminalConfirm() {
		t.Error("set back, it doesn't ask after a reload")
	}
}
