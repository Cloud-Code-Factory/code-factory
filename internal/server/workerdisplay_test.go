package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const goodPi = "os=pi\nuser=ann\nlabwc=yes\nsession=yes\nautologin=ann\nstarts=rpd-labwc\ntarget=graphical.target\n" +
	"chromium=yes\ncurl=yes\nscreen=yes\nreach=0\n"

// displaysRig is a server with the LAN level on and the workers pi and shelf, whose commands are noted and not run but for
// reading what they are sent on their input.
type displaysRig struct {
	*settingsRig
	mu    sync.Mutex
	probe map[string]string // what a look at a worker prints; "": it can't be reached
	state string            // what a look at a set-up display prints
	sent  []string          // the scripts sent, each after its worker's alias
	input string            // everything sent on a script's standard input
	fails string            // a script holding this fails
}

func startDisplays(t *testing.T, remote string) *displaysRig {
	t.Helper()
	d := &displaysRig{probe: map[string]string{"pi": goodPi, "shelf": goodPi}}
	d.settingsRig = startSettings(t, remote+`, "workers": [{"alias": "pi", "sessionsAtOnce": 1}, {"alias": "shelf", "sessionsAtOnce": 1},
		{"alias": "cloudy", "sessionsAtOnce": 1, "cloud": {"id": "cw_1", "host": "sprites.dev", "user": "cloudy"}}]`)
	store, err := cfstate.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	d.h.Uses = uses.New(window.InUseIn(store), d.sw.Cfg.Worker)
	d.h.Jobs = &jobs.Manager{Cfg: d.sw.Cfg, Store: store, Uses: d.h.Uses}
	d.h.Workers = &fakeChecker{results: map[string]workers.Readiness{}}
	d.h.RunOnWorker = func(_ context.Context, alias, script string) ([]byte, error) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.sent = append(d.sent, alias+": "+script)
		if d.probe[alias] == "" {
			return nil, errors.New("ssh " + alias + ": No route to host")
		}
		if strings.Contains(script, "rpi-issue") {
			return []byte(d.probe[alias]), nil
		}
		return []byte(d.state), nil
	}
	in := filepath.Join(t.TempDir(), "input")
	d.h.Displays = d.h.NewDisplays(func(ctx context.Context, alias, script string, _ bool) *exec.Cmd {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.sent = append(d.sent, alias+": "+script)
		run := "true"
		if d.fails != "" && strings.Contains(script, d.fails) {
			run = "false"
		} else if strings.Contains(script, "read -r secret") {
			run = `IFS= read -r l; echo "$l" >>"$0"; echo "it printed $l"`
		}
		return exec.CommandContext(ctx, "/bin/sh", "-c", run, in)
	})
	t.Cleanup(d.h.Displays.Close)
	d.input = in
	return d
}

func (d *displaysRig) read(t *testing.T, path string, v any) (int, string) {
	t.Helper()
	r := httptestRequest("GET", path, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Authorization", "Bearer "+d.local)
	return d.answer(t, r, v)
}

func (d *displaysRig) call(t *testing.T, path, body string, v any) (int, string) {
	t.Helper()
	return d.answer(t, d.post(path, body), v)
}

func (d *displaysRig) answer(t *testing.T, r *http.Request, v any) (int, string) {
	t.Helper()
	w := serve(d.h, r)
	b, _ := io.ReadAll(w.Result().Body)
	if v != nil && w.Code == http.StatusOK {
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	return w.Code, string(b)
}

func (d *displaysRig) check(t *testing.T, alias string) workers.DisplayCheck {
	t.Helper()
	var v struct{ Check workers.DisplayCheck }
	if code, body := d.call(t, "/api/worker/display/check", `{"alias":"`+alias+`"}`, &v); code != http.StatusOK {
		t.Fatalf("check: %d %s", code, body)
	}
	return v.Check
}

// run starts a plan and waits for its end.
func (d *displaysRig) run(t *testing.T, alias, plan, choice string) workers.Install {
	t.Helper()
	if code, body := d.call(t, "/api/worker/display", `{"alias":"`+alias+`","plan":"`+plan+`","choice":"`+choice+`"}`, nil); code != http.StatusOK {
		t.Fatalf("%s: %d %s", choice, code, body)
	}
	return d.h.Displays.Wait(t.Context(), alias)
}

func (d *displaysRig) wallDisplay(t *testing.T, alias string) string {
	t.Helper()
	var v server.Workers
	if code, body := d.read(t, "/api/workers", &v); code != http.StatusOK {
		t.Fatalf("workers: %d %s", code, body)
	}
	for _, w := range v.Workers {
		if w.Alias == alias {
			return w.WallDisplay
		}
	}
	return "no such worker"
}

func (d *displaysRig) scripts() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.sent)
}

