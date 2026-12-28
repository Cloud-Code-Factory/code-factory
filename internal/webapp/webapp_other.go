//go:build !darwin || !cgo

package webapp

// terminate does nothing: finding the installed console is for macOS (and needs cgo).
func terminate(string) bool { return true }
