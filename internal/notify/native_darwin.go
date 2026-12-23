//go:build darwin && cgo

package notify

// Code Factory's own notifications, through UNUserNotificationCenter: they show with the app's name and icon, and a
// click comes back here (cfnClicked) rather than launching Script Editor. The center works only for a process with a
// bundle identifier (Code Factory.app); without one, native says so and ForApp falls back to osascript.
// The Go functions the Objective-C calls are in native_export_darwin.go: a file with //export can't define C.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework UserNotifications
#import <Foundation/Foundation.h>
#import <UserNotifications/UserNotifications.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

extern void cfnClicked(char *job, char *terminal);
extern void cfnDone(uintptr_t done, char *err);

@interface CFNDelegate : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation CFNDelegate
// Shown even while Code Factory is the active app.
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
       willPresentNotification:(UNNotification *)notification
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))handler {
	handler(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList |
		UNNotificationPresentationOptionSound);
}

// cfnInfo is the string under key in a notification's userInfo, "" when there is none.
static NSString *cfnInfo(UNNotificationResponse *response, NSString *key) {
	id v = response.notification.request.content.userInfo[key];
	return [v isKindOfClass:[NSString class]] ? v : @"";
}

// A click on the notification (not a dismissal): its job or terminal, or "" for the console.
- (void)userNotificationCenter:(UNUserNotificationCenter *)center
didReceiveNotificationResponse:(UNNotificationResponse *)response
         withCompletionHandler:(void (^)(void))handler {
	if ([response.actionIdentifier isEqualToString:UNNotificationDefaultActionIdentifier]) {
		NSString *job = cfnInfo(response, @"job"), *terminal = cfnInfo(response, @"terminal");
		cfnClicked((char *)job.UTF8String, (char *)terminal.UTF8String);
	}
	handler();
}
@end

static CFNDelegate *cfnDelegate; // the center holds its delegate weakly

static int cfnBundled(void) {
	@autoreleasepool {
		return NSBundle.mainBundle.bundleIdentifier != nil;
	}
}

static void cfnInstall(void) {
	cfnDelegate = [CFNDelegate new];
	UNUserNotificationCenter.currentNotificationCenter.delegate = cfnDelegate;
}

static char *cfnError(const char *what, NSError *err) {
	NSString *s = [NSString stringWithFormat:@"%s: %@", what, err.localizedDescription ?: @"unknown error"];
	return strdup(s.UTF8String);
}

static NSString *cfnString(const char *s) {
	return [NSString stringWithUTF8String:s] ?: @"";
}

// cfnPost asks for permission (macOS asks the operator once; after that it answers at once), then posts the
// notification; done (a cgo.Handle) gets the outcome. Title, body, job and terminal are data on the notification's content,
// never script.
static void cfnPost(const char *title, const char *body, const char *job, const char *terminal, uintptr_t done) {
	@autoreleasepool {
		NSString *t = cfnString(title), *b = cfnString(body), *j = cfnString(job), *term = cfnString(terminal);
		UNUserNotificationCenter *center = UNUserNotificationCenter.currentNotificationCenter;
		[center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
			completionHandler:^(BOOL granted, NSError *err) {
			if (err != nil) {
				cfnDone(done, cfnError("asking for permission to notify", err));
				return;
			}
			if (!granted) {
				cfnDone(done, strdup("notifications are off for Code Factory (System Settings > Notifications)"));
				return;
			}
			UNMutableNotificationContent *content = [UNMutableNotificationContent new];
			content.title = t;
			content.body = b;
			content.sound = UNNotificationSound.defaultSound;
			content.userInfo = @{@"job": j, @"terminal": term};
			UNNotificationRequest *req = [UNNotificationRequest requestWithIdentifier:NSUUID.UUID.UUIDString
				content:content trigger:nil];
			[center addNotificationRequest:req withCompletionHandler:^(NSError *err) {
				cfnDone(done, err != nil ? cfnError("posting the notification", err) : NULL);
			}];
		}];
	}
}
*/
import "C"

import (
	"context"
	"runtime/cgo"
	"strings"
	"sync"
	"unsafe"
)

var (
	installOnce sync.Once
	clickMu     sync.Mutex
	onClick     func(Target) // the last native call's
)

// native is the notification center's notifier, when this process has a bundle identifier (Code Factory.app); a
// click calls click with the notification's Target. The center's delegate is set once; a later call replaces click.
func native(click func(Target)) (Notifier, bool) {
	if C.cfnBundled() == 0 {
		return nil, false
	}
	clickMu.Lock()
	onClick = click
	clickMu.Unlock()
	installOnce.Do(func() { C.cfnInstall() })
	return center{}, true
}

// clicked is a click on one of our notifications, from the delegate (on AppKit's thread: the handler runs apart).
func clicked(t Target) {
	clickMu.Lock()
	f := onClick
	clickMu.Unlock()
	if f != nil {
		go f(t)
	}
}

// offForTheApp is cfnPost's error when you turned Code Factory's notifications off.
const offForTheApp = "notifications are off for Code Factory (System Settings > Notifications)"

// center posts through UNUserNotificationCenter.
type center struct{}

func (center) Notify(ctx context.Context, title, body string, at Target) error {
	done := make(chan error, 1)
	h := cgo.NewHandle(done)
	cs := func(s string) *C.char { return C.CString(strings.ToValidUTF8(s, "\uFFFD")) }
	t, b, j, term := cs(title), cs(body), cs(at.Job), cs(at.Terminal)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(b))
	defer C.free(unsafe.Pointer(j))
	defer C.free(unsafe.Pointer(term))
	C.cfnPost(t, b, j, term, C.uintptr_t(h))
	select {
	case err := <-done:
		if err != nil && err.Error() != offForTheApp {
			// The center wouldn't take it (an unsigned build, say): osascript still shows it, its click going to
			// Script Editor, rather than nothing at all. Notifications you turned off stay off.
			if oerr := (OSAScript{}).Notify(ctx, title, body, at); oerr == nil {
				return nil
			}
		}
		return err
	case <-ctx.Done():
		return ctx.Err() // done still gets the outcome, and frees the handle
	}
}