const lanOn = `{"lan": {"enabled": true, "port": LANPORT}}`

// Nothing is written before the second click, a plan the machine changed under runs nothing, and what is set up is kept
// without its token, which is in no command, plan, output, log or answer.
func TestAWallDisplayIsSetUpFromTheMacWithItsTokenNowhereElse(t *testing.T) {
	var logged bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(was)
	d := startDisplays(t, lanOn)
	token := displayToken(t, d.dir)
	c := d.check(t, "pi")
	if len(c.Missing) != 0 || c.Plan == nil || !strings.HasSuffix(c.Address, "/display") {
		t.Fatalf("the check: %+v", c)
	}
	if n := len(d.scripts()); n != 1 || d.wallDisplay(t, "pi") != "" {
		t.Fatalf("%d scripts before the second click, the display %q", n, d.wallDisplay(t, "pi"))
	}

	d.probe["pi"] = strings.Replace(goodPi, "screen=yes\n", "", 1)
	if code, _ := d.call(t, "/api/worker/display", `{"alias":"pi","plan":"`+c.Plan.ID+`","choice":"set-up"}`, nil); code != http.StatusConflict {
		t.Errorf("with the screen gone: %d", code)
	}
	d.probe["pi"] = goodPi
	for _, body := range []string{`{"alias":"pi","plan":"touch ~/x","choice":"set-up"}`, `{"alias":"pi","plan":"","choice":"set-up"}`} {
		if code, _ := d.call(t, "/api/worker/display", body, nil); code != http.StatusConflict {
			t.Errorf("%s: %d", body, code)
		}
	}
	for _, choice := range []string{"", "link", "docker"} {
		if code, _ := d.call(t, "/api/worker/display", `{"alias":"pi","plan":"`+c.Plan.ID+`","choice":"`+choice+`"}`, nil); code != http.StatusBadRequest {
			t.Errorf("the choice %q: %d", choice, code)
		}
	}
	for _, s := range d.scripts() {
		if !strings.Contains(s, "rpi-issue") {
			t.Fatalf("it ran %s", s)
		}
	}

	st := d.run(t, "pi", c.Plan.ID, "set-up")
	if st.Phase != workers.InstallDone || st.Error != "" || d.wallDisplay(t, "pi") != "set-up" {
		t.Fatalf("set up: %+v, the display %q", st, d.wallDisplay(t, "pi"))
	}
	if b, _ := os.ReadFile(d.input); string(b) != token+"\n" {
		t.Errorf("the command read %q", b)
	}
	d.state = "addresses=192.0.2.7\nbrowser=open\n"
	var seen strings.Builder
	seen.WriteString(strings.Join(d.scripts(), "\n") + d.file(t) + logged.String())
	for _, path := range []string{"/api/worker/display?alias=pi", "/api/worker/display/state?alias=pi", "/api/workers", "/api/remote-access"} {
		_, body := d.read(t, path, nil)
		seen.WriteString(body)
	}
	_, body := d.call(t, "/api/worker/display/check", `{"alias":"pi"}`, nil)
	seen.WriteString(body)
	if !strings.Contains(seen.String(), "it printed (hidden)") {
		t.Errorf("the output isn't there to check: %s", seen.String())
	}
	if strings.Contains(seen.String(), token) {
		t.Error("the token is in a command, a plan, the output, the config, the log or an answer")
	}

	if st := d.run(t, "pi", workers.DisplayRemovePlan().ID, "remove"); st.Phase != workers.InstallDone || d.wallDisplay(t, "pi") != "" {
		t.Errorf("removed: %+v, the display %q", st, d.wallDisplay(t, "pi"))
	}
}

// The worker keeps the address that answers first, so the .local name is tried before the LAN address, which can change.
func TestAWallDisplayPrefersTheMacsLocalName(t *testing.T) {
	d := startDisplays(t, lanOn)
	displayToken(t, d.dir)
	if c := d.check(t, "pi"); !strings.HasPrefix(c.Address, "http://"+server.LocalHostName()+".local:") {
		t.Errorf("the address %q", c.Address)
	}
}

