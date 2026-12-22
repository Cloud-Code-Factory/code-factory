package config_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

const modelRepos = `"repos": [{"name": "acme/widgets", "folder": "/tmp"}, {"name": "acme/gears", "folder": "/tmp", "model": "opus"}]`

func modelOf(t *testing.T, c *config.Config, name string) string {
	t.Helper()
	r, ok := c.Repo(name)
	if !ok {
		t.Fatalf("no repo %s", name)
	}
	return c.ModelFor(r)
}

// The default model is Opus until set. A repo with no model of its own follows it, later changes included; a pinned
// one doesn't move. Both survive an edit of something else, a reload and a restart.
func TestModels(t *testing.T) {
	path := writeConfig(t, `{`+modelRepos+`}`)
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string, c *config.Config, global, widgets, gears string) {
		t.Helper()
		if g, w, p := c.GlobalModel(), modelOf(t, c, "acme/widgets"), modelOf(t, c, "acme/gears"); g != global || w != widgets || p != gears {
			t.Errorf("%s: default %s, widgets %s, gears %s; want %s, %s, %s", when, g, w, p, global, widgets, gears)
		}
	}
	check("not set", c, "opus", "opus", "opus")
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "defaultModel") {
		t.Errorf("loading wrote a default model: %s", b)
	}
	if err := c.SetDefaultModel("sonnet"); err != nil {
		t.Fatal(err)
	}
	check("default sonnet", c, "sonnet", "sonnet", "opus")
	if _, err := c.UpdateRepo("acme/widgets", func(r *config.Repo) error { r.SessionsAtOnce = 3; return nil }); err != nil {
		t.Fatal(err)
	}
	impl := 3
	if err := c.SetMachine(nil, &impl); err != nil {
		t.Fatal(err)
	}
	check("after other edits", c, "sonnet", "sonnet", "opus")
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	check("after a restart", again, "sonnet", "sonnet", "opus")

	if err := again.SetDefaultModel("opus"); err != nil {
		t.Fatal(err)
	}
	if _, err := again.UpdateRepo("acme/gears", func(r *config.Repo) error { r.Model = "sonnet"; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	check("after a reload", c, "opus", "opus", "sonnet")
}

// A model that is neither opus nor sonnet is refused, naming its field, in the file and in an edit, which then
// changes nothing.
func TestAnUnknownModelIsInvalid(t *testing.T) {
	var invalid config.Invalid
	for body, field := range map[string]string{
		`{"repos": [], "defaultModel": "haiku"}`:                                       "defaultModel",
		`{"repos": [{"name": "acme/widgets", "folder": "/tmp", "model": "opus-4-1"}]}`: "repo acme/widgets: model",
	} {
		if _, err := config.Load(writeConfig(t, body)); !errors.As(err, &invalid) || !strings.Contains(err.Error(), field+" is ") {
			t.Errorf("%s: %v", body, err)
		}
	}
	c, err := config.Load(writeConfig(t, `{`+modelRepos+`, "defaultModel": "sonnet"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"", "haiku"} {
		if err := c.SetDefaultModel(m); !errors.As(err, &invalid) || !strings.Contains(err.Error(), "defaultModel") {
			t.Errorf("default model %q: %v", m, err)
		}
	}
	if c.GlobalModel() != "sonnet" {
		t.Errorf("a refused edit changed the default model to %s", c.GlobalModel())
	}
}
