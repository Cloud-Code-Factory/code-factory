//go:build !darwin || !cgo

package loginitem

import "errors"

var errUnsupported = errors.New("open at login works only in Code Factory.app on macOS")

// Current is Unsupported: login items are macOS's (and need cgo).
func Current() Status { return Unsupported }

// Register is unsupported here.
func Register() error { return errUnsupported }

// Unregister is unsupported here.
func Unregister() error { return errUnsupported }

// OpenSettings is unsupported here.
func OpenSettings() error { return errUnsupported }
