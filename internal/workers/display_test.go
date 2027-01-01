package workers_test

import (
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const displayAt = "http://192.168.1.10:7391/display"

const displayTestToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// goodProbe is what a Raspberry Pi with everything a wall display needs prints.
const goodProbe = "os=pi\nuser=ann\nlabwc=yes\nsession=yes\nautologin=ann\nstarts=rpd-labwc\ntarget=graphical.target\n" +
	"chromium=yes\ncurl=yes\nscreen=yes\nreach=1\n"

func displayCheck(out string, ours ...workers.DisplayProblem) workers.DisplayCheck {
	return workers.ReadDisplayProbe([]byte(out), []string{"http://mac.local:7391/display", displayAt}).Check("pi", ours)
}

func kinds(ps []workers.DisplayProblem) (out []string) {
	for _, p := range ps {
		out = append(out, p.Kind)
	}
	return out
}

// Each thing missing is named with the step that fixes it, and holds the plan back; blanking only warns.
func TestAWallDisplaysCheckNamesWhatIsMissing(t *testing.T) {
	t.Parallel()
	if c := displayCheck(goodProbe); len(c.Missing) != 0 || len(c.Warnings) != 0 || c.Plan == nil || c.Address != displayAt {
		t.Fatalf("with everything there: %+v", c)
	}
	for _, tc := range []struct{ kind, was, is string }{
		{workers.DisplayOS, "os=pi\n", ""},
		{workers.DisplayDesktop, "labwc=yes\n", ""},
		{workers.DisplayDesktop, "starts=rpd-labwc", "starts=rpd-wayfire"},
		{workers.DisplaySession, "session=yes\n", ""},
		{workers.DisplayAutologin, "autologin=ann", "autologin="},
		{workers.DisplayAutologin, "autologin=ann", "autologin=bob"},
		{workers.DisplayAutologin, "graphical.target", "multi-user.target"},
		{workers.DisplayChromium, "chromium=yes\n", ""},
		{workers.DisplayCurl, "curl=yes\n", ""},
		{workers.DisplayScreen, "screen=yes\n", ""},
		{workers.DisplayReach, "reach=1\n", ""},
		{workers.DisplayReach, "reach=1", "reach=9"},
	} {
		c := displayCheck(strings.Replace(goodProbe, tc.was, tc.is, 1))
		if got := kinds(c.Missing); !slices.Equal(got, []string{tc.kind}) || c.Plan != nil {
			t.Errorf("%q for %q: missing %q, plan %v", tc.is, tc.was, got, c.Plan)
		} else if c.Missing[0].Text == "" || c.Missing[0].Fix == "" {
			t.Errorf("%s says no fix: %+v", tc.kind, c.Missing[0])
		}
	}
	// With the Mac's own part missing, that alone is named: whether the worker reaches it isn't known.
	ours := workers.DisplayProblem{Kind: workers.DisplayToken, Text: "none", Fix: "make one"}
	if c := displayCheck(strings.Replace(goodProbe, "reach=1\n", "", 1), ours); !slices.Equal(kinds(c.Missing), []string{workers.DisplayToken}) || c.Plan != nil {
		t.Errorf("with no token: %+v", c)
	}
	if c := displayCheck(goodProbe + "blanking=yes\n"); c.Plan == nil || !slices.Equal(kinds(c.Warnings), []string{workers.DisplayBlanking}) {
		t.Errorf("with blanking on: %+v", c)
	}
}

// What a worker prints never reaches a command, and an address that could mean something to a shell is never used.
func TestAWallDisplaysCommandsHoldNothingTheWorkerSaid(t *testing.T) {
	t.Parallel()
	odd := strings.NewReplacer("=ann", "=$(touch x)").Replace(goodProbe)
	for _, c := range displayCheck(odd).Plan.Commands {
		if strings.Contains(c.Command, "touch") || c.Sudo || strings.Contains(c.Command, "sudo") {
			t.Errorf("the command %q", c.Command)
		}
	}
	got := workers.DisplayAddresses([]string{displayAt + "#token=x", "http://[fd00::1]:7391/display#token=x", "http://a'b:1/display#token=x", "http://a;b:1/display"})
	if !slices.Equal(got, []string{displayAt, "http://[fd00::1]:7391/display"}) {
		t.Errorf("the addresses %q", got)
	}
}

// displayMachine is a stand-in for a worker: a home of its own, a Wayland socket, and stand-ins for Chromium, which stays
// open and notes its arguments, and for curl, which answers once the file mac-answers is in the home.
type displayMachine struct {
	home string
	env  []string
}

func newDisplayMachine(t *testing.T) *displayMachine {
	t.Helper()
	for _, tool := range []string{"flock", "setsid", "pgrep"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s here, which every Raspberry Pi has", tool)
		}
	}
	if _, err := os.Stat("/proc/net/unix"); err != nil {
		t.Skip("no /proc here")
	}
	home, err := os.MkdirTemp("", "cf-display") // short: a socket's path has a limit
	if err != nil {
		t.Fatal(err)
	}
	m := &displayMachine{home: home}
	bin := filepath.Join(home, "bin")
	m.write(t, "bin/chromium", "#!/bin/sh\nprintf '%s\\n' \"$@\" >>~/browser-args\necho \"$XDG_SESSION_TYPE $WAYLAND_DISPLAY\" >~/browser-env\nmkdir -p \"$PWD/profile\"\nwhile :; do sleep 0.1; done\n", 0o755)
	m.write(t, "bin/curl", "#!/bin/sh\n[ -e ~/mac-answers ]\n", 0o755)
	m.write(t, "bin/sleep", "#!/bin/sh\nexec "+look(t, "sleep")+" 0.2\n", 0o755)
	m.write(t, "mac-answers", "", 0o600)
	l, err := net.Listen("unix", filepath.Join(home, "wayland-7"))
	if err != nil {
		t.Fatal(err)
	}
	m.env = []string{"HOME=" + home, "PATH=" + bin + ":" + os.Getenv("PATH"), "XDG_RUNTIME_DIR=" + home}
	t.Cleanup(func() {
		m.runPlan(t, workers.DisplayRemovePlan())
		_ = l.Close()
		_ = os.RemoveAll(home)
	})
	return m
}

