package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// configFile is the bytes of the config file the harness started the server with.
func configFile(t *testing.T, s *testharness.Server) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(s.Dir), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func savedAccounts(t *testing.T, s *testharness.Server) []testharness.Account {
	t.Helper()
	var c struct {
		Accounts []testharness.Account `json:"accounts"`
	}
	if err := json.Unmarshal(configFile(t, s), &c); err != nil {
		t.Fatal(err)
	}
	return c.Accounts
}

func postJSON(t *testing.T, s *testharness.Server, path string, body any) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	code, out := s.Post(path, string(b))
	return code, string(out)
}

// checkedWith says whether the server ran its account check (claude auth status) with this config folder.
func checkedWith(s *testharness.Server, dir string) bool {
	return slices.ContainsFunc(s.AccountChecks(), func(c testharness.ClaudeCall) bool { return c.Env["CLAUDE_CONFIG_DIR"] == dir })
}

// Add saves a named account to config.json, ~/ expanded, and it shows in the state with its login check.
func TestAddAnAccountSavesItAndChecksItsLogin(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}}})
	dir := t.TempDir()
	if code, out := postJSON(t, s, "/api/accounts", map[string]string{"name": "work", "configDir": dir}); code != http.StatusOK {
		t.Fatalf("add: %d %s", code, out)
	}
	if got := savedAccounts(t, s); !slices.Equal(got, []testharness.Account{{Name: "work", ConfigDir: dir}}) {
		t.Errorf("saved accounts %+v", got)
	}
	s.WaitFor("the work account checked", func() bool {
		a, ok := accountNamed(accountsNow(t, s), "work")
		return ok && a.LoggedIn && a.Plan != ""
	})
	if !checkedWith(s, dir) {
		t.Errorf("no account check with CLAUDE_CONFIG_DIR %s", dir)
	}

	home := s.Home
	if code, out := postJSON(t, s, "/api/accounts", map[string]string{"name": "play", "configDir": "~/.claude-play"}); code != http.StatusOK {
		t.Fatalf("add with ~/: %d %s", code, out)
	}
	if got := savedAccounts(t, s); len(got) != 2 || got[1].ConfigDir != filepath.Join(home, ".claude-play") {
		t.Errorf("~/ not expanded: %+v", got)
	}
}

// An invalid name, the reserved name default, a duplicate, and another account's folder are refused with the
// reason; the file is unchanged.
func TestAddAnAccountRefusesBadNames(t *testing.T) {
	testharness.Parallel(t)
	workDir := t.TempDir()
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: workDir}},
	})
	before := configFile(t, s)
	for name, c := range map[string]struct {
		body      map[string]string
		code      int
		why       string
		recording string // the console's tests show it
	}{
		"bad characters": {map[string]string{"name": "my work", "configDir": t.TempDir()}, http.StatusBadRequest, "letters, digits", ""},
		"default":        {map[string]string{"name": "default", "configDir": t.TempDir()}, http.StatusBadRequest, "default", "accountNamedDefault"},
		"duplicate":      {map[string]string{"name": "work", "configDir": t.TempDir()}, http.StatusConflict, "work", "accountExists"},
		"no folder":      {map[string]string{"name": "play", "configDir": ""}, http.StatusBadRequest, "configDir", ""},
		"work's folder":  {map[string]string{"name": "play", "configDir": workDir + "/"}, http.StatusBadRequest, "accounts work and play share", ""},
	} {
		code, out := postJSON(t, s, "/api/accounts", c.body)
		if code != c.code || !strings.Contains(out, c.why) {
			t.Errorf("%s: %d %s, want %d naming %q", name, code, out, c.code, c.why)
		}
		if c.recording != "" {
			refusals.Check(t, c.recording, code, []byte(out))
		}
	}
	if after := configFile(t, s); string(after) != string(before) {
		t.Errorf("the file changed:\n%s", after)
	}
}

// Changing an account's config folder is saved, and the account is checked again with the new folder.
func TestChangeAnAccountsConfigFolder(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	dir := t.TempDir()
	if code, out := postJSON(t, s, "/api/account", map[string]string{"name": "work", "configDir": dir}); code != http.StatusOK {
		t.Fatalf("edit: %d %s", code, out)
	}
	if got := savedAccounts(t, s); !slices.Equal(got, []testharness.Account{{Name: "work", ConfigDir: dir}}) {
		t.Errorf("saved accounts %+v", got)
	}
	s.WaitFor("the work account checked with its new folder", func() bool { return checkedWith(s, dir) })
}

