//go:build darwin && cgo

package loginitem

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework ServiceManagement
#import <Foundation/Foundation.h>
#import <ServiceManagement/ServiceManagement.h>
#include <stdlib.h>
#include <string.h>

// cfliStatus is SMAppService.mainAppService's status (SMAppServiceStatus), or -1 before macOS 13.
static int cfliStatus(void) {
	if (@available(macOS 13.0, *)) {
		@autoreleasepool {
			return (int)SMAppService.mainAppService.status;
		}
	}
	return -1;
}

static char *cfliError(const char *what, NSError *err) {
	NSString *s = [NSString stringWithFormat:@"%s: %@", what, err.localizedDescription ?: @"unknown error"];
	return strdup(s.UTF8String);
}

// cfliSet registers (on) or unregisters the app as a login item; NULL, or why not (freed by the caller).
static char *cfliSet(int on) {
	if (@available(macOS 13.0, *)) {
		@autoreleasepool {
			NSError *err = nil;
			SMAppService *svc = SMAppService.mainAppService;
			BOOL ok = on ? [svc registerAndReturnError:&err] : [svc unregisterAndReturnError:&err];
			return ok ? NULL : cfliError(on ? "registering the login item" : "unregistering the login item", err);
		}
	}
	return strdup("open at login needs macOS 13 or later");
}

static int cfliOpenSettings(void) {
	if (@available(macOS 13.0, *)) {
		[SMAppService openSystemSettingsLoginItems];
		return 1;
	}
	return 0;
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// Current is the login item's status now, read from SMAppService each time: it follows a change made in System
// Settings.
func Current() Status {
	switch C.cfliStatus() {
	case 0: // SMAppServiceStatusNotRegistered
		return NotRegistered
	case 1: // SMAppServiceStatusEnabled
		return Enabled
	case 2: // SMAppServiceStatusRequiresApproval
		return RequiresApproval
	case 3: // SMAppServiceStatusNotFound
		return NotFound
	}
	return Unsupported
}

func set(on int) error {
	msg := C.cfliSet(C.int(on))
	if msg == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(msg))
	return errors.New(C.GoString(msg))
}

// Register makes the app a login item: it opens when you log in (or waits for your approval in Login Items).
func Register() error { return set(1) }

// Unregister takes the app out of the login items.
func Unregister() error { return set(0) }

// OpenSettings opens System Settings › General › Login Items.
func OpenSettings() error {
	if C.cfliOpenSettings() == 0 {
		return errors.New("open at login needs macOS 13 or later")
	}
	return nil
}
