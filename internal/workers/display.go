package workers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A wall display on a worker's own screen (ADR 0020): Raspberry Pi OS with its labwc desktop. It runs as the worker's
// user, with no sudo, and is three files of Code Factory's: a page that redirects to the display link, which that user
// alone can read, a start script, and an entry in the user's XDG autostart folder. As with an install, the commands are
// made here from what Code Factory knows; what the worker said only chooses among them.

const (
	// DisplayDir is the folder on a worker, under its home, that holds its wall display: all of it but DisplayEntry.
	DisplayDir = ".code-factory/wall-display"
	// DisplayEntry is its entry in the user's XDG autostart folder, under the home.
	DisplayEntry = ".config/autostart/code-factory-wall-display.desktop"
	// DisplayWorkDir is the folder its commands run in, apart from an install's, which may run at the same time.
	DisplayWorkDir = ".code-factory/wall-display-setup"
)

// The kinds of DisplayProblem.
const (
	DisplayLAN       = "lan"
	DisplayToken     = "token"
	DisplayOS        = "os"
	DisplayDesktop   = "desktop"
	DisplaySession   = "session"
	DisplayAutologin = "autologin"
	DisplayChromium  = "chromium"
	DisplayCurl      = "curl"
	DisplayScreen    = "screen"
	DisplayReach     = "reach"
	DisplayBlanking  = "blanking"
)

// displayAddress is an address of the wall display's page as it may go in a command and in the page that redirects to it:
// no character there means anything to a shell or in HTML.
var displayAddress = regexp.MustCompile(`^http://(\[[0-9a-fA-F:]+\]|[A-Za-z0-9.-]+):[0-9]{1,5}/display$`)

// DisplayAddresses are the display links' addresses, without their token, that a worker may be told.
func DisplayAddresses(links []string) []string {
	var out []string
	for _, l := range links {
		if a, _, _ := strings.Cut(l, "#"); displayAddress.MatchString(a) {
			out = append(out, a)
		}
	}
	return out
}

// DisplayProbe is the script that looks at a worker for a wall display, changing nothing, and tries addresses in order
// until one answers. It prints key=value lines, for ReadDisplayProbe.
func DisplayProbe(addresses []string) string { return displayProbe("", addresses) }

// displayProbe is DisplayProbe for a machine whose /etc, /sys and /usr/share are under root: "", or a test's.
func displayProbe(root string, addresses []string) string {
	var quoted []string
	for _, a := range addresses {
		quoted = append(quoted, shellQuote(a))
	}
	return `r=` + shellQuote(root) + `
[ "$(uname -s)" = Linux ] && [ -e "$r/etc/rpi-issue" ] && echo os=pi
echo "user=$(id -un)"
command -v labwc >/dev/null 2>&1 && echo labwc=yes
pgrep -u "$(id -u)" -x labwc >/dev/null 2>&1 && echo session=yes
conf() {
	cat "$r"/usr/share/lightdm/lightdm.conf.d/*.conf "$r"/etc/lightdm/lightdm.conf.d/*.conf "$r/etc/lightdm/lightdm.conf" 2>/dev/null |
		sed -n "s/^[[:space:]]*$1[[:space:]]*=[[:space:]]*//p" | tail -n 1
}
echo "autologin=$(conf autologin-user)"
s=$(conf autologin-session)
echo "starts=${s:-$(conf user-session)}"
echo "target=$(systemctl get-default 2>/dev/null)"
{ command -v chromium || command -v chromium-browser; } >/dev/null 2>&1 && echo chromium=yes
command -v curl >/dev/null 2>&1 && echo curl=yes
grep -qx connected "$r"/sys/class/drm/card*-*/status 2>/dev/null && echo screen=yes
if pgrep -u "$(id -u)" -x swayidle >/dev/null 2>&1 || grep -q '^[^#]*swayidle' "$HOME/.config/labwc/autostart" 2>/dev/null; then
	echo blanking=yes
fi
i=0
for a in ` + strings.Join(quoted, " ") + `; do
	if curl -gfs -m 5 -o /dev/null "$a"; then
		echo "reach=$i"
		break
	fi
	i=$((i + 1))
done
exit 0
`
}

// DisplayFound is what DisplayProbe found on a worker.
type DisplayFound struct {
	pi, labwc, session, chromium, curl, screen, blanking bool
	user, autologin, starts, target                      string
	address                                              string // the first that answered
}

// ReadDisplayProbe reads what DisplayProbe(addresses) printed.
func ReadDisplayProbe(out []byte, addresses []string) DisplayFound {
	said := map[string]string{}
	for l := range strings.Lines(string(out)) {
		if k, v, ok := strings.Cut(strings.TrimRight(l, "\r\n"), "="); ok {
			said[k] = strings.TrimSpace(v)
		}
	}
	yes := func(k string) bool { return said[k] == "yes" }
	f := DisplayFound{pi: said["os"] == "pi", labwc: yes("labwc"), session: yes("session"), chromium: yes("chromium"),
		curl: yes("curl"), screen: yes("screen"), blanking: yes("blanking"),
		user: said["user"], autologin: said["autologin"], starts: said["starts"], target: said["target"]}
	if i, err := strconv.Atoi(said["reach"]); err == nil && i >= 0 && i < len(addresses) {
		f.address = addresses[i]
	}
	return f
}

