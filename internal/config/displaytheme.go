package config

import "fmt"

// The themes the wall displays can have, but for matching each screen's device.
const (
	ThemeLight = "light"
	ThemeDark  = "dark"
)

// checkDisplayTheme refuses a theme no wall display can have.
func checkDisplayTheme(theme string) error {
	if theme != "" && theme != ThemeLight && theme != ThemeDark {
		return Invalid{fmt.Sprintf("wallDisplayTheme is %q, not %s or %s", theme, ThemeLight, ThemeDark)}
	}
	return nil
}

// DisplayTheme is the wall displays' theme, ThemeLight or ThemeDark; "": each matches its device.
func (c *Config) DisplayTheme() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.WallDisplayTheme
}

// SetDisplayTheme sets the wall displays' theme, "" to match each one's device (see Update).
func (c *Config) SetDisplayTheme(theme string) error {
	return c.Update(func(next *Config) error {
		next.WallDisplayTheme = theme
		return nil
	})
}