func look(t *testing.T, tool string) string {
	t.Helper()
	p, err := exec.LookPath(tool)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (m *displayMachine) write(t *testing.T, name, body string, mode fs.FileMode) {
	t.Helper()
	p := filepath.Join(m.home, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeScript(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func (m *displayMachine) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(m.home, name))
	return string(b)
}

func (m *displayMachine) sh(t *testing.T, script, stdin string) string {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Env = m.env
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close() // open while the command runs, as an install's is
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = in.Write([]byte(stdin))
	if err := cmd.Wait(); err != nil {
		t.Errorf("%v: %s\n%s", err, out.String(), script)
	}
	return out.String()
}

// runPlan runs a plan's commands as an install does.
func (m *displayMachine) runPlan(t *testing.T, plan *workers.InstallPlan) {
	t.Helper()
	m.sh(t, workers.InstallStartScript(workers.DisplayWorkDir), "")
	for _, c := range plan.Runs() {
		stdin := ""
		if c.DisplayToken {
			stdin = displayTestToken + "\n"
		}
		m.sh(t, workers.InstallScript(workers.DisplayWorkDir, c), stdin)
	}
	m.sh(t, workers.InstallEndScript(workers.DisplayWorkDir), "")
}

func (m *displayMachine) browser(t *testing.T) string {
	t.Helper()
	s, _ := workers.ReadDisplayState([]byte(m.sh(t, workers.DisplayStateScript(), "")))
	return s
}

func (m *displayMachine) waitFor(t *testing.T, what, state string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); m.browser(t) != state; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: the browser is %s, not %s", what, m.browser(t), state)
		}
	}
}

// browsers is how many of the stand-in Chromium run.
func (m *displayMachine) browsers() int {
	out, _ := exec.Command("pgrep", "-f", m.home+"/bin/chromium").Output()
	return len(strings.Fields(string(out)))
}

