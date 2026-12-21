package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// reload is POST /api/config/reload: the config status it answers with.
func reload(t *testing.T, s *testharness.Server) setupState {
	t.Helper()
	code, b := s.Post("/api/config/reload", `{}`)
	if code != http.StatusOK {
		t.Fatalf("reload: %d %s", code, b)
	}
	var st setupState
	if err := json.Unmarshal(b, &st.Config); err != nil {
		t.Fatalf("reload answered %s: %v", b, err)
	}
	return st
}

// A config file that fails to load, as bad JSON or as a value its checks refuse, doesn't stop code-factory: it prints
// its console link, says the config is invalid with the error and the file's path, runs nothing, and never touches
// the file.
func TestStartsWithAnInvalidConfigFile(t *testing.T) {
	testharness.Parallel(t)
	for name, tc := range map[string]struct {
		file string
		want string // in the error
	}{
		"malformed":       {`{"repos": [`, "unexpected end of JSON"},
		"unknown account": {`{"repos":[{"name":"acme/widgets","folder":"/tmp","account":"nope"}],"accounts":[]}`, `no account named "nope"`},
	} {
		t.Run(name, func(t *testing.T) {
			s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(tc.file), Refresh: 50 * time.Millisecond})
			if !strings.Contains(s.Stdout.String(), "/#token=") {
				t.Errorf("no console link printed: %q", s.Stdout.String())
			}
			st := setupStateOf(s)
			if st.Config.Status != "invalid" || !strings.Contains(st.Config.Error, tc.want) || st.Config.Path != s.ConfigPath {
				t.Errorf("config status %+v, want invalid with %q and path %s", st.Config, tc.want, s.ConfigPath)
			}
			if len(st.Repos) != 0 || len(st.Jobs) != 0 || len(st.Accounts) != 0 {
				t.Errorf("state with an invalid config: %+v", st)
			}
			if code, b := s.Post("/api/auto", `{"repo":"acme/widgets","on":true}`); code != http.StatusConflict || !strings.Contains(string(b), "not configured") {
				t.Errorf("Auto with an invalid config: %d %s", code, b)
			}
			time.Sleep(300 * time.Millisecond)
			if calls := s.Calls(); len(calls) != 0 {
				t.Errorf("gh calls with an invalid config: %q", calls)
			}
			if checks := s.AccountChecks(); len(checks) != 0 {
				t.Errorf("account checks with an invalid config: %+v", checks)
			}
			if b, _ := os.ReadFile(s.ConfigPath); string(b) != tc.file {
				t.Errorf("config.json changed: %q", b)
			}
		})
	}
}

// Reload of a file still broken answers invalid with the new error, and leaves the file alone.
func TestReloadOfAStillBrokenFileShowsTheNewError(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(`{"repos": [`)})
	broken := `{"repos":[{"name":"not a name","folder":"/tmp"}]}`
	if err := os.WriteFile(s.ConfigPath, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	st := reload(t, s)
	if st.Config.Status != "invalid" || !strings.Contains(st.Config.Error, "isn't owner/name") || st.Config.Path != s.ConfigPath {
		t.Errorf("reload answered %+v", st.Config)
	}
	if st := setupStateOf(s); st.Config.Status != "invalid" || !strings.Contains(st.Config.Error, "isn't owner/name") {
		t.Errorf("state after reload: %+v", st.Config)
	}
	if b, _ := os.ReadFile(s.ConfigPath); string(b) != broken {
		t.Errorf("config.json changed: %q", b)
	}
}

