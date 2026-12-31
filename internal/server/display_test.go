package server_test

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// displayToken is a display token put in dir, as a confirmed change leaves it.
func displayToken(t *testing.T, dir string) string {
	t.Helper()
	token := strings.Repeat("d", 64)
	if err := os.WriteFile(filepath.Join(dir, "display-token"), []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return token
}

// as is a LAN request with token in place of the remote token.
func (rm *remote) as(token, method, path string) *http.Request {
	r := rm.request(method, path)
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}

// With no display token made, the summary refuses every token, the remote one and an empty one too, and asking makes
// none.
func TestWithoutADisplayTokenTheSummaryRefusesEveryToken(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, true)
	for _, token := range []string{strings.Repeat("d", 64), rm.remoteToken, ""} {
		if w := serve(rm.lan, rm.as(token, "GET", "/api/display")); w.Code != http.StatusUnauthorized {
			t.Errorf("token %q: %d %s", token, w.Code, w.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(rm.dir, "display-token")); !os.IsNotExist(err) {
		t.Errorf("a display token was made: %v", err)
	}
}

// The display token opens the summary alone among the API's routes, whatever the live terminal's switch, and none of
// the refusals counts as a wrong token. The public levels refuse it.
func TestTheDisplayTokenOpensOnlyTheSummary(t *testing.T) {
	testharness.Parallel(t)
	beforeTheToken := []string{"the console page", "the console's assets", "the install files", "the wall display"}
	for _, terminal := range []bool{false, true} {
		rm := startRemote(t, terminal)
		token := displayToken(t, rm.dir)
		asked := 0
		for pattern, rl := range server.Routes(rm.server) {
			method, path := routeRequest(pattern)
			got := outcomeOf(serve(rm.lan, jsonBody(rm.as(token, method, path), "{}")))
			want := onlyDisp
			switch {
			case rl == "the wall display's summary" || slices.Contains(beforeTheToken, rl):
				want = admitted
			case slices.Contains([]string{"the service worker", "the enroll page", "the sign-in page", "the Mac's page"}, rl):
				want = macsOnly
			default:
				asked++
			}
			if got != want {
				t.Errorf("terminal %v, %s (%s): %s, want %s", terminal, pattern, rl, got, want)
			}
		}
		if asked < 20 {
			t.Errorf("only %d API routes asked", asked)
		}
		if w := serve(rm.lan, rm.request("GET", "/api/state")); w.Code != http.StatusOK {
			t.Errorf("the address after the refusals: %d %s", w.Code, w.Body)
		}
	}
	in := startInternet(t, 443, true)
	token := displayToken(t, in.dir)
	in.enroll(t, "phone")
	session := in.signIn(t, "phone")
	for name, session := range map[string]string{"with a passkey session": session, "without": ""} {
		for _, path := range []string{"/api/display", "/api/state"} {
			r := in.request("GET", path, session)
			r.Header.Set("Authorization", "Bearer "+token)
			if w := serve(in.h, r); w.Code == http.StatusOK && !(session != "" && path == "/api/state") {
				t.Errorf("the Internet level, %s, %s: %d", name, path, w.Code)
			}
		}
	}
}

// A display's sign-in posts no notice and doesn't mark its address as seen: a console's first sign-in from there still
// posts one.
func TestADisplaysAddressStillPostsTheNewDeviceNotice(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	token := displayToken(t, rm.dir)
	if w := serve(rm.lan, rm.as(token, "GET", "/api/display")); w.Code != http.StatusOK {
		t.Fatalf("the summary: %d %s", w.Code, w.Body)
	}
	time.Sleep(50 * time.Millisecond) // the notice goes out in the background
	if got := rm.notes.all(); len(got) != 0 {
		t.Errorf("the display posted %v", got)
	}
	serve(rm.lan, rm.request("GET", "/api/state"))
	for end := time.Now().Add(5 * time.Second); len(rm.notes.all()) == 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if got := rm.notes.all(); len(got) != 1 {
		t.Errorf("the console's first sign-in posted %v", got)
	}
}

// Made-up display tokens count as wrong tokens.
func TestWrongDisplayTokensBlockTheAddress(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	token := displayToken(t, rm.dir)
	for range 5 {
		serve(rm.lan, rm.as(strings.Repeat("e", 64), "GET", "/api/display"))
	}
	if w := serve(rm.lan, rm.as(token, "GET", "/api/display")); w.Code != http.StatusTooManyRequests {
		t.Errorf("after five wrong tokens: %d", w.Code)
	}
}

// displayFile is the display token in the rig's folder, "" when there is none.
func (rig *settingsRig) displayFile(t *testing.T) string {
	t.Helper()
	token, err := server.ReadDisplayToken(rig.dir)
	if err != nil {
		t.Fatal(err)
	}
	return string(token)
}

// change proposes making or replacing the display token, and returns what waits.
func (rig *settingsRig) change(t *testing.T) server.RemoteChange {
	t.Helper()
	if w := serve(rig.h, rig.post("/api/display-token", "")); w.Code != http.StatusOK {
		t.Fatalf("propose: %d %s", w.Code, w.Body)
	}
	ch, ok := rig.sw.PendingChange()
	if !ok {
		t.Fatal("nothing waits")
	}
	return ch
}

// Creating and replacing the display token wait for the Mac: declined or lapsed, they leave it as it was. Confirming
// leaves config.json alone. Revoking applies at once, and drops a change to it that waits.
func TestDisplayTokenIsMadeOnlyOnceConfirmed(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	before := rig.file(t)

	ch := rig.change(t)
	if ch.Display != server.DisplayCreate || rig.displayFile(t) != "" || rig.get()["displayTokenMade"] != nil {
		t.Fatalf("proposed: %+v, token %q", ch, rig.displayFile(t))
	}
	for _, want := range []string{"private repos' titles", "unencrypted", "can't change anything"} {
		if !strings.Contains(ch.Describe(), want) {
			t.Errorf("the confirmation doesn't say %q:\n%s", want, ch.Describe())
		}
	}
	if err := rig.sw.Decline(ch.ID); err != nil || rig.displayFile(t) != "" {
		t.Fatalf("declined: %v, token %q", err, rig.displayFile(t))
	}
	ch = rig.change(t)
	rig.now = rig.now.Add(6 * time.Minute)
	if err := rig.sw.Confirm(ch.ID); err == nil || rig.displayFile(t) != "" {
		t.Fatalf("lapsed: %v, token %q", err, rig.displayFile(t))
	}
	if err := rig.sw.Confirm(rig.change(t).ID); err != nil {
		t.Fatal(err)
	}
	first := rig.displayFile(t)
	if len(first) != 64 || rig.get()["displayTokenMade"] == nil || rig.file(t) != before {
		t.Fatalf("confirmed: token %q, config\n%s", first, rig.file(t))
	}

	ch = rig.change(t)
	if ch.Display != server.DisplayReplace || rig.displayFile(t) != first || !strings.Contains(ch.Describe(), "every wall display stops") {
		t.Fatalf("a replacement proposed: %+v\n%s", ch, ch.Describe())
	}
	if err := rig.sw.Confirm(ch.ID); err != nil || rig.displayFile(t) == first || rig.displayFile(t) == "" {
		t.Fatalf("replaced: %v, token %q", err, rig.displayFile(t))
	}

	rig.change(t)
	if w := serve(rig.h, rig.post("/api/display-token/revoke", "")); w.Code != http.StatusOK || rig.displayFile(t) != "" {
		t.Fatalf("revoke: %d %s, token %q", w.Code, w.Body, rig.displayFile(t))
	}
	if ch, ok := rig.sw.PendingChange(); ok {
		t.Errorf("still waiting after the revoke: %+v", ch)
	}
}

// A replacement still waiting once the token has gone (from another process) isn't confirmed: it says it replaces one.
func TestAChangedDisplayTokenIsNotConfirmed(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	displayToken(t, rig.dir)
	ch := rig.change(t)
	if err := os.Remove(filepath.Join(rig.dir, "display-token")); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.Confirm(ch.ID); err == nil || rig.displayFile(t) != "" {
		t.Errorf("confirmed: %v, token %q", err, rig.displayFile(t))
	}
}

// With the LAN level off there is no display token to make, though one that is there can be revoked.
func TestDisplayTokenNeedsTheLANLevel(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{}`)
	if w := serve(rig.h, rig.post("/api/display-token", "")); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "On this network") {
		t.Errorf("propose: %d %s", w.Code, w.Body)
	}
	if _, ok := rig.sw.PendingChange(); ok {
		t.Error("a change waits")
	}
	displayToken(t, rig.dir)
	if w := serve(rig.h, rig.post("/api/display-token/revoke", "")); w.Code != http.StatusOK || rig.displayFile(t) != "" {
		t.Errorf("revoke: %d %s", w.Code, w.Body)
	}
}

// A change to the display token reads the config file's remote block: one another process (the CLI) wrote meanwhile is
// applied too, as Sync no longer sees it as changed.
func TestADisplayTokenChangeAppliesWhatAnotherProcessWrote(t *testing.T) {
	testharness.Parallel(t)
	for _, c := range []struct {
		path   string
		lanOff bool // else the LAN port changes
		code   int
	}{
		{"/api/display-token", true, http.StatusBadRequest},
		{"/api/display-token", false, http.StatusOK},
		{"/api/display-token/revoke", true, http.StatusOK},
		{"/api/display-token/revoke", false, http.StatusOK},
	} {
		rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
		cli, err := config.Load(rig.path)
		if err != nil {
			t.Fatal(err)
		}
		next := cli.RemoteAccess()
		if c.lanOff {
			next.LAN.Enabled = false
		} else {
			next.LAN.Port = freePort(t)
		}
		if err := cli.SetRemote(next); err != nil {
			t.Fatal(err)
		}
		if w := serve(rig.h, rig.post(c.path, "")); w.Code != c.code {
			t.Errorf("%s: %d %s", c.path, w.Code, w.Body)
		}
		rig.sw.Sync()
		if listening(rig.lanPort) || listening(next.LAN.Port) == c.lanOff {
			t.Errorf("%s: the listener isn't as the file says (LAN off: %t)", c.path, c.lanOff)
		}
	}
}

// A level that is down (its port taken) doesn't hold up a change to the display token: Sync tries it again, not this.
func TestADisplayTokenChangeDoesNotWaitOnALevelThatIsDown(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"port": LANPORT}}`)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	next := rig.sw.Cfg.RemoteAccess()
	next.LAN.Enabled, next.LAN.Port = true, taken.Addr().(*net.TCPAddr).Port
	rig.l.BindRetry = 10 * time.Millisecond
	if err := rig.sw.SetRemote(next); err == nil {
		t.Fatal("the LAN level started on a taken port")
	}
	rig.l.BindRetry = 20 * time.Second
	start := time.Now()
	ch, err := rig.sw.ProposeDisplayToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.Confirm(ch.ID); err != nil {
		t.Fatal(err)
	}
	if err := rig.sw.RevokeDisplayToken(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the changes took %v", d)
	}
	if rig.l.Err() == "" {
		t.Error("the listener forgot that the LAN level is down")
	}
}

// A config file that doesn't load doesn't stop a revoke.
func TestADisplayTokenIsRevokedWithABrokenConfigFile(t *testing.T) {
	testharness.Parallel(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	displayToken(t, dir)
	if err := os.WriteFile(path, []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (server.RemoteSwitch{Cfg: cfg, Dir: dir}).RevokeDisplayToken(); err != nil {
		t.Fatal(err)
	}
	if token, err := server.ReadDisplayToken(dir); err != nil || token != nil {
		t.Errorf("after a revoke: %q %v", token, err)
	}
}

// Revoking the display token refuses the display's next request and leaves the consoles signed in; rotating the remote
// token leaves the displays.
func TestTheTwoTokensEndApart(t *testing.T) {
	testharness.Parallel(t)
	rm := startRemote(t, false)
	token := displayToken(t, rm.dir)
	remoteToken, err := server.RotateRemoteToken(rm.dir)
	if err != nil {
		t.Fatal(err)
	}
	if w := serve(rm.lan, rm.as(token, "GET", "/api/display")); w.Code != http.StatusOK {
		t.Errorf("the display after a rotate: %d %s", w.Code, w.Body)
	}
	if err := (server.RemoteSwitch{Dir: rm.dir}).RevokeDisplayToken(); err != nil {
		t.Fatal(err)
	}
	if w := serve(rm.lan, rm.as(token, "GET", "/api/display")); w.Code != http.StatusUnauthorized {
		t.Errorf("the display after a revoke: %d %s", w.Code, w.Body)
	}
	if w := serve(rm.lan, rm.as(string(remoteToken), "GET", "/api/state")); w.Code != http.StatusOK {
		t.Errorf("the console after a revoke: %d %s", w.Code, w.Body)
	}
}

// Only the display link's page has the display token: no answer to the console's scripts does, and the page answers
// only a page load, by the Mac, with a token to show and the LAN level on.
func TestOnlyTheDisplayLinkPageShowsTheToken(t *testing.T) {
	testharness.Parallel(t)
	rig := startSettings(t, `{"lan": {"enabled": true, "port": LANPORT}}`)
	page := func(dest, token string) (int, string) {
		r := httptestRequest("GET", "/display-link?token="+token, "127.0.0.1:7390")
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Sec-Fetch-Dest", dest)
		w := serve(rig.h, r)
		return w.Code, w.Body.String()
	}
	if code, _ := page("document", rig.local); code != http.StatusNotFound {
		t.Errorf("with no display token: %d", code)
	}
	token := displayToken(t, rig.dir)
	code, body := page("document", rig.local)
	if code != http.StatusOK || !strings.Contains(body, "/display#token="+token) || !strings.Contains(body, `aria-label="QR code of the display link"`) {
		t.Fatalf("the page: %d %s", code, body)
	}
	for name, got := range map[string]int{
		"a script":        first(page("empty", rig.local)),
		"a frame":         first(page("iframe", rig.local)),
		"the wrong token": first(page("document", strings.Repeat("e", 64))),
	} {
		if got == http.StatusOK {
			t.Errorf("%s got the page", name)
		}
	}
	rig.change(t)
	for pattern := range server.Routes(rig.h) {
		method, path := routeRequest(pattern)
		if method != "GET" || path == "/api/term" {
			continue
		}
		r := httptestRequest(method, path+"?token="+rig.local, "127.0.0.1:7390")
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Authorization", "Bearer "+rig.local)
		if w := serve(rig.h, r); strings.Contains(w.Body.String(), token) {
			t.Errorf("%s carries the display token", pattern)
		}
	}
	for _, path := range []string{"/api/display-token", "/api/display-token/revoke"} {
		if w := serve(rig.h, rig.post(path, "")); strings.Contains(w.Body.String(), token) {
			t.Errorf("%s carries the display token", path)
		}
	}
	off := startSettings(t, `{}`)
	displayToken(t, off.dir)
	r := httptestRequest("GET", "/display-link?token="+off.local, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Sec-Fetch-Dest", "document")
	if w := serve(off.h, r); w.Code != http.StatusNotFound {
		t.Errorf("with the LAN level off: %d", w.Code)
	}
}

func first(code int, _ string) int { return code }

// wall is a server with jobs of its own and nothing running: what its summary shows.
type wall struct {
	s     *server.Server
	store *cfstate.Store
	reach *workers.Reach
}

func startWall(t *testing.T) *wall {
	t.Helper()
	return startWallWith(t, &config.Config{Repos: []config.Repo{{Name: "acme/widgets", Folder: "/secret/folder"}}, Workers: []config.Worker{{Alias: "forge"}}})
}

func startWallWith(t *testing.T, cfg *config.Config) *wall {
	t.Helper()
	store, err := cfstate.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	w := &wall{store: store, reach: &workers.Reach{}}
	w.s = server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(strings.Repeat("a", 64))})
	w.s.Jobs = &jobs.Manager{Cfg: cfg, Store: store, Reach: w.reach}
	return w
}

func (w *wall) add(t *testing.T, j cfstate.Job) {
	t.Helper()
	if err := w.store.Put(j); err != nil {
		t.Fatal(err)
	}
}

func (w *wall) summary(t *testing.T) (server.Display, string) {
	t.Helper()
	var d server.Display
	body := w.get(t, "/api/display", &d)
	return d, body
}

// get decodes what path answers into v, and returns it as it came.
func (w *wall) get(t *testing.T, path string, v any) string {
	t.Helper()
	r := httptestRequest("GET", path, "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	rec := serve(w.s, r)
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s (%v)", path, rec.Code, rec.Body, err)
	}
	return rec.Body.String()
}

// keys are the JSON fields of type t and of those in it, by dotted path.
func keys(t reflect.Type, at string) []string {
	for t.Kind() == reflect.Slice || t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		out = append(append(out, at+name), keys(t.Field(i).Type, at+name+".")...)
	}
	return out
}

// The summary has these fields and no others, and nothing it was made from but doesn't show gets out in them.
func TestTheSummaryHoldsOnlyWhatTheDisplayShows(t *testing.T) {
	testharness.Parallel(t)
	want := strings.Fields(`answeredAt dimmed theme page
		needsYou needsYou.repo needsYou.numbers needsYou.pullRequest needsYou.title needsYou.wait needsYou.seconds needsYouCount
		running running.repo running.numbers running.title running.worker running.workerKind running.status running.seconds running.unreachable runningCount finish
		failed failed.repo failed.title failedCount
		upNext upNext.repo upNext.numbers upNext.title upNext.auto upNextCount autoPaused
		accounts accounts.name accounts.left accounts.left.window accounts.left.percent accountCount
		workers workers.name workers.kind workers.health workers.figures workers.figures.cpu workers.figures.memory workers.figures.level workers.usageCents workerCount
		mac mac.cpu mac.memory mac.level graph graph.worker graph.cpu graph.memory`)
	if got := keys(reflect.TypeOf(server.Display{}), ""); !slices.Equal(got, want) {
		t.Errorf("the summary's fields:\n%q, want\n%q", got, want)
	}

	now := time.Now().UTC()
	secret := func(id string, status cfstate.Status) cfstate.Job {
		return cfstate.Job{ID: "secret-id-" + id, Repo: "acme/widgets", Kind: "issues", Numbers: []int{7}, Title: "Title " + id, Name: "secret-name",
			Status: status, SessionID: "secret-session", HookToken: "secret-hook", Worktree: "/secret/worktree", Branch: "secret-branch",
			Error: "secret-error", Waiting: "secret-screen", Started: now.Add(-time.Hour), Since: now.Add(-time.Minute)}
	}
	w := startWall(t)
	w.add(t, secret("running", cfstate.Working))
	w.add(t, secret("failed", cfstate.Failed))
	_, quiet := w.summary(t)
	w.add(t, secret("waiting", cfstate.NeedsYou))
	if err := w.store.PutTerminal(cfstate.Terminal{ID: "secret-terminal", Repo: "acme/widgets", Kind: "claude", Name: "widgets-claude-1", Worktree: "/secret/tree",
		Branch: "secret-branch", Waiting: "secret-screen", WaitKind: "screen", WaitSince: now}); err != nil {
		t.Fatal(err)
	}
	_, busy := w.summary(t)
	for name, body := range map[string]string{"quiet": quiet, "in a takeover": busy} {
		if strings.Contains(body, "secret") {
			t.Errorf("the summary, %s, carries what it doesn't show: %s", name, body)
		}
	}
	for _, want := range []string{"Title running", "Title failed"} {
		if !strings.Contains(quiet, want) {
			t.Errorf("no %q in %s", want, quiet)
		}
	}
	if !strings.Contains(busy, "Title waiting") || !strings.Contains(busy, "widgets-claude-1") {
		t.Errorf("Needs you: %s", busy)
	}
}

// Every kind of Needs you entry is in the summary, the longest waiting first, with its kind of wait and no more rows
// than fit; the other lists are down to their counts.
func TestTheSummaryNamesEveryKindOfWait(t *testing.T) {
	testharness.Parallel(t)
	now := time.Now().UTC()
	for name, c := range map[string]struct {
		status cfstate.Status
		kind   string
		want   string
	}{
		"a permission prompt":  {cfstate.NeedsYou, "permission_prompt", "permission"},
		"a question":           {cfstate.NeedsYou, "elicitation_dialog", "question"},
		"an idle prompt":       {cfstate.NeedsYou, "idle_prompt", "input"},
		"a prompt on screen":   {cfstate.NeedsYou, "screen", "screen"},
		"the folder trust":     {cfstate.NeedsYou, jobs.WaitTrust, "trust"},
		"the first-run setup":  {cfstate.NeedsYou, jobs.WaitSetup, "setup"},
		"a kind made later":    {cfstate.NeedsYou, "something_new", "other"},
		"a merge to click":     {cfstate.AwaitingMerge, "flow", "merge"},
		"a merge that stopped": {cfstate.MergeStuck, "flow", "merge-stuck"},
		"a stalled job":        {cfstate.Stalled, "flow", "stalled"},
		"nothing to build":     {cfstate.NothingToBuild, "flow", "nothing-to-build"},
		"a merge step untyped": {cfstate.PROpen, "flow", "screen"},
		"an answer":            {cfstate.NeedsYou, jobs.WaitAnswer, "question"},
		"an answer, PR open":   {cfstate.PROpen, jobs.WaitAnswer, "question"},
	} {
		w := startWall(t)
		w.add(t, cfstate.Job{ID: "r", Repo: "acme/widgets", Numbers: []int{1}, Title: "Runs", Status: cfstate.Working, Started: now})
		w.add(t, cfstate.Job{ID: "j", Repo: "acme/widgets", Numbers: []int{12, 14}, PR: 20, Title: "Waits", Status: c.status, WaitKind: c.kind,
			Waiting: "words", Started: now.Add(-time.Hour), Since: now.Add(-90 * time.Second)})
		d, body := w.summary(t)
		if d.NeedsYouCount != 1 || len(d.NeedsYou) != 1 || d.RunningCount != 1 || len(d.Running) != 0 {
			t.Errorf("%s: %s", name, body)
			continue
		}
		got := d.NeedsYou[0]
		if got.Wait != c.want || got.Title != "Waits" || got.PullRequest != 20 || !slices.Equal(got.Numbers, []int{12, 14}) || got.Seconds < 90 || got.Seconds > 120 {
			t.Errorf("%s: %+v", name, got)
		}
	}

	w := startWall(t)
	for i := range 6 {
		if err := w.store.PutTerminal(cfstate.Terminal{ID: string(rune('a' + i)), Repo: "acme/widgets", Name: "t" + string(rune('a'+i)), Kind: "claude", Issue: i + 1,
			Waiting: "x", WaitKind: "screen", WaitSince: now.Add(-time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	d, body := w.summary(t)
	if d.NeedsYouCount != 6 || len(d.NeedsYou) != 4 || d.NeedsYou[0].Title != "tf" || !slices.Equal(d.NeedsYou[0].Numbers, []int{6}) {
		t.Errorf("six terminals waiting: %s", body)
	}
}

// A failed job has its line until it is dismissed, without a takeover; a job recorded before jobs kept their title
// shows its name; a job on a worker that can't be reached says so; more jobs than fit are counted.
func TestTheSummarysRunningAndFailedJobs(t *testing.T) {
	testharness.Parallel(t)
	now := time.Now().UTC()
	w := startWall(t)
	w.add(t, cfstate.Job{ID: "f", Repo: "acme/widgets", Title: "Broke", Status: cfstate.Failed, Error: "why", Started: now.Add(-time.Hour)})
	w.add(t, cfstate.Job{ID: "w", Repo: "acme/widgets", Name: "widgets-spec-3", Numbers: []int{3}, Worker: "forge", Status: cfstate.Working, Started: now.Add(-2 * time.Minute)})
	w.add(t, cfstate.Job{ID: "e", Repo: "acme/widgets", Title: "Ended", Status: cfstate.Merged, Started: now})
	w.reach.Note("forge", workers.UnreachableError{Msg: "no route"})
	d, body := w.summary(t)
	if d.NeedsYouCount != 0 || d.FailedCount != 1 || !reflect.DeepEqual(d.Failed, []server.DisplayFailure{{Repo: "acme/widgets", Title: "Broke"}}) {
		t.Errorf("failed: %s", body)
	}
	if d.RunningCount != 1 || d.Running[0].Title != "widgets-spec-3" || d.Running[0].Worker != "forge" || !d.Running[0].Unreachable ||
		d.Running[0].Status != "working" || d.Running[0].Seconds < 120 {
		t.Errorf("running: %s", body)
	}
	if _, _, err := w.store.Update("f", func(j *cfstate.Job) bool { j.Dismissed = true; return true }); err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		w.add(t, cfstate.Job{ID: string(rune('A' + i)), Repo: "acme/widgets", Title: "More", Status: cfstate.Working, Started: now})
	}
	if d, body := w.summary(t); d.FailedCount != 0 || d.RunningCount != 6 || len(d.Running) != 4 {
		t.Errorf("dismissed, with six running: %s", body)
	}
}

// Up next is one item a repo, those with Auto on first and three at most, from the queues as last read; asking reads
// nothing from GitHub, even for a repo never read. A job started keeps its title.
func TestTheSummarysUpNext(t *testing.T) {
	testharness.Parallel(t)
	names := []string{"acme/a", "acme/b", "acme/c", "acme/d", "acme/empty"}
	o := testharness.Options{Issues: map[string][]testharness.Issue{}, Refresh: time.Hour}
	for i, name := range names {
		o.Repos = append(o.Repos, testharness.Repo{Name: name, Folder: testharness.GitRepo(t), IssuesPerGroup: 1})
		if name != "acme/empty" {
			o.Issues[name] = []testharness.Issue{{Number: 10*i + 1, Title: "First of " + name, Labels: []string{"ready-for-agent"}},
				{Number: 10*i + 2, Title: "Second of " + name, Labels: []string{"ready-for-agent"}}}
		}
	}
	s := testharness.Start(t, o)
	// Nothing is read for the summary: the queues are read by the console's own page.
	var d server.Display
	s.WaitFor("the queues to be read", func() bool {
		var st struct {
			Repos []struct {
				Queue []queueItem `json:"queue"`
			} `json:"repos"`
		}
		s.GetJSON("/api/state", &st)
		n := 0
		for _, r := range st.Repos {
			if len(r.Queue) == 2 {
				n++
			}
		}
		return n == 4
	})
	if code, b := s.Post("/api/pause", `{"on":true}`); code != http.StatusOK {
		t.Fatalf("pause: %d %s", code, b)
	}
	if code, b := s.Post("/api/auto", `{"repo":"acme/d","on":true}`); code != http.StatusOK {
		t.Fatalf("auto: %d %s", code, b)
	}
	// The page's own reads may still be under way: wait until none has started for a while.
	calls, since := len(s.Calls()), time.Now()
	s.WaitFor("GitHub reads to settle", func() bool {
		if n := len(s.Calls()); n != calls {
			calls, since = n, time.Now()
		}
		return time.Since(since) > 700*time.Millisecond
	})
	for range 5 {
		s.GetJSON("/api/display", &d)
	}
	if n := len(s.Calls()); n != calls {
		t.Errorf("the summary made %d GitHub calls: %v", n-calls, s.Calls()[calls:])
	}
	want := []server.DisplayNext{{Repo: "acme/d", Numbers: []int{31}, Title: "First of acme/d", Auto: "paused"},
		{Repo: "acme/a", Numbers: []int{1}, Title: "First of acme/a", Auto: "off"}, {Repo: "acme/b", Numbers: []int{11}, Title: "First of acme/b", Auto: "off"}}
	if !reflect.DeepEqual(d.UpNext, want) || d.UpNextCount != 4 || !d.AutoPaused {
		t.Errorf("up next: %+v (%d, paused %v)", d.UpNext, d.UpNextCount, d.AutoPaused)
	}
	if code, b := s.Post("/api/start", `{"repo":"acme/a","kind":"issues","numbers":[1]}`); code != http.StatusOK {
		t.Fatalf("start: %d %s", code, b)
	}
	d = server.Display{}
	s.GetJSON("/api/display", &d)
	for _, n := range d.UpNext {
		if slices.Contains(n.Numbers, 1) {
			t.Errorf("a running job's issue is up next: %+v", d.UpNext)
		}
	}
	if d.NeedsYouCount != 0 || d.RunningCount != 1 || d.Running[0].Title != "First of acme/a" {
		t.Errorf("a started job: %+v", d)
	}
}

// Before its queue was ever read, a repo has nothing up next, and asking starts no read.
func TestTheSummaryStartsNoRead(t *testing.T) {
	testharness.Parallel(t)
	w := startWall(t)
	if d, body := w.summary(t); len(d.UpNext) != 0 || len(d.Workers) != 1 || d.Workers[0].Health != "checking" {
		t.Errorf("nothing read yet: %s", body)
	}
	if _, read, _ := w.s.Jobs.LastQueue("acme/widgets"); read {
		t.Error("a read was started")
	}
}

// The summary's finish is the console's, in the Mac's zone, though the queue isn't read yet or its read failed: neither is
// an empty queue. With Auto on, that leaves the repo not estimated, unless a pause has its running jobs count alone. Asking
// reads nothing.
// Serial: it sets PATH (t.Setenv), which a parallel test can't.
func TestTheSummarysFinishWithoutAQueue(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	now := time.Now().UTC()
	for name, c := range map[string]struct{ auto, paused, finish bool }{
		"Auto off":         {false, false, true},
		"Auto on":          {true, false, false},
		"Auto on, paused":  {true, true, true},
		"Auto off, paused": {false, true, true},
	} {
		w := startWall(t)
		w.s.Jobs.Tmux = &tmux.Tmux{Bin: "tmux", Socket: "code-factory-finish-test"}
		w.add(t, cfstate.Job{ID: "m", Repo: "acme/widgets", Numbers: []int{3}, Status: cfstate.Merged, Started: now.Add(-3 * time.Hour), Since: now.Add(-2 * time.Hour)})
		w.add(t, cfstate.Job{ID: "r", Repo: "acme/widgets", Numbers: []int{5}, Status: cfstate.Working, Started: now.Add(-20 * time.Minute), Since: now.Add(-20 * time.Minute)})
		if _, err := w.store.UpdateAuto("acme/widgets", func(a *cfstate.Auto) bool { a.On, a.Since = c.auto, now.Add(-4*time.Hour); return true }); err != nil {
			t.Fatal(err)
		}
		if err := w.store.SetPaused(c.paused); err != nil {
			t.Fatal(err)
		}
		want := ""
		if c.finish {
			want = now.Add(40 * time.Minute).Local().Format(time.RFC3339) // the typical job length is 60m
		}
		if d, _ := w.summary(t); d.Finish != want {
			t.Errorf("%s, never read: finish %q, want %q", name, d.Finish, want)
		}
		if _, read, _ := w.s.Jobs.LastQueue("acme/widgets"); read {
			t.Errorf("%s: a read was started", name)
		}
		if _, err := w.s.Jobs.RefreshQueue(t.Context(), config.Repo{Name: "acme/widgets", Folder: "/secret/folder"}); err == nil {
			t.Fatal("the queue was read without gh")
		}
		if d, _ := w.summary(t); d.Finish != want {
			t.Errorf("%s, its read failed: finish %q, want %q", name, d.Finish, want)
		}
		var st estimateState
		w.get(t, "/api/state", &st)
		console := ""
		if st.Estimate != nil && st.Estimate.Finish != "" {
			at, err := time.Parse(time.RFC3339, st.Estimate.Finish)
			if err != nil {
				t.Fatal(err)
			}
			console = at.Local().Format(time.RFC3339)
		}
		if console != want {
			t.Errorf("%s: the console's finish is %q, want %q", name, console, want)
		}
	}
}

// With the real binary: a display token asked for in the console and confirmed with the CLI is on the display link's
// page, and gone from it once revoked. The harness keeps the LAN listener on loopback, whose peers the guard refuses, so
// what the token opens there is tested in process, above.
func TestADisplayLinkIsMadeWithTheCLIsConfirm(t *testing.T) {
	testharness.Parallel(t)
	remote, _ := json.Marshal(map[string]any{"lan": map[string]any{"enabled": true, "port": freePort(t)}})
	s, _ := widgets(t, testharness.Options{Remote: remote})
	link := regexp.MustCompile(`/display#token=([0-9a-f]{64})`)
	page := func() (int, []byte) {
		r := s.Request("GET", "/display-link?token="+s.Token, nil)
		r.Header.Set("Sec-Fetch-Dest", "document")
		return s.Do(r)
	}
	s.WaitFor("the LAN level", func() bool {
		code, _ := s.Post("/api/display-token", "")
		return code == http.StatusOK
	})
	if code, b := page(); code != http.StatusNotFound {
		t.Fatalf("the page before the confirm: %d %s", code, b)
	}
	s.Confirm()
	code, b := page()
	m := link.FindSubmatch(b)
	if code != http.StatusOK || m == nil {
		t.Fatalf("the display link's page: %d %s", code, b)
	}
	if code, b := s.Post("/api/display-token", ""); code != http.StatusOK {
		t.Fatalf("propose a replacement: %d %s", code, b)
	}
	s.Confirm()
	if _, b := page(); link.FindSubmatch(b) == nil || string(link.FindSubmatch(b)[1]) == string(m[1]) {
		t.Errorf("the link wasn't replaced: %s", b)
	}
	if code, b := s.Post("/api/display-token/revoke", ""); code != http.StatusOK {
		t.Fatalf("revoke: %d %s", code, b)
	}
	if code, b := page(); code != http.StatusNotFound {
		t.Errorf("the page after the revoke: %d %s", code, b)
	}
}

// With more workers than fit, one with a problem is never among those left out.
func TestAWorkerWithAProblemIsNeverLeftOut(t *testing.T) {
	testharness.Parallel(t)
	cfg := &config.Config{}
	for _, alias := range []string{"a", "b", "c", "bad"} {
		cfg.Workers = append(cfg.Workers, config.Worker{Alias: alias})
	}
	w := startWallWith(t, cfg)
	w.s.Workers = &workers.Monitor{SSH: workers.SSH{Bin: "/usr/bin/false"}, Accounts: func() []workers.Account { return nil }}
	w.s.Workers.Check(t.Context(), "bad")
	d, body := w.summary(t)
	if d.WorkerCount != 4 || len(d.Workers) != 3 || d.Workers[0] != (server.DisplayWorker{Name: "bad", Kind: "own", Health: "problem"}) {
		t.Errorf("workers: %s", body)
	}
}

// A worker being set up says so, whatever its checks find.
func TestTheSummarySaysAWorkerIsBeingSetUp(t *testing.T) {
	testharness.Parallel(t)
	w := startWallWith(t, &config.Config{Workers: []config.Worker{{Alias: "box", SettingUp: true}}})
	if d, body := w.summary(t); len(d.Workers) != 1 || d.Workers[0].Health != "setting-up" {
		t.Errorf("workers: %s", body)
	}
}

// The page is served with its own name in it, the one the summary gives.
func TestTheDisplayPageNamesItself(t *testing.T) {
	testharness.Parallel(t)
	w := startWall(t)
	built := fstest.MapFS{"display.html": {Data: []byte(`<!doctype html><meta name="display-page" content="" />`)}}
	s := server.New(&config.Config{}, built, &server.Guard{Port: 7390, Token: []byte(strings.Repeat("a", 64))})
	w.s = s
	d, _ := w.summary(t)
	r := httptestRequest("GET", "/display", "127.0.0.1:7390")
	r.RemoteAddr = "127.0.0.1:50000"
	if got := serve(s, r).Body.String(); d.Page == "" || !strings.Contains(got, `content="`+d.Page+`"`) {
		t.Errorf("page %q, served %s", d.Page, got)
	}
}
