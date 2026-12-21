//go:build !darwin || !cgo

package resources

import "errors"

// machine has no figures off macOS (or without cgo): the console shows none.
func machine() (Reading, error) { return Reading{}, errors.New("no machine figures on this build") }

// pressure can't be read off macOS (or without cgo): unknown.
func pressure() (string, error) { return "", ErrNoPressure }