func (m *displayMachine) files(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(m.home, func(p string, _ fs.DirEntry, err error) error {
		if rel, _ := filepath.Rel(m.home, p); err == nil && rel != "browser-args" && rel != "browser-env" {
			out = append(out, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Set up twice there is one entry and one browser, the user's own files are as they were, and removed nothing is left.
func TestAWallDisplayIsSetUpRepairedAndRemoved(t *testing.T) {
	t.Parallel()
	m := newDisplayMachine(t)
	m.write(t, ".config/labwc/autostart", "swayidle &\n", 0o644)
	m.write(t, ".config/autostart/mine.desktop", "[Desktop Entry]\n", 0o644)
	m.write(t, ".config/chromium/Default/Preferences", "{}", 0o600)
	before := m.files(t)
	plan := displayCheck(goodProbe).Plan
	for _, round := range []string{"set up", "repaired"} {
		m.runPlan(t, plan)
		m.waitFor(t, round, "open")
		if n := m.browsers(); n != 1 {
			t.Errorf("%s: %d browsers", round, n)
		}
	}
	page := filepath.Join(m.home, workers.DisplayDir, "page.html")
	if fi, err := os.Stat(page); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the page: %v %v", fi, err)
	}
	if fi, err := os.Stat(filepath.Dir(page)); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("its folder: %v %v", fi, err)
	}
	if b := m.read(workers.DisplayDir + "/page.html"); !strings.Contains(b, `location.replace("`+displayAt+`#token=`+displayTestToken+`")`) {
		t.Errorf("the page is %s", b)
	}
	args := m.read("browser-args")
	if strings.Contains(args, displayTestToken) || !strings.Contains(args, "--kiosk") || !strings.Contains(args, "--user-data-dir="+m.home+"/"+workers.DisplayDir+"/profile") {
		t.Errorf("the browser's arguments:\n%s", args)
	}
	if env := m.read("browser-env"); env != "wayland wayland-7\n" {
		t.Errorf("the browser's desktop: %q", env)
	}
	if e := m.read(workers.DisplayEntry); !strings.Contains(e, `Exec=setsid /bin/sh "`+m.home+`/`+workers.DisplayDir+`/start.sh"`) {
		t.Errorf("the entry is %s", e)
	}
	if es, _ := os.ReadDir(filepath.Join(m.home, ".config/autostart")); len(es) != 2 {
		t.Errorf("the autostart folder has %v", es)
	}

	m.runPlan(t, workers.DisplayRemovePlan())
	if n := m.browsers(); n != 0 {
		t.Errorf("%d browsers after Remove", n)
	}
	if after := m.files(t); !slices.Equal(slices.DeleteFunc(after, func(f string) bool { return f == ".code-factory" }), before) {
		t.Errorf("after Remove there is\n%q\nand there was\n%q", after, before)
	}
	if m.read(".config/labwc/autostart") != "swayidle &\n" || m.read(".config/chromium/Default/Preferences") != "{}" {
		t.Error("the user's own files changed")
	}
	m.runPlan(t, workers.DisplayRemovePlan()) // again, with nothing there
}

// The page is private from the moment it exists, whatever the user's umask and whatever was there.
func TestAWallDisplaysPageIsNeverReadableByOthers(t *testing.T) {
	t.Parallel()
	m := newDisplayMachine(t)
	m.write(t, workers.DisplayDir+"/page.html", "old", 0o644)
	m.write(t, workers.DisplayDir+"/page.new", "cut short", 0o644)
	for _, c := range displayCheck(goodProbe).Plan.Commands {
		if !c.DisplayToken {
			continue
		}
		// The shell's own umask is open, and mv is a stand-in that notes the file it is given.
		m.write(t, "bin/mv", "#!/bin/sh\nstat -c %a page.new >~/mode\nexec "+look(t, "mv")+" \"$@\"\n", 0o755)
		m.sh(t, workers.InstallStartScript(workers.DisplayWorkDir), "")
		m.sh(t, "umask 000\n"+workers.InstallScript(workers.DisplayWorkDir, c), displayTestToken+"\n")
	}
	if got := m.read("mode"); got != "600\n" {
		t.Errorf("the page was written with mode %s", got)
	}
}

// A Pi that starts before the Mac answers waits for it, then opens the display; and one told to close while it waits does.
func TestAWallDisplayWaitsForTheMac(t *testing.T) {
	t.Parallel()
	m := newDisplayMachine(t)
	if err := os.Remove(filepath.Join(m.home, "mac-answers")); err != nil {
		t.Fatal(err)
	}
	plan := displayCheck(goodProbe).Plan
	m.runPlan(t, plan)
	m.waitFor(t, "with the Mac off", "waiting")
	m.runPlan(t, plan)
	m.waitFor(t, "repaired with the Mac off", "waiting")
	if m.browsers() != 0 {
		t.Error("the browser opened before the Mac answered")
	}
	m.write(t, "mac-answers", "", 0o600)
	m.waitFor(t, "once the Mac answers", "open")
}

// Closing a display that isn't running, while its state is asked for, leaves the process that has its old pid now alone.
func TestClosingAWallDisplaySparesAnotherProcess(t *testing.T) {
	t.Parallel()
	m := newDisplayMachine(t)
	other := exec.Command(look(t, "sleep"), "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = other.Wait(); close(ended) }()
	defer func() { _ = other.Process.Kill(); <-ended }()
	m.write(t, workers.DisplayDir+"/lock", "", 0o600)
	m.write(t, workers.DisplayDir+"/pid", strconv.Itoa(other.Process.Pid)+"\n", 0o600)
	asked := exec.Command("flock", "-s", filepath.Join(m.home, workers.DisplayDir, "lock"), "sh", "-c", "echo held; exec "+look(t, "sleep")+" 1")
	out, err := asked.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := asked.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Read(make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
	m.sh(t, displayCheck(goodProbe).Plan.Commands[0].Command, "")
	_ = asked.Wait()
	select {
	case <-ended:
		t.Error("it ended another process")
	case <-time.After(200 * time.Millisecond):
	}
}

// The probe reads the system's files, and changes nothing.
func TestAWallDisplaysProbeReadsTheMachine(t *testing.T) {
	t.Parallel()
	m := newDisplayMachine(t)
	if u, _ := exec.Command("uname", "-s").Output(); strings.TrimSpace(string(u)) != "Linux" {
		t.Skip("not on Linux")
	}
	m.write(t, "root/etc/rpi-issue", "", 0o644)
	m.write(t, "root/etc/lightdm/lightdm.conf", "[Seat:*]\n#autologin-user=no\nautologin-user=ann\nautologin-session=rpd-labwc\n", 0o644)
	m.write(t, "root/sys/class/drm/card1-HDMI-A-1/status", "connected\n", 0o644)
	m.write(t, "root/sys/class/drm/card1-HDMI-A-2/status", "disconnected\n", 0o644)
	m.write(t, "bin/systemctl", "#!/bin/sh\necho graphical.target\n", 0o755)
	m.write(t, "bin/labwc", "#!/bin/sh\n", 0o755)
	m.write(t, "bin/pgrep", "#!/bin/sh\n[ \"$4\" = labwc ]\n", 0o755)
	m.write(t, "bin/id", "#!/bin/sh\necho ann\n", 0o755)
	before := m.files(t)
	probe := func() workers.DisplayCheck {
		return workers.ReadDisplayProbe([]byte(m.sh(t, workers.DisplayProbeAt(m.home+"/root", []string{displayAt}), "")), []string{displayAt}).Check("pi", nil)
	}
	if c := probe(); len(c.Missing) != 0 || len(c.Warnings) != 0 || c.Address != displayAt {
		t.Errorf("a good Pi: %+v", c)
	}
	if after := m.files(t); !slices.Equal(after, before) {
		t.Errorf("the probe left %q", after)
	}
	m.write(t, ".config/labwc/autostart", "swayidle -w timeout 600 'wlopm --off \\*' &\n", 0o644)
	m.write(t, "root/sys/class/drm/card1-HDMI-A-1/status", "disconnected\n", 0o644)
	if err := os.Remove(filepath.Join(m.home, "mac-answers")); err != nil {
		t.Fatal(err)
	}
	c := probe()
	if !slices.Equal(kinds(c.Missing), []string{workers.DisplayScreen, workers.DisplayReach}) || !slices.Equal(kinds(c.Warnings), []string{workers.DisplayBlanking}) {
		t.Errorf("a bad Pi: %+v", c)
	}
}
