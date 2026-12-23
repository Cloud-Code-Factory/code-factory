// Package notify sends the operator a notification when a job or a Claude terminal starts waiting on them, a job fails,
// or a new device signs in. Inside Code Factory.app it posts as the app (UNUserNotificationCenter), and a click opens the console; elsewhere
// it goes through osascript. Fanout hands the same notifications to the devices' push notifications as well
// (internal/push, ADR 0008).
package notify

import (
	"context"
	"log/slog"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// Notifier shows a notification; at is where a click on it goes. Tests put a fake osascript first on PATH.
type Notifier interface {
	Notify(ctx context.Context, title, body string, at Target) error
}

// Target is where a click on a notification takes you: a job's or a blank terminal's window in the console, or (the zero
// Target) the console itself.
type Target struct {
	Job      string // the job's ID
	Terminal string // the blank terminal's ID
}

// URL is the link a click on a notification opens: console (the console's link, its token in the fragment) with the
// window's route after the token (#token=…&/job/<id>), as the menu bar's Settings… link carries #/settings, so the page
// takes the token and then shows the window. The ID is escaped as the page's encodeURIComponent does.
func (t Target) URL(console string) string {
	route := t.route()
	if route == "" {
		return console
	}
	base, frag, ok := strings.Cut(console, "#")
	if !ok || frag == "" {
		return base + "#" + route
	}
	return base + "#" + frag + "&" + route
}

// route is the page's route for a window: /job/<key>, the key escaped as the page's encodeURIComponent does; "" for the
// console. A job's key is its ID, a blank terminal's term:<id>, as the page keys their windows.
func (t Target) route() string {
	key := t.Job
	if t.Terminal != "" {
		key = "term:" + t.Terminal
	}
	if key == "" {
		return ""
	}
	return "/job/" + strings.ReplaceAll(url.QueryEscape(key), "+", "%20")
}

// Path is where a tap on a push notification goes, on the console's own origin: /#/job/<key> for a window, / for the
// console. A device whose passkey session ended signs in at /login first and then lands there.
func (t Target) Path() string {
	route := t.route()
	if route == "" {
		return "/"
	}
	return "/#" + route
}

// Fanout is the one list of notifications' channels: each notification shows on Primary (this Mac) and goes to each
// of Others (the devices' push notifications) as well. Others run on their own, so one that fails or hangs never
// delays the Mac's notification, or the job that raised it; their errors are logged.
type Fanout struct {
	Primary Notifier
	Others  []Notifier
}

func (f Fanout) Notify(ctx context.Context, title, body string, at Target) error {
	for _, o := range f.Others {
		go func() {
			if err := o.Notify(context.WithoutCancel(ctx), title, body, at); err != nil {
				slog.Warn("notification", "title", title, "error", err.Error())
			}
		}()
	}
	if f.Primary == nil {
		return nil
	}
	return f.Primary.Notify(ctx, title, body, at)
}

// ForApp is the notifier to use: Code Factory's own notifications when this process runs inside an app bundle
// (macOS, built with cgo), where onClick gets a click's Target; otherwise osascript, whose clicks go to Script Editor.
func ForApp(onClick func(Target)) Notifier {
	if n, ok := native(onClick); ok {
		return n
	}
	return OSAScript{}
}

// OSAScript notifies through macOS's osascript (Bin, "osascript" on PATH by default). The title and body go in as
// arguments, never into the script's text, so nothing a session wrote can run as AppleScript. A click can't reach
// code-factory: macOS counts the notification as Script Editor's.
type OSAScript struct{ Bin string }

func (o OSAScript) Notify(ctx context.Context, title, body string, _ Target) error {
	bin := o.Bin
	if bin == "" {
		bin = "osascript"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, "-e", "on run argv", "-e",
		"display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", title, body).Run()
}