// Reload after a hand fix loads the file: the repos and their queues appear, and the restart check runs (a job whose
// window went while the config was broken fails, and its claim is released).
func TestReloadAfterAHandFixLoadsTheConfig(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{Refresh: 50 * time.Millisecond})
	good, err := os.ReadFile(s.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	j := startWorking(t, s)
	w, _ := jobWindow(t, s, j.Name)
	s.Kill()
	if err := s.Tmux.KillWindow(context.Background(), w.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.ConfigPath, []byte(`{"repos": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if st := setupStateOf(s); st.Config.Status != "invalid" {
		t.Fatalf("status with a broken file: %+v", st.Config)
	}
	if released(s, "3") {
		t.Fatalf("the claim was released before a config loaded: %q", ghWrites(s))
	}

	if err := os.WriteFile(s.ConfigPath, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if st := reload(t, s); st.Config.Status != "loaded" || st.Config.Error != "" {
		t.Errorf("reload answered %+v", st.Config)
	}
	st := setupStateOf(s)
	if st.Config.Status != "loaded" || len(st.Repos) != 1 || st.Repos[0].Name != "acme/widgets" {
		t.Fatalf("state after reload: %+v", st)
	}
	got, _ := stateJob(t, s, j.ID)
	if got.Status != "failed" || got.Error == "" {
		t.Errorf("job after reload: %+v", got)
	}
	if !released(s, "3") {
		t.Errorf("in-progress not taken off after reload: %q", ghWrites(s))
	}
	s.WaitFor("the queue", func() bool {
		st := setupStateOf(s)
		return len(st.Repos) == 1 && slices.Contains(specNumbers(st.Repos[0].Queue), 3)
	})
	s.WaitFor("an account check", func() bool { return len(s.AccountChecks()) > 0 })

	// Once loaded, reload is refused: the config is edited through the console from then on.
	if code, b := s.Post("/api/config/reload", `{}`); code != http.StatusConflict {
		t.Errorf("reload with a config loaded: %d %s", code, b)
	}
}

// Start fresh never replaces a config file fixed by hand since it failed to load: it is refused with 409 saying to
// reload, the file is byte-for-byte as fixed, the status is still invalid, and Reload loads it.
func TestStartFreshRefusesAFileThatLoadsNow(t *testing.T) {
	testharness.Parallel(t)
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(`{"repos": [`)})
	fixed := []byte(`{"repos":[{"name":"acme/hand","folder":"/tmp"}]}` + "\n")
	if err := os.WriteFile(s.ConfigPath, fixed, 0o600); err != nil {
		t.Fatal(err)
	}
	folder := checkout(t, "git@github.com:acme/gears.git")
	code, out := s.Post("/api/setup", `{"startFresh":true,"repo":{"folder":"`+folder+`"}}`)
	if code != http.StatusConflict || !strings.Contains(string(out), "reload") {
		t.Errorf("Start fresh with a file that loads now: %d %s, want 409 saying reload", code, out)
	}
	if after, _ := os.ReadFile(s.ConfigPath); string(after) != string(fixed) {
		t.Errorf("the fixed file changed:\n%s", after)
	}
	if st := setupStateOf(s); st.Config.Status != "invalid" {
		t.Errorf("status after the refused Start fresh: %+v", st.Config)
	}
	if st := reload(t, s); st.Config.Status != "loaded" {
		t.Errorf("reload answered %+v", st.Config)
	}
	if rs := setupStateOf(s).Repos; len(rs) != 1 || rs[0].Name != "acme/hand" {
		t.Errorf("repos after reload: %+v", rs)
	}
}

// Finish setup while the config is invalid is refused unless it says start fresh, and the file is unchanged; with
// start fresh it replaces the file and the config is loaded.
func TestFinishSetupWhileInvalidNeedsStartFresh(t *testing.T) {
	testharness.Parallel(t)
	broken := `{"repos": [`
	s := testharness.Start(t, testharness.Options{ConfigBytes: []byte(broken)})
	folder := checkout(t, "git@github.com:acme/gears.git")
	if code, b := s.Post("/api/setup", `{"repo":{"folder":"`+folder+`"}}`); code != http.StatusConflict {
		t.Errorf("Finish while invalid without start fresh: %d %s", code, b)
	}
	if b, _ := os.ReadFile(s.ConfigPath); string(b) != broken {
		t.Errorf("config.json changed by a refused Finish: %q", b)
	}
	if st := setupStateOf(s); st.Config.Status != "invalid" {
		t.Errorf("status after a refused Finish: %+v", st.Config)
	}

	mustPost(t, s, "/api/setup", map[string]any{"startFresh": true, "repo": map[string]any{"folder": folder}})
	st := setupStateOf(s)
	if st.Config.Status != "loaded" || len(st.Repos) != 1 || st.Repos[0].Name != "acme/gears" {
		t.Errorf("state after Finish with start fresh: %+v", st)
	}
	var file struct {
		Repos []struct {
			Name string `json:"name"`
		} `json:"repos"`
	}
	b, _ := os.ReadFile(s.ConfigPath)
	if err := json.Unmarshal(b, &file); err != nil || len(file.Repos) != 1 || file.Repos[0].Name != "acme/gears" {
		t.Errorf("config.json after start fresh: %v %s", err, b)
	}
}