// Check is what is missing for a wall display on the worker alias, and the plan that sets it up when nothing is. ours are
// the Mac's own problems, found before the worker was looked at: with any, whether it reaches the Mac isn't known.
func (f DisplayFound) Check(alias string, ours []DisplayProblem) DisplayCheck {
	c := DisplayCheck{Missing: append([]DisplayProblem{}, ours...), Warnings: []DisplayProblem{}, Address: f.address}
	miss := func(kind, text, fix string) {
		c.Missing = append(c.Missing, DisplayProblem{Kind: kind, Text: text, Fix: fix})
	}
	if !f.pi {
		miss(DisplayOS, alias+" doesn't run Raspberry Pi OS, the only system a wall display is set up on so far.",
			"Set it up by hand, as the docs describe.")
		return c
	}
	desktop := f.labwc && (f.starts == "" || strings.Contains(f.starts, "labwc"))
	if !desktop {
		miss(DisplayDesktop, "Its desktop isn't labwc, Raspberry Pi OS's own.",
			"On "+alias+", run sudo raspi-config, choose Advanced Options › Wayland › Labwc, and restart it.")
	}
	if desktop && !f.session {
		miss(DisplaySession, "The user sessions run as, "+f.user+", isn't logged in to its desktop now.",
			"Log in to the desktop on its screen as "+f.user+".")
	}
	switch {
	case f.target != "graphical.target":
		miss(DisplayAutologin, "It doesn't start its desktop when it is switched on.",
			"On "+alias+", run sudo raspi-config, and in System Options choose to start to the desktop, logged in automatically.")
	case f.autologin != f.user:
		who := "nobody"
		if f.autologin != "" {
			who = f.autologin
		}
		miss(DisplayAutologin, "At its start it logs in "+who+", not "+f.user+", the user sessions run as.",
			"On "+alias+", run sudo raspi-config as "+f.user+", and in System Options turn on automatic login to the desktop.")
	}
	if !f.chromium {
		miss(DisplayChromium, "Chromium isn't installed.", "On "+alias+", run sudo apt install chromium.")
	}
	if !f.curl {
		miss(DisplayCurl, "curl isn't installed, which waits for the Mac to answer.", "On "+alias+", run sudo apt install curl.")
	}
	if !f.screen {
		miss(DisplayScreen, "No screen is connected.", "Connect a screen to "+alias+" and switch it on.")
	}
	if f.curl && f.address == "" && len(ours) == 0 {
		miss(DisplayReach, alias+" can't open the wall display on the Mac.",
			"Put both on the same network, and let Code Factory accept incoming connections in the Mac's firewall.")
	}
	if f.blanking {
		c.Warnings = append(c.Warnings, DisplayProblem{Kind: DisplayBlanking, Text: "Its screen goes blank after a while.",
			Fix: "On " + alias + ", run sudo raspi-config and turn off Display Options › Screen Blanking."})
	}
	if len(c.Missing) == 0 {
		c.Plan = displayPlan(DisplaySetUp, c.Warnings, displaySetUp(f.address, true))
	}
	return c
}

// LinkPlan writes the display link again on a worker whose wall display is set up, and opens it: it needs only an address
// of the Mac's that answers, as a screen that is off or a desktop nobody is logged in to shows it later.
func (f DisplayFound) LinkPlan() *InstallPlan {
	if f.address == "" {
		return nil
	}
	return displayPlan(DisplaySendLink, nil, displaySetUp(f.address, f.session))
}

// DisplayRemovePlan closes a worker's wall display and removes its files and its browser's profile, and nothing else. It
// is the same on every worker.
func DisplayRemovePlan() *InstallPlan {
	return displayPlan(DisplayRemove, nil, []InstallCommand{
		{Tools: []string{"Remove its autostart entry"}, Command: `rm -f ~/` + DisplayEntry},
		{Tools: []string{"Close its browser"}, Command: displayStop},
		{Tools: []string{"Remove its files and its browser's profile"}, Command: `rm -rf ~/` + DisplayDir},
	})
}

func displayPlan(choice InstallChoice, warnings []DisplayProblem, commands []InstallCommand) *InstallPlan {
	b, _ := json.Marshal([]any{choice, warnings, commands})
	sum := sha256.Sum256(b)
	return &InstallPlan{ID: hex.EncodeToString(sum[:16]), Commands: commands}
}