// The Mac's own part is named with the rest, and changed by nothing here.
func TestAWallDisplaysCheckNamesWhatTheMacLacks(t *testing.T) {
	d := startDisplays(t, `{"lan": {"port": LANPORT}}`)
	before := d.file(t)
	d.probe["pi"] = strings.Replace(goodPi, "chromium=yes\n", "", 1)
	var got []string
	c := d.check(t, "pi")
	for _, p := range c.Missing {
		got = append(got, p.Kind)
	}
	if !slices.Equal(got, []string{workers.DisplayLAN, workers.DisplayToken, workers.DisplayChromium}) || c.Plan != nil {
		t.Errorf("missing %q, plan %v", got, c.Plan)
	}
	if d.file(t) != before {
		t.Error("a check changed the config")
	}
	if _, ok := d.sw.PendingChange(); ok {
		t.Error("a check proposed a change")
	}
}

func TestWallDisplaysAreRefusedWhereThereIsNone(t *testing.T) {
	d := startDisplays(t, lanOn)
	displayToken(t, d.dir)
	for alias, want := range map[string]int{"cloudy": http.StatusConflict, "nobody": http.StatusNotFound} {
		if code, _ := d.call(t, "/api/worker/display/check", `{"alias":"`+alias+`"}`, nil); code != want {
			t.Errorf("%s: %d", alias, code)
		}
	}
	d.probe["pi"] = ""
	if code, body := d.call(t, "/api/worker/display/check", `{"alias":"pi"}`, nil); code != http.StatusBadGateway || !strings.Contains(body, "No route to host") {
		t.Errorf("unreachable: %d %s", code, body)
	}
}

// A setup cut short is known, so that it can be repaired or removed.
func TestAWallDisplayCutShortIsUnfinished(t *testing.T) {
	d := startDisplays(t, lanOn)
	displayToken(t, d.dir)
	d.fails = "start.sh <<"
	if st := d.run(t, "pi", d.check(t, "pi").Plan.ID, "set-up"); st.Phase != workers.InstallFailed || d.wallDisplay(t, "pi") != "unfinished" {
		t.Errorf("%+v, the display %q", st, d.wallDisplay(t, "pi"))
	}
	d.fails = "rm -rf ~/" + workers.DisplayDir
	if st := d.run(t, "pi", workers.DisplayRemovePlan().ID, "remove"); st.Phase != workers.InstallFailed || d.wallDisplay(t, "pi") != "unfinished" {
		t.Errorf("a remove that failed: %+v, the display %q", st, d.wallDisplay(t, "pi"))
	}
}

