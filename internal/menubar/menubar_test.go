package menubar

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"math"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
)

func TestTitleAndHeader(t *testing.T) {
	job, term := Waiting{Name: "a"}, Waiting{Name: "b", Terminal: true}
	for _, c := range []struct {
		waiting       []Waiting
		title, header string
	}{
		{nil, "", "Nothing needs you"},
		{[]Waiting{job}, "1", "1 job needs you"},
		{[]Waiting{job, job, job}, "3", "3 jobs need you"},
		{[]Waiting{term}, "1", "1 terminal needs you"},
		{[]Waiting{term, term}, "2", "2 terminals need you"},
		{[]Waiting{job, term, job}, "3", "3 jobs and terminals need you"},
	} {
		if got := title(len(c.waiting)); got != c.title {
			t.Errorf("title of %+v = %q, want %q", c.waiting, got, c.title)
		}
		if got := header(c.waiting); got != c.header {
			t.Errorf("header of %+v = %q, want %q", c.waiting, got, c.header)
		}
	}
}

func TestLines(t *testing.T) {
	w := []Waiting{{Name: "#12 Fix login", Repo: "app", Why: "a permission prompt"}, {Name: "#13"}}
	got := lines(w)
	if len(got) != maxLines+1 || got[0] != "app: #12 Fix login (a permission prompt)" || got[1] != "#13" || got[2] != "" {
		t.Fatalf("lines = %q", got)
	}
	var many []Waiting
	for i := range maxLines + 3 {
		many = append(many, Waiting{Name: fmt.Sprint(i)})
	}
	got = lines(many)
	if got[maxLines-1] != fmt.Sprint(maxLines-1) || got[maxLines] != "…and 3 more" {
		t.Fatalf("lines past the cap = %q", got[maxLines-1:])
	}
}

// decodeIcon decodes an icon's PNG and checks it is 18 points @2x.
func decodeIcon(t *testing.T, name string, b []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("%s isn't a PNG: %v", name, err)
	}
	if r := img.Bounds(); r.Dx() != iconSize || r.Dy() != iconSize {
		t.Fatalf("%s is %dx%d, want 36x36 (18pt @2x)", name, r.Dx(), r.Dy())
	}
	return img
}

