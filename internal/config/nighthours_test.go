package config_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

func TestNightHoursHave(t *testing.T) {
	over, within := config.NightHours{From: "22:00", To: "07:00"}, config.NightHours{From: "01:30", To: "05:00"}
	for _, c := range []struct {
		h    config.NightHours
		at   string
		want bool
	}{
		{over, "21:59", false}, {over, "22:00", true}, {over, "23:59", true}, {over, "00:00", true}, {over, "06:59", true},
		{over, "07:00", false}, {over, "12:00", false},
		{within, "01:29", false}, {within, "01:30", true}, {within, "04:59", true}, {within, "05:00", false}, {within, "23:00", false},
	} {
		at, err := time.Parse("15:04", c.at)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.h.Has(at); got != c.want {
			t.Errorf("%s to %s at %s: %t", c.h.From, c.h.To, c.at, got)
		}
	}
}

// Equal times are refused with the time as the console writes times, whatever form the config file keeps.
func TestEqualNightHoursAreRefusedWithAMOrPM(t *testing.T) {
	cfg, err := config.Load(write(t, map[string]any{"repos": []any{}}))
	if err != nil {
		t.Fatal(err)
	}
	for at, says := range map[string]string{"00:00": "12:00 AM", "9:05": "9:05 AM", "12:00": "12:00 PM", "23:30": "11:30 PM"} {
		want := "night hours start and end at " + says + ": give two different times"
		if err := cfg.SetNightHours(&config.NightHours{From: at, To: at}); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", at, err, want)
		}
	}
}

// Night hours are off until set, are kept in the file, and come through another edit, a reload and a restart.
func TestNightHoursAreKept(t *testing.T) {
	path := write(t, map[string]any{"repos": []any{}})
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.WallDisplayNightHours(); h != nil {
		t.Fatalf("a config without them has %+v", h)
	}
	if err := cfg.SetNightHours(&config.NightHours{From: "9:05", To: "10:00"}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetDefaultModel("sonnet"); err != nil {
		t.Fatal(err)
	}
	check := func(cfg *config.Config) {
		t.Helper()
		if h := cfg.WallDisplayNightHours(); h == nil || *h != (config.NightHours{From: "09:05", To: "10:00"}) {
			t.Errorf("night hours %+v", h)
		}
	}
	check(cfg)
	if err := cfg.Reload(); err != nil {
		t.Fatal(err)
	}
	check(cfg)
	again, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	check(again)
	if err := cfg.SetNightHours(nil); err != nil {
		t.Fatal(err)
	}
	if again, err = config.Load(path); err != nil || cfg.WallDisplayNightHours() != nil || again.WallDisplayNightHours() != nil {
		t.Errorf("turned off: %+v, in the file %+v (%v)", cfg.WallDisplayNightHours(), again.WallDisplayNightHours(), err)
	}
}

func TestNightHoursThatAreRefused(t *testing.T) {
	cfg, err := config.Load(write(t, map[string]any{"repos": []any{}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []config.NightHours{{From: "22:00", To: "22:00"}, {From: "7:00", To: "07:00"}, {From: "24:00", To: "07:00"}, {From: "22:00"}, {From: "ten", To: "07:00"}} {
		var invalid config.Invalid
		if err := cfg.SetNightHours(&h); !errors.As(err, &invalid) || cfg.WallDisplayNightHours() != nil {
			t.Errorf("%+v: %v, held %+v", h, err, cfg.WallDisplayNightHours())
		}
	}
}
