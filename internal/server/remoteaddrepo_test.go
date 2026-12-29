package server_test

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A remote device adds a repo by its GitHub name, and lists the repos it can add, only with the live terminal allowed
// there. It never names a folder (ADR 0009).

// addRig is a console reached from the Mac or from a device signed in at one level.
type addRig struct {
	path string // its config file
	do   func(method, path, body string) (int, string)
}

func (a addRig) config(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(a.path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func (a addRig) file(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// addLevels are the levels a remote device comes in at.
var addLevels = []string{"lan", "internet", "relay"}

// startAdd is a fresh console asked from where: "mac", or a device at one of addLevels.
func startAdd(t *testing.T, where string, allowTerminal bool) addRig {
	t.Helper()
	if where == "relay" {
		rig := relayOn(t, fmt.Sprintf(`, "allowTerminal": %v`, allowTerminal))
		phone, _ := rig.signedIn(t)
		return addRig{rig.path, func(method, path, body string) (int, string) {
			code, b, _ := phone.call(method, path, body)
			return code, string(b)
		}}
	}
	rig := startFolders(t, allowTerminal)
	return addRig{rig.path, func(method, path, body string) (int, string) { return rig.do(where, method, path, body) }}
}

// eachLevel runs check at each level, with the live terminal allowed and not.
func eachLevel(t *testing.T, check func(t *testing.T, a addRig, allowTerminal bool)) {
	t.Helper()
	for _, where := range addLevels {
		for _, allow := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, terminal %v", where, allow), func(t *testing.T) { check(t, startAdd(t, where, allow), allow) })
		}
	}
}

// With the live terminal allowed, a device at any level lists the repos and adds one by its name, which then has no
// folder. Without it, both are refused, and nothing is saved.
func TestRemoteAddsARepoByNameOnlyWithTheTerminal(t *testing.T) {
	testharness.Serial(t)
	testharness.Start(t, testharness.Options{Me: "me", MyRepos: []testharness.MyRepo{{Name: "me/dotfiles", Pushed: pushed(1)}}}).UseFakesHere()
	eachLevel(t, func(t *testing.T, a addRig, allow bool) {
		was := a.file(t)
		listCode, list := a.do("GET", "/api/github-repos", "")
		addCode, added := a.do("POST", "/api/repos", `{"name": "https://github.com/me/dotfiles", "sessionsAtOnce": 2}`)
		if !allow {
			for what, got := range map[string]struct {
				code int
				msg  string
			}{"list": {listCode, list}, "add": {addCode, added}} {
				if got.code != http.StatusForbidden || !strings.Contains(got.msg, "the live terminal isn't allowed") {
					t.Errorf("%s: %d %s", what, got.code, got.msg)
				}
			}
			if a.file(t) != was {
				t.Error("the config file changed")
			}
			return
		}
		if listCode != http.StatusOK || !strings.Contains(list, `"me/dotfiles"`) {
			t.Errorf("list: %d %s", listCode, list)
		}
		if addCode != http.StatusOK {
			t.Fatalf("add: %d %s", addCode, added)
		}
		if r, ok := a.config(t).Repo("me/dotfiles"); !ok || r.Folder != "" || r.SessionsAtOnce != 2 {
			t.Errorf("saved %+v, %v", r, ok)
		}
	})
}

// A request to add a repo that carries a folder, a blank one and one beside a name too, is refused whole from a device
// at any level, with the terminal allowed or not.
func TestRemoteCantAddARepoFromAFolder(t *testing.T) {
	testharness.Serial(t)
	testharness.Start(t, testharness.Options{Me: "me"}).UseFakesHere()
	folder := jsonString(checkout(t, "git@github.com:acme/gears.git"))
	eachLevel(t, func(t *testing.T, a addRig, _ bool) {
		was := a.file(t)
		for _, body := range []string{
			`{"folder": ` + folder + `, "sessionsAtOnce": 1}`,
			`{"name": "acme/gears", "folder": ` + folder + `}`,
			`{"name": "acme/gears", "Folder": ` + folder + `}`, // Go's JSON takes a field's name in any case
			`{"name": "acme/gears", "folder": ""}`,
			`{"name": "acme/gears", "folder": " "}`,
		} {
			if code, msg := a.do("POST", "/api/repos", body); code != http.StatusForbidden || !strings.Contains(msg, "only from the Mac") {
				t.Errorf("%s: %d %s", body, code, msg)
			}
		}
		if a.file(t) != was {
			t.Error("the config file changed")
		}
	})
}

// Setup, adding an account and the folder picker stay the Mac's alone at every level, whatever is allowed.
func TestRemoteCantSetUpAddAnAccountOrPickAFolder(t *testing.T) {
	testharness.Parallel(t)
	eachLevel(t, func(t *testing.T, a addRig, _ bool) {
		was := a.file(t)
		for _, c := range [][3]string{
			{"POST", "/api/setup", `{"repo": {"name": "acme/gears"}}`},
			{"GET", "/api/setup/claude-folders", ""},
			{"POST", "/api/accounts", `{"name": "evil", "configDir": "/tmp/evil"}`},
			{"POST", "/api/choose-folder", `{"kind": "repo"}`},
		} {
			if code, msg := a.do(c[0], c[1], c[2]); code != http.StatusForbidden || !strings.Contains(msg, "only from the Mac") {
				t.Errorf("%s %s: %d %s", c[0], c[1], code, msg)
			}
		}
		if a.file(t) != was {
			t.Error("the config file changed")
		}
	})
}

// The Mac's own console adds a repo by name and lists them with the live terminal off for other devices.
func TestTheMacAddsByNameWithTheTerminalOff(t *testing.T) {
	testharness.Serial(t)
	testharness.Start(t, testharness.Options{Me: "me"}).UseFakesHere()
	a := startAdd(t, "mac", false)
	if code, msg := a.do("GET", "/api/github-repos", ""); code != http.StatusOK {
		t.Errorf("list: %d %s", code, msg)
	}
	if code, msg := a.do("POST", "/api/repos", `{"name": "acme/gears", "folder": ""}`); code != http.StatusOK {
		t.Errorf("add: %d %s", code, msg)
	}
	var names []string
	for _, r := range a.config(t).Repos {
		names = append(names, r.Name)
	}
	if !slices.Contains(names, "acme/gears") {
		t.Errorf("repos %v", names)
	}
}
