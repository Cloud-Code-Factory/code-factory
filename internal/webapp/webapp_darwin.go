//go:build darwin && cgo

package webapp

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>

// cfwaTerminate asks the running apps with the bundle identifier to quit; 0 when one's request couldn't be sent.
// Through AppKit, not AppleScript, for which macOS may ask the user to allow controlling another app.
static int cfwaTerminate(const char *bundleID) {
	@autoreleasepool {
		int ok = 1;
		for (NSRunningApplication *app in [NSRunningApplication runningApplicationsWithBundleIdentifier:@(bundleID)]) {
			if (![app terminate] && !app.terminated) {
				ok = 0;
			}
		}
		return ok;
	}
}
*/
import "C"

import "unsafe"

// terminate asks the apps running with bundleID to quit: true when each was asked, or none runs.
func terminate(bundleID string) bool {
	id := C.CString(bundleID)
	defer C.free(unsafe.Pointer(id))
	return C.cfwaTerminate(id) != 0
}
