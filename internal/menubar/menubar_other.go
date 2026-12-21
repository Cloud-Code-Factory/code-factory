//go:build !darwin

package menubar

import (
	"log/slog"
	"os"
)

// Run is macOS only.
func Run(App) {
	slog.Error("the menu bar app runs on macOS only: start it without -menubar")
	os.Exit(1)
}
