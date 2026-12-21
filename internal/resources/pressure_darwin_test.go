//go:build darwin && cgo

package resources

import (
	"slices"
	"testing"
)

// On macOS the pressure alone reads as one of its names, as the machine's full reading does.
func TestPressureReadsAlone(t *testing.T) {
	p, err := Pressure()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains([]string{PressureNormal, PressureWarn, PressureCritical}, p) {
		t.Errorf("pressure %q", p)
	}
}
