package config

import (
	"fmt"
	"time"
)

// DefaultNightHours are the hours turning night hours on fills in.
var DefaultNightHours = NightHours{From: "22:00", To: "07:00"}

// clockLayout is a time of day in night hours.
const clockLayout = "15:04"

// normalize checks h and writes its times as HH:MM.
func (h *NightHours) normalize() error {
	for _, f := range []struct {
		name string
		at   *string
	}{{"from", &h.From}, {"to", &h.To}} {
		t, err := time.Parse(clockLayout, *f.at)
		if err != nil {
			return Invalid{fmt.Sprintf("night hours: %s is %q, not a time of day such as 22:00", f.name, *f.at)}
		}
		*f.at = t.Format(clockLayout)
	}
	if h.From == h.To {
		return Invalid{fmt.Sprintf("night hours start and end at %s: give two different times", h.From)}
	}
	return nil
}

// Has is whether now, in its own zone, is in the hours. h is normalized, so its times compare as text.
func (h NightHours) Has(now time.Time) bool {
	at := now.Format(clockLayout)
	if h.From < h.To {
		return h.From <= at && at < h.To
	}
	return h.From <= at || at < h.To
}

// WallDisplayNightHours are the night hours set, nil while they are off.
func (c *Config) WallDisplayNightHours() *NightHours {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.NightHours == nil {
		return nil
	}
	h := *c.NightHours
	return &h
}

// SetNightHours sets the night hours, or turns them off with nil (see Update).
func (c *Config) SetNightHours(h *NightHours) error {
	return c.Update(func(next *Config) error {
		next.NightHours = h
		return nil
	})
}
