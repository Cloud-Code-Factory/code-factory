package resources

import "errors"

// ErrNoPressure is a build with no memory pressure to read at all (not macOS, or no cgo): lasting and expected, not
// a failed read.
var ErrNoPressure = errors.New("no memory pressure on this build")

// Pressure reads this machine's memory pressure alone, without a process listing or CPU ticks: a single cheap read,
// which the scheduler makes on every pass (the memory pause). An error is an unknown pressure ("").
func Pressure() (string, error) { return pressure() }

// pressureName is kern.memorystatus_vm_pressure_level's value as a name: 1 normal, 2 warn, 4 critical; anything else,
// a failed read among them (-1), is unknown ("").
func pressureName(level int) string {
	switch level {
	case 1:
		return PressureNormal
	case 2:
		return PressureWarn
	case 4:
		return PressureCritical
	}
	return ""
}