// pixel is img's color at (x,y), not premultiplied.
func pixel(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

// The plain robot is a template image: black ink (any opacity) on clear, which macOS tints for the menu bar. The
// robot has a head, eyes cut out of it, and an antenna above it.
func TestPlainIconIsATemplate(t *testing.T) {
	img := decodeIcon(t, "the plain icon", plainIcon())
	inked := 0
	for y := range iconSize {
		for x := range iconSize {
			c := pixel(img, x, y)
			if c.A != 0 && (c.R != 0 || c.G != 0 || c.B != 0) {
				t.Fatalf("pixel (%d,%d) is %v: a template holds only black and clear", x, y, c)
			}
			if c.A != 0 {
				inked++
			}
		}
	}
	alpha := func(x, y int) uint8 { return pixel(img, x, y).A }
	if alpha(18, 31) != 255 || alpha(13, 19) != 0 || alpha(22, 19) != 0 || alpha(18, 4) != 255 || alpha(1, 1) != 0 {
		t.Fatal("the plain icon isn't a robot: head filled, eyes clear, antenna inked, corners clear")
	}
	if inked < 300 {
		t.Fatalf("only %d pixels inked", inked)
	}
}

// The dotted robot carries the favicon's amber dot in its bottom-right corner, outlined so it shows on any menu bar;
// the robot itself is black with white eyes and a white outline, readable on a light bar and a dark one.
func TestDottedIconHasTheAmberDot(t *testing.T) {
	img := decodeIcon(t, "the dotted icon", dottedIcon())
	at := func(x, y int) color.NRGBA { return pixel(img, x, y) }
	favicon := color.NRGBA{0xf5, 0xa6, 0x23, 0xff} // web/src/favicon.ts's #f5a623
	n := 0
	for y := 24; y < 36; y++ {
		for x := 24; x < 36; x++ {
			if at(x, y) == favicon {
				n++
			}
		}
	}
	if n < 40 {
		t.Fatalf("%d amber pixels in the bottom-right corner, want a dot", n)
	}
	for y := range 18 {
		for x := range 18 {
			if at(x, y) == favicon {
				t.Fatalf("amber at (%d,%d), outside the dot", x, y)
			}
		}
	}
	if c := at(13, 19); c.A != 255 || c.R < 200 {
		t.Errorf("an eye is %v, want white", c)
	}
	if c := at(10, 28); c.A != 255 || c.R != 0 {
		t.Errorf("the head is %v, want black", c)
	}
	if c := at(4, 12); c.A != 0 {
		t.Errorf("(4,12) is %v, want clear: only the robot's outline is white", c)
	}
}

// The icon follows the waiting count and remote access: the amber dot with any waiting, the remote indicator while
// remote is on, and it is set again only when either changes.
func TestIconSwitch(t *testing.T) {
	var s iconSwitch
	for i, c := range []struct {
		n              int
		remote         bool
		dotted, change bool
	}{
		{0, false, false, true}, {0, false, false, false}, {2, false, true, true}, {3, false, true, false},
		{1, true, true, true}, {1, true, true, false}, {0, true, false, true}, {0, false, false, true}, {0, false, false, false},
	} {
		k, change := s.next(c.n, c.remote)
		if k.dotted != c.dotted || k.remote != c.remote || change != c.change {
			t.Errorf("step %d, %d waiting, remote %v: %+v, change %v; want dotted %v, change %v",
				i, c.n, c.remote, k, change, c.dotted, c.change)
		}
	}
}

func TestVersionLine(t *testing.T) {
	for v, want := range map[string]string{"v1.2.3": "Code Factory v1.2.3", "1.2.3": "Code Factory v1.2.3", "dev": "Code Factory dev",
		"v0.1.0-3-gabc1234-dirty": "Code Factory v0.1.0-3-gabc1234-dirty", "abc1234": "Code Factory abc1234",
		"1a2b3c4": "Code Factory 1a2b3c4", "1.2.3-4-gabc": "Code Factory v1.2.3-4-gabc", "1.2": "Code Factory v1.2"} {
		if got := versionLine(v); got != want {
			t.Errorf("versionLine(%q) = %q, want %q", v, got, want)
		}
	}
}

func TestSettingsURL(t *testing.T) {
	for console, want := range map[string]string{
		"http://127.0.0.1:7777/#token=abc123": "http://127.0.0.1:7777/#token=abc123&/settings",
		"http://127.0.0.1:7777/":              "http://127.0.0.1:7777/#/settings",
	} {
		if got := settingsURL(console); got != want {
			t.Errorf("settingsURL(%q) = %q, want %q", console, got, want)
		}
	}
}

// Show log opens the log through the app's ShowLog; a failure is logged, and the menu carries on. Without a log
// file (ShowLog nil) the item is disabled.
func TestShowLog(t *testing.T) {
	logs := logtest.Capture(t)
	if (App{}).canShowLog() {
		t.Error("Show log enabled without a log file")
	}
	opened := 0
	a := App{ShowLog: func() error { opened++; return nil }}
	if !a.canShowLog() {
		t.Error("Show log disabled with a log file")
	}
	a.showLog()
	if opened != 1 || len(logs.All()) != 0 {
		t.Fatalf("opened %d times, logged %v", opened, logs.All())
	}
	a.ShowLog = func() error { return errors.New("no Console.app") }
	a.showLog()
	got := logs.Find("show log")
	if len(got) != 1 || got[0].Level != slog.LevelError || got[0].Attrs["error"] != "no Console.app" {
		t.Fatalf("logged %v", logs.All())
	}
}

// Show log is enabled in every state the menu reaches after starting: running, "Running already" (another
// code-factory) and "Didn't start", where the log is where to see why. Open console only once a server is up. The
// console opens by itself only when this process serves it with the setup wizard due.
func TestMenuStates(t *testing.T) {
	a := App{ShowLog: func() error { return nil }}
	for name, c := range map[string]struct {
		st   Started
		err  error
		want menuState
	}{
		"running":         {Started{URL: "u"}, nil, menuState{Open: true, Log: true}},
		"running already": {Started{URL: "u", Running: true}, nil, menuState{Status: "Running already (another Code Factory)", Open: true, Log: true}},
		"setup due":       {Started{URL: "u", Setup: true}, nil, menuState{Open: true, Log: true, Console: true}},
		"setup, running already": {Started{URL: "u", Running: true, Setup: true}, nil,
			menuState{Status: "Running already (another Code Factory)", Open: true, Log: true}},
		"setup, didn't start": {Started{Setup: true}, errors.New("port in use"), menuState{Status: "Didn't start: port in use", Title: "!", Log: true}},
		"didn't start":        {Started{}, errors.New("port in use"), menuState{Status: "Didn't start: port in use", Title: "!", Log: true}},
	} {
		if got := a.menuAfterStart(c.st, c.err); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
		if got := (App{}).menuAfterStart(c.st, c.err); got.Log {
			t.Errorf("%s: Show log enabled without a log file", name)
		}
	}
}

// fakeRemote is the server's remote-access hooks, as the menu sees them.
type fakeRemote struct {
	level   string
	levels  []string
	set     []string
	rotated int
	setErr  error
	noNet   bool   // the Internet level doesn't listen (no hostname yet), though LAN + Internet is the level
	relay   string // the Relay level's status line, as `code-factory remote status` says it
}

func (f *fakeRemote) hooks() *Remote {
	return &Remote{
		Level:  func() string { return f.level },
		Levels: func() []string { return f.levels },
		SetLevel: func(l string) error {
			f.set = append(f.set, l)
			if f.setErr != nil {
				return f.setErr
			}
			f.level = l
			return nil
		},
		Rotate: func() error { f.rotated++; return nil },
		Links: func() ([]RemoteLink, error) {
			links := []RemoteLink{{config.LevelLAN, "http://192.168.1.10:7391/#token=r"}}
			if f.level == config.LevelRelay {
				links = nil
			}
			if f.level == config.LevelLANInternet && !f.noNet {
				links = append(links, RemoteLink{config.LevelInternet, "https://cf.example.net"})
			}
			if config.ReachesRelay(f.level) {
				links = append(links, RemoteLink{config.LevelRelay, "https://alice.relay.test"})
			}
			return links, nil
		},
		RelayStatus: func() string { return f.relay },
	}
}

// The Remote access submenu: Off and LAN, LAN + Internet only when offered, the level that is on checked.
func TestRemoteChoices(t *testing.T) {
	f := &fakeRemote{levels: []string{config.LevelOff, config.LevelLAN}}
	got := remoteMenu(f.hooks())
	if want := []choice{{"Off", true, true}, {"LAN", false, true}, {"LAN + Internet", false, false}, {"Relay", false, false}, {"LAN + Relay", false, false}}; fmt.Sprint(got.Choices) != fmt.Sprint(want) {
		t.Errorf("off: %v, want %v", got.Choices, want)
	}
	if got.On || got.Status != "" {
		t.Errorf("off: %+v", got)
	}
	f.level, f.levels = config.LevelLAN, []string{config.LevelOff, config.LevelLAN, config.LevelLANInternet}
	got = remoteMenu(f.hooks())
	if want := []choice{{"Off", false, true}, {"LAN", true, true}, {"LAN + Internet", false, true}, {"Relay", false, false}, {"LAN + Relay", false, false}}; fmt.Sprint(got.Choices) != fmt.Sprint(want) {
		t.Errorf("LAN: %v, want %v", got.Choices, want)
	}
	if !got.On || got.Status != "Remote access on: LAN" || fmt.Sprint(got.Copy) != "[Copy remote link]" {
		t.Errorf("LAN: %+v", got)
	}
	if m := remoteMenu(nil); m.On || m.Enabled {
		t.Errorf("no hooks (another code-factory): %+v", m)
	}
}

// The indicator: a different icon exactly while remote access is on, apart from the amber dot (needs you) and the
// Needs you count in the title. It is radio waves off the robot's antenna, arcs left and right of the ball, never
// amber: black in the template icon, black ringed in white in the dotted one, so they show on a light menu bar and a
// dark one. The arcs reach at least 8 pixels past the ball, stay clear of the amber dot and its rings, and fit inside
// the canvas, their white ring too, with a clear pixel row and column at its edge.
func TestRemoteIndicatorIcon(t *testing.T) {
	amber := color.NRGBA{0xf5, 0xa6, 0x23, 0xff}
	bx, by := antennaBall[0], antennaBall[1]
	for _, dotted := range []bool{false, true} {
		off, on := iconFor(iconKind{dotted: dotted}), iconFor(iconKind{dotted: dotted, remote: true})
		if string(on) == string(off) {
			t.Fatalf("dotted %v: the remote indicator icon is the same as without it", dotted)
		}
		offImg, onImg := decodeIcon(t, "without remote", off), decodeIcon(t, "with remote", on)
		// Both arcs, on both sides of the ball, are solid black with remote on and clear without.
		for _, r := range []float64{waveRadii[0], waveRadii[1]} {
			for _, side := range []float64{-1, 1} {
				x, y := int(bx+side*r), int(by)
				if c := pixel(offImg, x, y); c.A != 0 {
					t.Errorf("dotted %v: (%d,%d) is %v without remote, want clear", dotted, x, y, c)
				}
				if c := pixel(onImg, x, y); c != (color.NRGBA{A: 255}) {
					t.Errorf("dotted %v: the arc at (%d,%d) is %v, want black", dotted, x, y, c)
				}
			}
		}
		if dotted {
			x := int(bx - waveRadii[1] - waveWidth/2 - 1)
			if c := pixel(onImg, x, int(by)); c.A == 0 || c.R < 200 {
				t.Errorf("the outer arc's ring at (%d,%d) is %v, want white", x, int(by), c)
			}
		}
		reach := 0.0
		for y := range iconSize {
			for x := range iconSize {
				if pixel(onImg, x, y) == pixel(offImg, x, y) {
					continue
				}
				// Only the waves change: the robot and the amber dot are as they were.
				if pixel(onImg, x, y) == amber {
					t.Fatalf("dotted %v: amber at (%d,%d), in the remote indicator", dotted, x, y)
				}
				cx, cy := float64(x)+0.5, float64(y)+0.5
				if math.Hypot(cx-dotCenter[0], cy-dotCenter[1]) < 7+0.75 {
					t.Fatalf("dotted %v: (%d,%d) changed with remote on, on the amber dot or its rings", dotted, x, y)
				}
				if robot(cx, cy) < 0 {
					t.Fatalf("dotted %v: (%d,%d) changed with remote on, inside the robot", dotted, x, y)
				}
				// Neither the arcs nor their white ring touch the canvas's edge pixels: none is cut off there.
				if x == 0 || y == 0 || x == iconSize-1 || y == iconSize-1 {
					t.Fatalf("dotted %v: the arcs or their ring reach the canvas edge at (%d,%d): %v", dotted, x, y, pixel(onImg, x, y))
				}
				if !dotted || pixel(onImg, x, y).R < 128 { // the arcs' ink, not their white ring
					reach = math.Max(reach, math.Hypot(cx-bx, cy-by)-antennaBallRadius)
				}
			}
		}
		if reach < 8 {
			t.Errorf("dotted %v: the arcs reach %.1f pixels past the antenna ball, want at least 8", dotted, reach)
		}
	}
	if string(plainIcon()) != string(iconFor(iconKind{})) || string(dottedIcon()) != string(iconFor(iconKind{dotted: true})) {
		t.Error("plainIcon and dottedIcon aren't iconFor without remote")
	}
}

func TestRotateAsksFirst(t *testing.T) {
	f := &fakeRemote{}
	asked := 0
	answer := false
	said := ""
	a := App{Confirm: func(title, msg string) bool { asked++; said = msg; return answer }}
	a.rotate(f.hooks())
	if !strings.Contains(said, "Wall displays stay connected") {
		t.Errorf("the confirmation doesn't say what stays: %q", said)
	}
	if asked != 1 || f.rotated != 0 {
		t.Fatalf("declined: asked %d, rotated %d", asked, f.rotated)
	}
	answer = true
	a.rotate(f.hooks())
	if asked != 2 || f.rotated != 1 {
		t.Fatalf("confirmed: asked %d, rotated %d", asked, f.rotated)
	}
	(App{}).rotate(f.hooks()) // no way to ask: never rotates
	if f.rotated != 1 {
		t.Fatal("rotated without asking")
	}
}

// Choosing a level sets it; a failure (the port taken) is logged and the menu carries on.
func TestChooseLevel(t *testing.T) {
	logs := logtest.Capture(t)
	f := &fakeRemote{levels: []string{config.LevelOff, config.LevelLAN}}
	a := App{}
	a.chooseLevel(f.hooks(), config.LevelLAN)
	if f.level != config.LevelLAN || len(f.set) != 1 {
		t.Fatalf("level %q set %v", f.level, f.set)
	}
	f.setErr = errors.New("port in use")
	a.chooseLevel(f.hooks(), config.LevelOff)
	if got := logs.Find("remote access: setting the level"); len(got) != 1 || got[0].Attrs["error"] != "port in use" {
		t.Fatalf("logged %v", logs.All())
	}
}

// Copy remote link puts the link on the clipboard.
func TestCopyRemoteLink(t *testing.T) {
	var copied string
	a := App{Copy: func(s string) error { copied = s; return nil }}
	a.copyLink((&fakeRemote{level: config.LevelLAN}).hooks(), 0)
	if copied != "http://192.168.1.10:7391/#token=r" {
		t.Errorf("copied %q", copied)
	}
}

// With both levels on, each link has a copy item of its own: the LAN link with its token, which signs a new LAN
// device in, and the Internet link with none.
func TestCopyBothLinks(t *testing.T) {
	f := &fakeRemote{level: config.LevelLANInternet}
	if got := remoteMenu(f.hooks()).Copy; fmt.Sprint(got) != "[Copy LAN link Copy Internet link]" {
		t.Errorf("copy items %q", got)
	}
	var copied string
	a := App{Copy: func(s string) error { copied = s; return nil }}
	a.copyLink(f.hooks(), 0)
	if copied != "http://192.168.1.10:7391/#token=r" {
		t.Errorf("LAN: copied %q", copied)
	}
	a.copyLink(f.hooks(), 1)
	if copied != "https://cf.example.net" {
		t.Errorf("Internet: copied %q", copied)
	}
}

// The copy items follow the links that are there: with LAN + Internet on but the Internet level not listening (no
// hostname yet), there is one link and one copy item, so none points at a link that isn't there.
func TestCopyItemsFollowTheLinks(t *testing.T) {
	f := &fakeRemote{level: config.LevelLANInternet, noNet: true}
	if got := remoteMenu(f.hooks()).Copy; fmt.Sprint(got) != "[Copy remote link]" {
		t.Errorf("copy items %q, want [Copy remote link]", got)
	}
	var copied string
	a := App{Copy: func(s string) error { copied = s; return nil }}
	a.copyLink(f.hooks(), 0)
	if copied != "http://192.168.1.10:7391/#token=r" {
		t.Errorf("copied %q", copied)
	}
}

// Both levels on checks LAN + Internet, the menu's label for config.LevelLANInternet.
func TestRemoteChoicesBothLevels(t *testing.T) {
	f := &fakeRemote{level: config.LevelLANInternet, levels: []string{config.LevelOff, config.LevelLAN, config.LevelLANInternet}}
	got := remoteMenu(f.hooks())
	if want := []choice{{"Off", false, true}, {"LAN", false, true}, {"LAN + Internet", true, true}, {"Relay", false, false}, {"LAN + Relay", false, false}}; fmt.Sprint(got.Choices) != fmt.Sprint(want) {
		t.Errorf("%v, want %v", got.Choices, want)
	}
	if got.Status != "Remote access on: LAN and Internet" {
		t.Errorf("status %q", got.Status)
	}
}

// The Relay level (ADR 0012): Relay and LAN + Relay when offered (the Mac is signed in to Code Factory Cloud), the one
// on checked, a line with the relay's status as `code-factory remote status` says it, and its link to copy.
func TestRemoteChoicesRelay(t *testing.T) {
	all := []string{config.LevelOff, config.LevelLAN, config.LevelRelay, config.LevelLANRelay}
	f := &fakeRemote{levels: all}
	got := remoteMenu(f.hooks())
	if want := []choice{{"Off", true, true}, {"LAN", false, true}, {"LAN + Internet", false, false}, {"Relay", false, true}, {"LAN + Relay", false, true}}; fmt.Sprint(got.Choices) != fmt.Sprint(want) {
		t.Errorf("off: %v, want %v", got.Choices, want)
	}
	if got.Relay != "" {
		t.Errorf("off: relay line %q", got.Relay)
	}

	f.level, f.relay = config.LevelLANRelay, "The Relay level: connected, at https://alice.relay.test"
	got = remoteMenu(f.hooks())
	if want := []choice{{"Off", false, true}, {"LAN", false, true}, {"LAN + Internet", false, false}, {"Relay", false, true}, {"LAN + Relay", true, true}}; fmt.Sprint(got.Choices) != fmt.Sprint(want) {
		t.Errorf("LAN + Relay: %v, want %v", got.Choices, want)
	}
	if got.Status != "Remote access on: LAN and Relay" || got.Relay != f.relay {
		t.Errorf("LAN + Relay: status %q, relay %q", got.Status, got.Relay)
	}
	if fmt.Sprint(got.Copy) != "[Copy LAN link Copy Relay link]" {
		t.Errorf("copy items %q", got.Copy)
	}
	var copied string
	a := App{Copy: func(s string) error { copied = s; return nil }}
	a.copyLink(f.hooks(), 1)
	if copied != "https://alice.relay.test" {
		t.Errorf("copied %q", copied)
	}

	// The Relay level alone: its link is the one remote link.
	f.level = config.LevelRelay
	if got := remoteMenu(f.hooks()).Copy; fmt.Sprint(got) != "[Copy remote link]" {
		t.Errorf("Relay: copy items %q", got)
	}
	a.copyLink(f.hooks(), 0)
	if copied != "https://alice.relay.test" {
		t.Errorf("Relay: copied %q", copied)
	}

	// Signed out (not offered), a Relay level still on shows, checked.
	f.levels = []string{config.LevelOff, config.LevelLAN}
	if got := remoteMenu(f.hooks()).Choices[3]; got != (choice{"Relay", true, true}) {
		t.Errorf("on but not offered: %v", got)
	}
}

// A Relay level refused says why in a dialog that offers the console's Settings: the Cloud tab when the account is why
// (signed out, or no relay on it), Remote access otherwise; a refused LAN level is only logged.
func TestChooseRelayRefused(t *testing.T) {
	f := &fakeRemote{levels: []string{config.LevelOff, config.LevelLAN, config.LevelRelay, config.LevelLANRelay},
		setErr: &cloud.Error{Code: cloud.CodeSignedOut, Message: "This Mac isn't signed in to Code Factory Cloud."}}
	var asked []string
	answer := true
	a := App{Ask: func(title, message, yes, no string) (bool, error) {
		asked = append(asked, title+" | "+message+" | "+yes+" | "+no)
		return answer, nil
	}}
	if got := a.chooseLevel(f.hooks(), config.LevelLANRelay); got != "/settings/cloud" {
		t.Errorf("Open Settings… chosen, signed out: opens %q", got)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "The Relay level didn't turn on | This Mac isn't signed in to Code Factory Cloud.") ||
		!strings.Contains(asked[0], "Open Settings…") {
		t.Errorf("asked %q", asked)
	}
	answer = false
	if got := a.chooseLevel(f.hooks(), config.LevelRelay); got != "" {
		t.Errorf("OK chosen: opens %q", got)
	}
	if got := a.chooseLevel(f.hooks(), config.LevelLAN); got != "" || len(asked) != 2 {
		t.Errorf("a refused LAN level opens %q, asked %q", got, asked)
	}
	answer = true
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&cloud.Error{Code: cloud.CodeNoRelay, Message: "no relay"}, "/settings/cloud"},
		{&cloud.Error{Code: cloud.CodeLapsed, Message: "lapsed"}, "/settings/cloud"},
		{errors.New("dial tcp: no route to host"), "/settings/remote"},
	} {
		f.setErr = tc.err
		if got := a.chooseLevel(f.hooks(), config.LevelRelay); got != tc.want {
			t.Errorf("%v: opens %q, want %q", tc.err, got, tc.want)
		}
	}
}

// The console of another code-factory is opened only while what has its address proves it is that one: its link has the
// folder's token.
func TestOpenLinkAsksForTheProofFirst(t *testing.T) {
	var opened []string
	a := App{Open: func(url string) error { opened = append(opened, url); return nil }}
	var gone error
	st := Started{Running: true, Proven: func() error { return gone }}
	if err := a.openLink(st, "x"); err != nil || len(opened) != 1 {
		t.Errorf("proven: %v, opened %v", err, opened)
	}
	gone = errors.New("another program")
	if err := a.openLink(st, "y"); !errors.Is(err, gone) || len(opened) != 1 {
		t.Errorf("not proven: %v, opened %v", err, opened)
	}
	if err := a.openLink(Started{}, "z"); err != nil || len(opened) != 2 {
		t.Errorf("this process's own: %v, opened %v", err, opened)
	}
}
