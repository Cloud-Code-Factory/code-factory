// Package loginitem is Open at login: Code Factory.app registered as a macOS login item through SMAppService
// (macOS 13+), so it shows in System Settings › General › Login Items and is turned off there as well as here. Only
// the app does this: code-factory run from a terminal never registers anything.
package loginitem

// Status is the login item's status as macOS reports it now.
type Status string

const (
	Enabled          Status = "enabled"           // registered: the app opens at login
	NotRegistered    Status = "not registered"    // not registered, or turned off
	RequiresApproval Status = "requires approval" // registered, waiting for your approval in Login Items settings
	NotFound         Status = "not found"         // macOS can't find the app's service (an unsigned or moved build)
	Unsupported      Status = "unsupported"       // not on this platform or build
)

// Set makes the app a login item (on) or takes it out; taking out one that isn't registered does nothing.
func Set(on bool) error {
	if on {
		return Register()
	}
	if s := Current(); s == NotRegistered || s == NotFound {
		return nil
	}
	return Unregister()
}
