//go:build !darwin || !cgo

package notify

// native is macOS's notification center, which needs cgo: never here.
func native(func(Target)) (Notifier, bool) { return nil, false }
