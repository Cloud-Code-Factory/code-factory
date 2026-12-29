package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A remote device never names a folder on the Mac (ADR 0009): adding a repo from a folder, a repo's folder, adding an
// account and an account's config folder are the Mac's alone, at every level, whatever remote.allowTerminal says. Adding
// a repo by its GitHub name goes with the live terminal (remoteaddrepo_test.go).

const foldersConfig = `{
  "repos": [{"name": "acme/widgets", "folder": "/tmp", "account": "", "sessionsAtOnce": 1, "merge": "ask", "workerTools": ["just"], "workerToolInstalls": {"just": "get just"}}],
  "accounts": [{"name": "work", "configDir": "/tmp/claude-work"}, {"name": "spare", "configDir": "/tmp/claude-spare"}]
}`

// foldersRig is one server on a config file, reached from the Mac (loopback, the local token), from a tablet at the
// LAN level, and from a phone at the Internet level with a passkey session.
type foldersRig struct {
	path    string
	local   string
	h       *server.Server
	lan     *remote
	inet    *inet
	session string
}

func startFolders(t *testing.T, allowTerminal bool) *foldersRig {
	t.Helper()
	return startFoldersWith(t, allowTerminal, foldersConfig)
}

// startFoldersWith is startFolders on the config text.
func startFoldersWith(t *testing.T, allowTerminal bool, text string) *foldersRig {
	t.Helper()
	rig := &foldersRig{local: strings.Repeat("a", 64), path: filepath.Join(t.TempDir(), "config.json")}
	if err := os.WriteFile(rig.path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	rig.h = server.New(cfg, os.DirFS(t.TempDir()), &server.Guard{Port: 7390, Token: []byte(rig.local)})
	rig.lan = startRemote(t, allowTerminal)
	rig.lan.lan = rig.h.RemoteHandler(rig.lan.guard)
	rig.inet = startInternet(t, 443, allowTerminal)
	rig.inet.h = rig.h.RemoteHandler(rig.inet.guard)
	rig.inet.enroll(t, "phone")
	rig.session = rig.inet.signIn(t, "phone")
	return rig
}

func withBody(r *http.Request, body string) *http.Request {
	r.Header.Set("Content-Type", "application/json")
	r.Body = ioNopCloser(body)
	return r
}

// post is POST path with body from where: "mac", "lan" or "internet".
func (rig *foldersRig) post(where, path, body string) (int, string) {
	return rig.do(where, "POST", path, body)
}

// get is GET path from where.
func (rig *foldersRig) get(where, path string) (int, string) {
	return rig.do(where, "GET", path, "")
}

func (rig *foldersRig) do(where, method, path, body string) (int, string) {
	var w interface {
		Result() *http.Response
	}
	var r *http.Request
	switch where {
	case "mac":
		r = httptestRequest(method, path, "127.0.0.1:7390")
		r.RemoteAddr = "127.0.0.1:50000"
		r.Header.Set("Origin", "http://127.0.0.1:7390")
		r.Header.Set("Authorization", "Bearer "+rig.local)
	case "lan":
		r = rig.lan.request(method, path)
	default:
		r = rig.inet.request(method, path, rig.session)
	}
	if method != "GET" {
		r = withBody(r, body)
	}
	switch where {
	case "mac":
		w = serve(rig.h, r)
	case "lan":
		w = serve(rig.lan.lan, r)
	default:
		w = serve(rig.inet.h, r)
	}
	resp := w.Result()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (rig *foldersRig) file(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (rig *foldersRig) config(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(rig.path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

var remoteLevels = []string{"lan", "internet"}

// A repo edit carrying a folder, the switch to or from its own clone or install commands, or an account edit carrying a config folder, is refused whole from a remote device,
// even when the folder is the one saved: none of its other fields are applied either.
func TestRemoteCantChangeAFolder(t *testing.T) {
	testharness.Parallel(t)
	for _, allow := range []bool{false, true} {
		for _, where := range remoteLevels {
			rig := startFolders(t, allow)
			was := rig.file(t)
			for _, c := range [][2]string{
				{"/api/repo", `{"name": "acme/widgets", "folder": "/tmp", "sessionsAtOnce": 3}`},
				{"/api/repo", `{"name": "acme/widgets", "ownClone": true, "sessionsAtOnce": 3}`},
				{"/api/repo", `{"name": "acme/widgets", "ownClone": false, "sessionsAtOnce": 3}`},
				{"/api/repo", `{"name": "acme/widgets", "workerToolInstalls": {"just": "get just"}, "sessionsAtOnce": 3}`},
				{"/api/repo", `{"name": "acme/widgets", "workerToolInstalls": {}, "sessionsAtOnce": 3}`},
				{"/api/account", `{"name": "work", "configDir": "/tmp/claude-work", "usageCap": 50}`},
			} {
				code, msg := rig.post(where, c[0], c[1])
				if code != http.StatusForbidden || !strings.Contains(msg, "only from the Mac") {
					t.Errorf("allowTerminal %v, %s, POST %s %s: %d %s", allow, where, c[0], c[1], code, msg)
				}
			}
			if rig.file(t) != was {
				t.Errorf("allowTerminal %v, %s: the config file changed", allow, where)
			}
		}
	}
}

// Every other field of a repo or an account still saves from a remote device, and removing them still works.
func TestRemoteStillEditsTheOtherFields(t *testing.T) {
	testharness.Parallel(t)
	for _, where := range remoteLevels {
		rig := startFolders(t, false)
		if code, msg := rig.post(where, "/api/repo", `{"name": "acme/widgets", "account": "work", "sessionsAtOnce": 3,
			"issuesPerGroup": 4, "onlyAssignedToMe": true, "labels": {"ready": "go", "inProgress": "doing", "triage": "look"},
			"skipLabels": ["blocked"], "merge": "auto", "whereJobsRun": "workers-first", "neverUseWorkers": false, "workerTools": ["make"], "model": "sonnet"}`); code != http.StatusOK {
			t.Fatalf("%s: editing the repo: %d %s", where, code, msg)
		}
		r, _ := rig.config(t).Repo("acme/widgets")
		if r.Folder != "/tmp" || r.Account != "work" || r.SessionsAtOnce != 3 || r.GroupSize() != 4 || !r.OnlyAssignedToMe ||
			r.Labels.Ready != "go" || len(r.SkipLabels) != 1 || r.Merge != config.MergeAuto || r.WhereJobsRun != config.WorkersFirst || r.NeverUseWorkers || len(r.WorkerTools) != 1 || r.Model != config.ModelSonnet {
			t.Errorf("%s: the repo as saved: %+v", where, r)
		}
		if code, msg := rig.post(where, "/api/default-model", `{"model": "sonnet"}`); code != http.StatusOK || rig.config(t).GlobalModel() != config.ModelSonnet {
			t.Errorf("%s: the default model: %d %s, saved as %s", where, code, msg, rig.config(t).GlobalModel())
		}
		if code, msg := rig.post(where, "/api/skip-close-terminal-confirm", `{"skip": true}`); code != http.StatusOK || !rig.config(t).SkipsCloseTerminalConfirm() {
			t.Errorf("%s: skipping the close terminal dialog: %d %s", where, code, msg)
		}
		if code, msg := rig.post(where, "/api/account", `{"name": "spare", "newName": "extra", "usageCap": 55,
			"loadHomeClaudeMd": true, "loadHomeClaudeMdOnWorkers": true}`); code != http.StatusOK {
			t.Fatalf("%s: editing the account: %d %s", where, code, msg)
		}
		a, ok := rig.config(t).Account("extra")
		if !ok || a.ConfigDir != "/tmp/claude-spare" || a.UsageCap != 55 || !a.LoadHomeClaudeMd || !a.LoadHomeClaudeMdOnWorkers {
			t.Errorf("%s: the account as saved: %+v %v", where, a, ok)
		}
		if code, msg := rig.post(where, "/api/account/remove", `{"name": "extra"}`); code != http.StatusOK {
			t.Errorf("%s: removing the account: %d %s", where, code, msg)
		}
		if code, msg := rig.post(where, "/api/remove-repo", `{"name": "acme/widgets"}`); code != http.StatusOK {
			t.Errorf("%s: removing the repo: %d %s", where, code, msg)
		}
		cfg := rig.config(t)
		if _, ok := cfg.Repo("acme/widgets"); ok {
			t.Errorf("%s: the repo is still there", where)
		}
		if _, ok := cfg.Account("extra"); ok {
			t.Errorf("%s: the account is still there", where)
		}
	}
}

// A remote device sees a repo's install commands and edits the list of names, which drops the command of one it takes off.
func TestRemoteEditsTheToolsAndSeesTheirInstallCommands(t *testing.T) {
	testharness.Parallel(t)
	for _, where := range remoteLevels {
		rig := startFolders(t, false)
		code, b := rig.post(where, "/api/repo", `{"name": "acme/widgets", "workerTools": ["just", "make"]}`)
		if code != http.StatusOK || !strings.Contains(b, `"workerToolInstalls":{"just":"get just"}`) {
			t.Errorf("%s: a name added: %d %s", where, code, b)
		}
		if code, b = rig.post(where, "/api/repo", `{"name": "acme/widgets", "workerTools": ["make"]}`); code != http.StatusOK || !strings.Contains(b, `"workerToolInstalls":{}`) {
			t.Errorf("%s: a name taken off: %d %s", where, code, b)
		}
	}
}

// On the Mac, the folders work as before: Add repo, a repo's folder, Add account and an account's config folder.
func TestTheMacStillNamesFolders(t *testing.T) {
	testharness.Parallel(t)
	rig := startFolders(t, false)
	other := checkout(t, "git@github.com:acme/widgets.git")
	if code, msg := rig.post("mac", "/api/repo", `{"name": "acme/widgets", "folder": `+jsonString(other)+`}`); code != http.StatusOK {
		t.Errorf("a repo's folder: %d %s", code, msg)
	}
	if code, msg := rig.post("mac", "/api/repos", `{"folder": `+jsonString(checkout(t, "git@github.com:acme/gears.git"))+`}`); code != http.StatusOK {
		t.Errorf("Add repo: %d %s", code, msg)
	}
	if code, msg := rig.post("mac", "/api/account", `{"name": "work", "configDir": "/tmp/claude-elsewhere"}`); code != http.StatusOK {
		t.Errorf("an account's config folder: %d %s", code, msg)
	}
	if code, msg := rig.post("mac", "/api/accounts", `{"name": "home", "configDir": "/tmp/claude-home"}`); code != http.StatusOK {
		t.Errorf("Add account: %d %s", code, msg)
	}
	cfg := rig.config(t)
	if r, _ := cfg.Repo("acme/widgets"); r.Folder == "/tmp" {
		t.Errorf("the repo's folder didn't change: %+v", r)
	}
	if _, ok := cfg.Repo("acme/gears"); !ok {
		t.Error("the added repo isn't in the config")
	}
	if a, _ := cfg.Account("work"); a.ConfigDir != "/tmp/claude-elsewhere" {
		t.Errorf("the account's config folder: %+v", a)
	}
	if _, ok := cfg.Account("home"); !ok {
		t.Error("the added account isn't in the config")
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
