// Package menubar is code-factory as a macOS menu bar app: an icon whose title counts the jobs and Claude terminals waiting on you, a menu
// listing them, Open console, Settings…, Show log, Check for updates… and Quit. The server runs as it does from a terminal; the menu only
// watches it.
package menubar

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
)

// Waiting is a job or a Claude terminal in Needs you, as the menu lists it.
type Waiting struct {
	Terminal bool // a Claude terminal, not a job
	Name     string
	Repo     string
	Why      string
}

// App is what the menu shows and does.
type App struct {
	// Start starts the server and returns the console's link (token included), what waits on you now, and serve,
	// which runs until ctx ends. An error is shown in the menu, which then offers only Quit; with Running set the
	// server is already up (another code-factory), and the menu opens that one's console instead.
	Start func() (Started, error)
	// Every is how often the menu reads the Needs you list.
	Every time.Duration
	// Open opens a link in the browser.
	Open func(url string) error
	// Version is code-factory's version, shown on a line of its own.
	Version string
	// ShowLog opens code-factory's log (<dir>/code-factory.log) in Console.app; nil when the log file couldn't be
	// opened, which disables Show log.
	ShowLog func() error
	// Confirm asks a yes-or-no question (Rotate remote token…); false is no. Nil: nothing that needs asking is done.
	Confirm func(title, message string) bool
	// Copy puts text on the clipboard (Copy remote link).
	Copy func(text string) error
	// CloseConsole asks the console installed as an app from url, the console's link, to quit, without waiting for it
	// (quit.go). Nil: Quit leaves it open.
	CloseConsole func(url string) error
	// LoginItem is Open at login (loginitem.go); nil outside Code Factory.app, where the menu has no such item.
	LoginItem *LoginItem
	// Ask asks a question with two answers in a macOS dialog: true for yes; an error when it couldn't be shown.
	Ask func(title, message, yes, no string) (bool, error)
}

// canShowLog is whether the Show log item is enabled: there is a log file to show.
func (a App) canShowLog() bool { return a.ShowLog != nil }

// showLog is the Show log click: a failure is logged, and the menu and the server carry on.
func (a App) showLog() {
	if a.ShowLog == nil {
		return
	}
	if err := a.ShowLog(); err != nil {
		slog.Error("show log", "error", err.Error())
	}
}

// menuState is what the menu shows once Start has answered: the status line and the menu bar's title ("" leaves
// them to the Needs you list), and whether Open console and Show log are enabled. Console is whether the console
// opens in the browser right away, as Open console does: the setup wizard is due in a server this process serves.
type menuState struct {
	Status, Title string
	Open, Log     bool
	Console       bool
}

// menuAfterStart is the menu once Start answered st or err: running, "Running already" (another code-factory's
// console) or "Didn't start". Show log works in every state, "Didn't start" above all: the log is where to see why.
func (a App) menuAfterStart(st Started, err error) menuState {
	switch {
	case err != nil:
		return menuState{Status: "Didn't start: " + err.Error(), Title: "!", Log: a.canShowLog()}
	case st.Running:
		return menuState{Status: "Running already (another Code Factory)", Open: true, Log: a.canShowLog()}
	}
	return menuState{Open: true, Log: a.canShowLog(), Console: st.Setup}
}

// Started is a server Start started, or found running.
type Started struct {
	URL     string
	Waiting func() []Waiting
	Serve   func(ctx context.Context) error
	Running bool // another code-factory serves URL: nothing to serve here, nothing to watch
	// Proven is asked, with Running, each time before URL, which carries the folder's token, is opened: an error when
	// what has the address now doesn't prove it is that code-factory. nil: this process serves URL.
	Proven func() error
	// Setup is that Code Factory.app started with no config file, so the setup wizard is due: the console opens in the
	// browser once the server serves, as Open console does, since the app has no window or Dock icon to show.
	Setup bool
	// Remote is remote access's hooks (ADR 0003), from the server in this process, never through the page's API;
	// nil when another code-factory runs (that one's menu bar turns its remote access).
	Remote *Remote
	// LoginAsk is the one-time Open at login question's record (loginitem.go); nil when another code-factory runs.
	LoginAsk *LoginAsk
	// Updates is Check for updates… and Update to vX.Y.Z (updates.go): this server's update check and upgrade, or,
	// with Running, the other code-factory's through its API (UpdatesThrough). nil: the item is disabled.
	Updates *Updates
}

// openLink opens url, the console's link or one to a page of it, once what has its address is known to be code-factory.
func (a App) openLink(st Started, url string) error {
	if st.Proven != nil {
		if err := st.Proven(); err != nil {
			return err
		}
	}
	return a.Open(url)
}

// title is the menu bar's text beside the icon: the count of what waits on you, or nothing.
func title(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// line is a waiting job's or terminal's menu line.
func line(w Waiting) string {
	s := w.Name
	if w.Repo != "" {
		s = w.Repo + ": " + s
	}
	if w.Why != "" {
		s += " (" + w.Why + ")"
	}
	return s
}

// semver matches a version that is a number: 1.2.3, or git describe's 1.2.3-4-gabc. Not a commit like 1a2b3c4.
var semver = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+([-+].*)?$`)

// versionLine is the menu's version line: "Code Factory v1.2.3", or the version as it is when it isn't a number
// (dev, a commit).
func versionLine(v string) string {
	if semver.MatchString(v) {
		v = "v" + v
	}
	return "Code Factory " + v
}

// header is the line above what waits: "1 job needs you", "2 terminals need you", or with both "3 jobs and terminals
// need you".
func header(w []Waiting) string {
	terms := 0
	for _, x := range w {
		if x.Terminal {
			terms++
		}
	}
	one, many := "job", "jobs"
	switch {
	case len(w) == 0:
		return "Nothing needs you"
	case terms == len(w):
		one, many = "terminal", "terminals"
	case terms > 0:
		many = "jobs and terminals"
	}
	if len(w) == 1 {
		return "1 " + one + " needs you"
	}
	return fmt.Sprintf("%d %s need you", len(w), many)
}

// maxLines is how many waiting jobs and terminals the menu lists; one more line says how many it left out.
const maxLines = 10

// lines are the menu's maxLines+1 lines for w: a line each, "…and N more" past maxLines, "" for a hidden line.
func lines(w []Waiting) []string {
	out := make([]string, maxLines+1)
	for i, j := range w {
		if i == maxLines {
			out[i] = fmt.Sprintf("…and %d more", len(w)-maxLines)
			break
		}
		out[i] = line(j)
	}
	return out
}

// settingsRoute is the console's address for its Settings modal, in the fragment after the token.
const settingsRoute = "/settings"

// settingsURL is the link that opens the console with Settings open: the console's link with the route after its
// token (#token=…&/settings), so the page still takes the token and then shows #/settings.
func settingsURL(console string) string { return routeURL(console, settingsRoute) }

// routeURL is the console's link with route after its token.
func routeURL(console, route string) string {
	base, frag, ok := strings.Cut(console, "#")
	if !ok || frag == "" {
		return base + "#" + route
	}
	return base + "#" + frag + "&" + route
}