// Once the display link is replaced, the new one is sent to every worker set up, and one that can't be reached is named and
// stays offered.
func TestANewDisplayLinkIsSentToTheWorkersSetUp(t *testing.T) {
	d := startDisplays(t, lanOn)
	displayToken(t, d.dir)
	for _, alias := range []string{"pi", "shelf"} {
		d.run(t, alias, d.check(t, alias).Plan.ID, "set-up")
	}
	old := func() (out []string) {
		vs, _ := d.get()["oldDisplays"].([]any)
		for _, v := range vs {
			out = append(out, v.(string))
		}
		return out
	}
	if got := old(); len(got) != 0 {
		t.Fatalf("before: %q", got)
	}
	// Revoked, there is nothing to send, and nothing is done on them.
	sent := len(d.scripts())
	if err := d.sw.RevokeDisplayToken(); err != nil {
		t.Fatal(err)
	}
	if got := old(); len(got) != 0 || d.wallDisplay(t, "pi") != "old-link" || len(d.scripts()) != sent {
		t.Errorf("revoked: %q, the display %q", got, d.wallDisplay(t, "pi"))
	}
	next := strings.Repeat("e", 64)
	path := filepath.Join(d.dir, "display-token")
	if err := os.WriteFile(path, []byte(next+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if got := old(); !slices.Equal(got, []string{"pi", "shelf"}) {
		t.Fatalf("replaced: %q", got)
	}
	// Sent, but the browser didn't open: the worker has the new link all the same.
	d.fails = "setsid -f"
	if st := d.run(t, "shelf", d.check(t, "shelf").Plan.ID, "set-up"); st.Phase != workers.InstallFailed || !slices.Equal(old(), []string{"pi"}) {
		t.Errorf("a repair that failed once the link was written: %+v, old %q", st, old())
	}
	d.fails = ""
	if err := d.sw.Cfg.NoteWallDisplay("shelf", "older"); err != nil {
		t.Fatal(err)
	}
	// A screen that is off now still gets the link: it shows it later.
	d.probe["pi"] = strings.Replace(goodPi, "screen=yes\n", "", 1)
	d.probe["shelf"] = ""
	var v server.DisplayLinksSent
	code, body := d.call(t, "/api/display-link/send", `{}`, &v)
	if code != http.StatusOK || !slices.Equal(v.Sent, []string{"pi"}) || len(v.Failed) != 1 || v.Failed[0].Worker != "shelf" || !strings.Contains(v.Failed[0].Error, "No route") {
		t.Errorf("sent: %d %s", code, body)
	}
	if b, _ := os.ReadFile(d.input); !strings.HasSuffix(string(b), next+"\n") || strings.Contains(body, next) {
		t.Errorf("the worker got %q", b)
	}
	if got := old(); !slices.Equal(got, []string{"shelf"}) || d.wallDisplay(t, "pi") != "set-up" {
		t.Errorf("after: %q, the display %q", got, d.wallDisplay(t, "pi"))
	}
}

// themes are the theme the config file has for the worker's wall display, "none" without one, and the console's.
func (d *displaysRig) themes(t *testing.T, alias string) (kept, shown string) {
	t.Helper()
	cfg, err := config.Load(d.path)
	if err != nil {
		t.Fatal(err)
	}
	kept = "none"
	if wk, _ := cfg.Worker(alias); wk.WallDisplay != nil {
		kept = wk.WallDisplay.Theme
	}
	var v server.Workers
	if code, body := d.read(t, "/api/workers", &v); code != http.StatusOK {
		t.Fatalf("workers: %d %s", code, body)
	}
	for _, w := range v.Workers {
		if w.Alias == alias {
			shown = w.WallDisplayTheme
		}
	}
	return kept, shown
}

// Chosen as it is set up or later, a wall display's theme outlives every run but a remove, and setting it runs nothing.
func TestAWallDisplaysThemeIsKeptUntilItIsRemoved(t *testing.T) {
	d := startDisplays(t, lanOn)
	displayToken(t, d.dir)
	want := func(when, kept, shown string) {
		t.Helper()
		if k, s := d.themes(t, "pi"); k != kept || s != shown {
			t.Errorf("%s: %q in the config and %q in the console, want %q and %q", when, k, s, kept, shown)
		}
	}
	set := func(body string) int {
		t.Helper()
		code, _ := d.call(t, "/api/worker/display/theme", body, nil)
		return code
	}
	setUp := func(theme string) (int, workers.Install) {
		t.Helper()
		code, _ := d.call(t, "/api/worker/display", `{"alias":"pi","plan":"`+d.check(t, "pi").Plan.ID+`","choice":"set-up"`+theme+`}`, nil)
		return code, d.h.Displays.Wait(t.Context(), "pi")
	}

	if code := set(`{"alias":"pi","theme":"dark"}`); code != http.StatusConflict {
		t.Errorf("with no wall display: %d", code)
	}
	if code, _ := setUp(`,"theme":"sepia"`); code != http.StatusBadRequest {
		t.Errorf("a setup with an unknown theme: %d", code)
	}
	want("refused", "none", "")

	d.fails = "start.sh <<"
	if _, st := setUp(`,"theme":"dark"`); st.Phase != workers.InstallFailed {
		t.Fatalf("%+v", st)
	}
	want("a setup that failed", "dark", "dark")
	d.fails = ""
	for _, when := range []string{"set up", "repaired"} {
		if _, st := setUp(""); st.Phase != workers.InstallDone {
			t.Fatalf("%s: %+v", when, st)
		}
		want(when, "dark", "dark")
	}

	sent := len(d.scripts())
	for body, code := range map[string]int{`{"alias":"pi","theme":"sepia"}`: http.StatusBadRequest, `{"alias":"pi"}`: http.StatusBadRequest,
		`{"alias":"shelf","theme":"dark"}`: http.StatusConflict, `{"alias":"nobody","theme":"dark"}`: http.StatusNotFound} {
		if got := set(body); got != code {
			t.Errorf("%s: %d, want %d", body, got, code)
		}
	}
	want("after what was refused", "dark", "dark")
	if code := set(`{"alias":"pi","theme":"device"}`); code != http.StatusOK {
		t.Errorf("device: %d", code)
	}
	want("matching the device", "", "device")
	if code := set(`{"alias":"pi","theme":"light"}`); code != http.StatusOK {
		t.Errorf("light: %d", code)
	}
	want("light", "light", "light")
	if len(d.scripts()) != sent {
		t.Errorf("setting the theme ran %q", d.scripts()[sent:])
	}

	d.fails = "setsid -f"
	if _, st := setUp(""); st.Phase != workers.InstallFailed {
		t.Fatalf("%+v", st)
	}
	want("a repair that failed", "light", "light")
	d.fails = ""
	if err := d.sw.Cfg.NoteWallDisplay("pi", "older"); err != nil {
		t.Fatal(err)
	}
	if code, body := d.call(t, "/api/display-link/send", `{}`, nil); code != http.StatusOK || d.wallDisplay(t, "pi") != "set-up" {
		t.Fatalf("sent: %d %s", code, body)
	}
	want("sent a new link", "light", "light")

	d.fails = "rm -rf ~/" + workers.DisplayDir
	d.run(t, "pi", workers.DisplayRemovePlan().ID, "remove")
	want("a remove that failed", "light", "light")
	d.fails = ""
	d.run(t, "pi", workers.DisplayRemovePlan().ID, "remove")
	want("removed", "none", "")
	setUp("")
	want("set up again", "", "device")
}

// A set-up whose theme can't be saved is answered with its run, which goes on, and says why.
func TestASetUpWhoseThemeIsNotSavedIsStillAnsweredWithItsRun(t *testing.T) {
	d := startDisplays(t, lanOn)
	displayToken(t, d.dir)
	plan := d.check(t, "pi").Plan.ID
	d.run(t, "pi", plan, "set-up")
	if err := os.WriteFile(d.path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Install workers.Install
		Unsaved string
	}
	code, body := d.call(t, "/api/worker/display", `{"alias":"pi","plan":"`+plan+`","choice":"set-up","theme":"dark"}`, &v)
	if code != http.StatusOK || v.Install.Choice != workers.DisplaySetUp || !strings.Contains(v.Unsaved, "wasn't saved") {
		t.Errorf("%d %s", code, body)
	}
	if st := d.h.Displays.Wait(t.Context(), "pi"); st.Phase != workers.InstallDone {
		t.Errorf("%+v", st)
	}
}

// A set-up with a theme that rejoins a first one still looking at the worker is answered with that run, whose theme it has.
func TestASetUpRejoinedWhileItLooksKeepsItsOwnTheme(t *testing.T) {
	d := startDisplays(t, lanOn)
	displayToken(t, d.dir)
	plan := d.check(t, "pi").Plan.ID
	looking, goOn := make(chan struct{}), make(chan struct{})
	look := d.h.RunOnWorker
	d.h.RunOnWorker = func(ctx context.Context, alias, script string) ([]byte, error) {
		close(looking)
		<-goOn
		return look(ctx, alias, script)
	}
	ask := func(theme string) (int, string) {
		return d.call(t, "/api/worker/display", `{"alias":"pi","plan":"`+plan+`","choice":"set-up","theme":"`+theme+`"}`, nil)
	}
	first := make(chan int, 1)
	go func() {
		code, _ := ask("dark")
		first <- code
	}()
	<-looking
	code, body := ask("light")
	close(goOn)
	if code != http.StatusOK || !strings.Contains(body, `"install"`) {
		t.Errorf("rejoined: %d %s", code, body)
	}
	if code := <-first; code != http.StatusOK {
		t.Errorf("the first: %d", code)
	}
	if st := d.h.Displays.Wait(t.Context(), "pi"); st.Phase != workers.InstallDone {
		t.Fatalf("%+v", st)
	}
	if kept, _ := d.themes(t, "pi"); kept != "dark" {
		t.Errorf("the theme kept: %q", kept)
	}
}

// The state has when the machine last read the summary, by its address, which only the Mac's console gets.
func TestAWallDisplaysStateSaysWhenItLastRead(t *testing.T) {
	d := startDisplays(t, lanOn)
	token := displayToken(t, d.dir)
	d.state = "addresses=192.168.1.77 fd00::7\nbrowser=open\n"
	state := func() (v struct{ State workers.DisplayState }) {
		t.Helper()
		if code, body := d.read(t, "/api/worker/display/state?alias=pi", &v); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
		return v
	}
	if s := state().State; s.Browser != "open" || !s.LastRead.IsZero() {
		t.Errorf("before it read: %+v", s)
	}
	rm := startRemote(t, true)
	displayToken(t, rm.dir)
	read := func(from, token string) int {
		r := rm.as(token, "GET", "/api/display")
		r.RemoteAddr = from + ":40000"
		return serve(d.h.RemoteHandler(rm.guard), r).Code
	}
	sent := len(d.scripts())
	if code := read("192.168.1.78", token); code != http.StatusOK {
		t.Fatalf("another machine: %d", code)
	}
	if code := read("192.168.1.77", strings.Repeat("0", 64)); code == http.StatusOK {
		t.Fatal("the wrong token read it")
	}
	if len(d.scripts()) != sent {
		t.Error("reading the summary reached a worker")
	}
	if s := state().State; !s.LastRead.IsZero() {
		t.Errorf("after another machine read: %+v", s)
	}
	if code := read("192.168.1.77", token); code != http.StatusOK {
		t.Fatalf("the pi: %d", code)
	}
	if s := state().State; time.Since(s.LastRead) > time.Minute {
		t.Errorf("after it read: %+v", s)
	}
}

// Changing a worker's numbers keeps its wall display, and removing it ends its setup.
func TestAWallDisplayIsKeptWithItsWorker(t *testing.T) {
	d := startDisplays(t, lanOn)
	if err := d.sw.Cfg.NoteWallDisplay("pi", "x"); err != nil {
		t.Fatal(err)
	}
	if code, body := d.call(t, "/api/worker", `{"alias":"pi","sessionsAtOnce":2}`, nil); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	again, err := config.Load(d.path)
	if err != nil {
		t.Fatal(err)
	}
	if wk, _ := again.Worker("pi"); wk.WallDisplay == nil || wk.WallDisplay.Link != "x" || wk.SessionsAtOnce != 2 {
		t.Errorf("after a change: %+v", wk)
	}
	d.probe["pi"] = ""
	if code, body := d.call(t, "/api/worker/remove", `{"alias":"pi"}`, nil); code != http.StatusOK || d.wallDisplay(t, "pi") != "no such worker" {
		t.Errorf("removed: %d %s", code, body)
	}
}

// The real binary reaches the worker for a wall display: a check says what is missing, and a remove deletes the display's
// files there.
func TestTheBinaryChecksAndRemovesAWallDisplay(t *testing.T) {
	testharness.Parallel(t)
	s := gitHubWorker(t, testharness.Options{})
	var c struct{ Check workers.DisplayCheck }
	code, out := s.Post("/api/worker/display/check", `{"alias":"cf-test"}`)
	if err := json.Unmarshal(out, &c); err != nil || code != http.StatusOK || c.Check.Plan != nil ||
		!slices.ContainsFunc(c.Check.Missing, func(p workers.DisplayProblem) bool { return p.Kind == workers.DisplayLAN }) {
		t.Fatalf("the check: %d %s", code, out)
	}
	left := []string{filepath.Join(s.WorkerHome, workers.DisplayDir, "page.html"), filepath.Join(s.WorkerHome, workers.DisplayEntry)}
	for _, f := range left {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var v struct {
		Install workers.Install
		Remove  workers.InstallPlan
	}
	s.GetJSON("/api/worker/display?alias=cf-test", &v)
	if code, out := s.Post("/api/worker/display", `{"alias":"cf-test","plan":"`+v.Remove.ID+`","choice":"remove"}`); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, out)
	}
	s.WaitFor("the display to be removed", func() bool {
		s.GetJSON("/api/worker/display?alias=cf-test", &v)
		return v.Install.Phase == workers.InstallDone || v.Install.Phase == workers.InstallFailed
	})
	for _, f := range left {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) || v.Install.Error != "" {
			t.Errorf("%s: %v, %+v", f, err, v.Install)
		}
	}
}