// Renaming an unused account is saved; renaming one a repo uses is refused with 409 naming the repo, the file
// unchanged. The default account can't be edited.
func TestRenameAnAccount(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos: []testharness.Repo{
			{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work"},
			{Name: "acme/gears", Folder: testharness.GitRepo(t)},
		},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}, {Name: "spare", ConfigDir: t.TempDir()}},
	})
	before := configFile(t, s)
	code, out := postJSON(t, s, "/api/account", map[string]string{"name": "work", "newName": "job"})
	if code != http.StatusConflict || !strings.Contains(out, "acme/widgets") || strings.Contains(out, "acme/gears") {
		t.Errorf("renaming a used account: %d %s", code, out)
	}
	refusals.Check(t, "accountRenameInUse", code, []byte(out))
	if code, out := postJSON(t, s, "/api/account", map[string]string{"name": "spare", "newName": "work"}); code != http.StatusConflict {
		t.Errorf("renaming onto another account: %d %s", code, out)
	}
	if code, out := postJSON(t, s, "/api/account", map[string]string{"name": "", "configDir": t.TempDir()}); code != http.StatusBadRequest {
		t.Errorf("editing the default account: %d %s", code, out)
	}
	if code, out := postJSON(t, s, "/api/account", map[string]string{"name": "nobody", "newName": "x"}); code != http.StatusNotFound {
		t.Errorf("editing an unknown account: %d %s", code, out)
	}
	if after := configFile(t, s); string(after) != string(before) {
		t.Errorf("the file changed:\n%s", after)
	}

	if code, out := postJSON(t, s, "/api/account", map[string]string{"name": "spare", "newName": "extra"}); code != http.StatusOK {
		t.Fatalf("renaming an unused account: %d %s", code, out)
	}
	if got := savedAccounts(t, s); len(got) != 2 || got[1].Name != "extra" {
		t.Errorf("saved accounts %+v", got)
	}
	s.WaitFor("the renamed account in the state", func() bool { _, ok := accountNamed(accountsNow(t, s), "extra"); return ok })
	if _, ok := accountNamed(accountsNow(t, s), "spare"); ok {
		t.Errorf("the old name is still listed")
	}
}

// Removing an unused account is saved; removing one a repo uses is refused with 409 naming the repo, the file
// unchanged. The default account can't be removed.
func TestRemoveAnAccount(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t), Account: "work"}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}, {Name: "spare", ConfigDir: t.TempDir()}},
	})
	before := configFile(t, s)
	code, out := postJSON(t, s, "/api/account/remove", map[string]string{"name": "work"})
	if code != http.StatusConflict || !strings.Contains(out, "acme/widgets") {
		t.Errorf("removing a used account: %d %s", code, out)
	}
	refusals.Check(t, "accountRemoveInUse", code, []byte(out))
	if code, out := postJSON(t, s, "/api/account/remove", map[string]string{"name": ""}); code != http.StatusBadRequest {
		t.Errorf("removing the default account: %d %s", code, out)
	}
	if code, out := postJSON(t, s, "/api/account/remove", map[string]string{"name": "nobody"}); code != http.StatusNotFound {
		t.Errorf("removing an unknown account: %d %s", code, out)
	}
	if after := configFile(t, s); string(after) != string(before) {
		t.Errorf("the file changed:\n%s", after)
	}

	if code, out := postJSON(t, s, "/api/account/remove", map[string]string{"name": "spare"}); code != http.StatusOK {
		t.Fatalf("removing an unused account: %d %s", code, out)
	}
	if got := savedAccounts(t, s); len(got) != 1 || got[0].Name != "work" {
		t.Errorf("saved accounts %+v", got)
	}
	if _, ok := accountNamed(accountsNow(t, s), "spare"); ok {
		t.Errorf("the removed account is still listed")
	}
}

// savedCaps is each account's usageCap in config.json, the default account's ("") from defaultAccountUsageCap.
func savedCaps(t *testing.T, s *testharness.Server) map[string]int {
	t.Helper()
	var c struct {
		Default  int `json:"defaultAccountUsageCap"`
		Accounts []struct {
			Name     string `json:"name"`
			UsageCap int    `json:"usageCap"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(configFile(t, s), &c); err != nil {
		t.Fatal(err)
	}
	out := map[string]int{"": c.Default}
	for _, a := range c.Accounts {
		out[a.Name] = a.UsageCap
	}
	return out
}

// The usage cap of a named account and of the default account saves to config.json and shows in the state; 0, 101
// and a non-number are refused (400), an unknown account is 404, and a refusal changes nothing.
func TestSetAnAccountsUsageCap(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: testharness.GitRepo(t)}},
		Accounts: []testharness.Account{{Name: "work", ConfigDir: t.TempDir()}},
	})
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "work", "usageCap": 85}); code != http.StatusOK {
		t.Fatalf("work: %d %s", code, out)
	}
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "", "usageCap": 55}); code != http.StatusOK {
		t.Fatalf("default: %d %s", code, out)
	}
	if got := savedCaps(t, s); got[""] != 55 || got["work"] != 85 {
		t.Errorf("saved caps %v", got)
	}
	st := accountsNow(t, s)
	if a, _ := accountNamed(st, "work"); a.UsageCap != 85 {
		t.Errorf("work shows cap %d", a.UsageCap)
	}
	if a, _ := accountNamed(st, ""); a.UsageCap != 55 {
		t.Errorf("default shows cap %d", a.UsageCap)
	}

	for _, body := range []string{`{"name":"work","usageCap":0}`, `{"name":"work","usageCap":101}`, `{"name":"work","usageCap":"lots"}`,
		`{"name":"","usageCap":0}`} {
		code, out := s.Post("/api/account", body)
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, code, out)
		}
		if body == `{"name":"work","usageCap":0}` {
			refusals.Check(t, "accountUsageCap", code, out)
		}
	}
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "nobody", "usageCap": 80}); code != http.StatusNotFound {
		t.Errorf("unknown account: %d %s", code, out)
	}
	if got := savedCaps(t, s); got[""] != 55 || got["work"] != 85 {
		t.Errorf("a refusal changed the caps: %v", got)
	}
	// The default account still can't be renamed or moved.
	if code, out := postJSON(t, s, "/api/account", map[string]any{"name": "", "configDir": t.TempDir(), "usageCap": 60}); code != http.StatusBadRequest {
		t.Errorf("default account's folder: %d %s", code, out)
	}
}
