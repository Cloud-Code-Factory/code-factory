package config_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// The wall displays match their devices until a theme is set, which is kept in the file and comes through another edit, a
// reload and a restart; one that isn't light or dark is refused, in the file too.
func TestTheWallDisplaysThemeIsKept(t *testing.T) {
	path := write(t, map[string]any{"repos": []any{}})
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := func(when, theme string) {
		t.Helper()
		again, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if got, kept := cfg.DisplayTheme(), again.DisplayTheme(); got != theme || kept != theme {
			t.Errorf("%s: %q, in the file %q, want %q", when, got, kept, theme)
		}
	}
	want("not set", "")
	if err := errors.Join(cfg.SetDisplayTheme(config.ThemeDark), cfg.SetDefaultModel("sonnet"), cfg.Reload()); err != nil {
		t.Fatal(err)
	}
	want("dark", "dark")
	for _, theme := range []string{"sepia", "device"} {
		var invalid config.Invalid
		if err := cfg.SetDisplayTheme(theme); !errors.As(err, &invalid) {
			t.Errorf("%s: %v", theme, err)
		}
	}
	want("after what was refused", "dark")
	if err := cfg.SetDisplayTheme(""); err != nil {
		t.Fatal(err)
	}
	want("unset", "")
	if _, err := config.Load(write(t, map[string]any{"repos": []any{}, "wallDisplayTheme": "sepia"})); err == nil {
		t.Error("a file with an unknown theme loads")
	}
}

// A theme a development build kept with a worker is ignored, whatever it is, and is gone once the workers are written.
func TestAThemeKeptWithAWorkerIsIgnored(t *testing.T) {
	path := write(t, map[string]any{"repos": []any{}, "workers": []any{
		map[string]any{"alias": "pi", "sessionsAtOnce": 1, "wallDisplay": map[string]any{"link": "x", "theme": "sepia"}}}})
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if wk, _ := cfg.Worker("pi"); wk.WallDisplay == nil || wk.WallDisplay.Link != "x" || cfg.DisplayTheme() != "" {
		t.Errorf("%+v, the theme %q", wk.WallDisplay, cfg.DisplayTheme())
	}
	if err := cfg.SetWallDisplay("pi", &config.WallDisplay{Link: "y"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || strings.Contains(string(b), "theme") {
		t.Errorf("%s (%v)", b, err)
	}
}