// displayStop closes the wall display's browser, or the start script while it waits for the Mac. Whichever runs holds the
// lock, and only then is pid its process, which leads a session of its own. The lock is tried shared, as DisplayStateScript
// does: a state asked for at the same moment is then never taken for a display that runs, whose pid may be another's by now.
const displayStop = `cd ~/` + DisplayDir + ` 2>/dev/null && [ -e lock ] || exit 0
flock -s -n lock true && exit 0
p=$(cat pid) && kill "$p"
flock -w 10 lock true || { kill -s KILL -- "-$p"; flock -w 5 lock true; }`

// displaySetUp are the commands that write the wall display's files, for the Mac at address, and with open open it in the
// running desktop, in place of the browser that shows one there already.
func displaySetUp(address string, open bool) []InstallCommand {
	// Nothing the shell expands may be in the script but what is meant to run there: address is a displayAddress.
	script := `#!/bin/sh
# Code Factory's wall display: once the Mac answers, its page full screen. One runs at a time.
umask 077
cd "$HOME/` + DisplayDir + `" || exit 1
exec 9>lock
flock -w 5 9 || exit 0
echo $$ >pid
until curl -gfs -m 10 -o /dev/null '` + address + `' 9>&-; do sleep 5 9>&-; done
browser=$(command -v chromium || command -v chromium-browser) || exit 1
exec "$browser" --user-data-dir="$PWD/profile" --kiosk --noerrdialogs --no-first-run \
	--hide-crash-restore-bubble --password-store=basic "file://$PWD/page.html"`
	out := []InstallCommand{
		{Tools: []string{"Close the wall display that is open, if one is"}, Command: displayStop},
		{Tools: []string{"Make its folder, private to the user"},
			Command: `umask 077 && mkdir -p ~/` + DisplayDir + ` ~/.config/autostart && chmod 700 ~/` + DisplayDir},
		{Tools: []string{"Write the page that opens the display link, readable by the user alone"}, DisplayToken: true,
			Command: `umask 077 && cd ~/` + DisplayDir + ` && rm -f page.new && IFS= read -r token &&
printf '<!doctype html><script>location.replace("%s#token=%s")</script>\n' '` + address + `' "$token" >page.new && mv -f page.new page.html`},
		{Tools: []string{"Write the start script"}, Command: `umask 077 && cat >~/` + DisplayDir + "/start.sh <<'END'\n" + script + "\nEND"},
		{Tools: []string{"Start it with the desktop"}, Command: `cat >~/` + DisplayEntry + ` <<END
[Desktop Entry]
Type=Application
Name=Code Factory wall display
Exec=setsid /bin/sh "$HOME/` + DisplayDir + `/start.sh"
END`},
	}
	if open {
		out = append(out, InstallCommand{Tools: []string{"Open it in the desktop now"},
			Command: `export XDG_SESSION_TYPE=wayland XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
for s in "$XDG_RUNTIME_DIR"/wayland-*; do grep -q " $s\$" /proc/net/unix && export WAYLAND_DISPLAY="${s##*/}"; done
[ -n "$WAYLAND_DISPLAY" ] || { echo "The desktop isn't running."; exit 1; }
setsid -f /bin/sh ~/` + DisplayDir + `/start.sh </dev/null >/dev/null 2>&1
sleep 2; ! flock -s -n ~/` + DisplayDir + `/lock true || { echo "The browser closed again at once."; exit 1; }`})
	}
	return out
}

// DisplayStateScript asks how a worker's wall display is, changing nothing: for ReadDisplayState.
func DisplayStateScript() string {
	return `echo "addresses=$(hostname -I 2>/dev/null)"
cd ~/` + DisplayDir + ` 2>/dev/null && [ -e lock ] && ! flock -s -n lock true || exit 0
if tr '\0' ' ' <"/proc/$(cat pid)/cmdline" 2>/dev/null | grep -q -e ' --kiosk '; then echo browser=open; else echo browser=waiting; fi
`
}

// ReadDisplayState reads what DisplayStateScript printed: the browser's state, and the addresses the machine has, by which
// the Mac knows its requests.
func ReadDisplayState(out []byte) (browser string, addresses []netip.Addr) {
	browser = "closed"
	for l := range strings.Lines(string(out)) {
		k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
		switch {
		case k == "browser" && slices.Contains([]string{"open", "waiting"}, v):
			browser = v
		case k == "addresses":
			for a := range strings.FieldsSeq(v) {
				if ip, err := netip.ParseAddr(a); err == nil {
					addresses = append(addresses, ip.Unmap().WithZone(""))
				}
			}
		}
	}
	return browser, addresses
}

// DisplayLeft says what is still on a worker removed with its wall display, and how to remove it there.
func DisplayLeft(alias string) string {
	return fmt.Sprintf("Its wall display is still on %s. To remove it, close its browser there and run: rm -rf ~/%s ~/%s", alias, DisplayDir, DisplayEntry)
}
