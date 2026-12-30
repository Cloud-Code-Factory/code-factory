package server_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/scheduler"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	cfstate "github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

const logToken = "0123456789abcdef0123456789abcdef"

// inProcess is a server in this process, without tmux or GitHub: enough for the actions that touch neither.
func inProcess(t *testing.T) (http.Handler, *cfstate.Store) {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"repos":[{"name":"acme/widgets","folder":"`+dir+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := cfstate.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(cfg, nil, &server.Guard{Port: 7390, Token: []byte(logToken)})
	h.Jobs = &jobs.Manager{Cfg: cfg, Store: store}
	h.Sched = &scheduler.Scheduler{Cfg: cfg, Store: store, Jobs: h.Jobs}
	return h, store
}

func post(t *testing.T, h http.Handler, path, body string) int {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:50000"
	r.Host = "127.0.0.1:7390"
	r.Header.Set("Origin", "http://127.0.0.1:7390")
	r.Header.Set("Authorization", "Bearer "+logToken)
	r.Header.Set("Content-Type", "application/json")
	return serve(h, r).Code
}

// Your actions in the console are logged where the server accepts them, refusals too (with why); the token never is.
func TestConsoleActionsAreLogged(t *testing.T) {
	testharness.Serial(t) // the log it captures is the whole process's
	logs := logtest.Capture(t)
	h, store := inProcess(t)
	for _, j := range []cfstate.Job{
		{ID: "done", Repo: "acme/widgets", Name: "widgets-spec-1", Status: cfstate.Stopped},
		{ID: "busy", Repo: "acme/widgets", Name: "widgets-spec-2", Status: cfstate.Working},
	} {
		if err := store.Put(j); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ path, body string }{
		{"/api/auto", `{"repo":"acme/widgets","on":true}`},
		{"/api/auto", `{"repo":"acme/widgets","on":false}`},
		{"/api/pause", `{"on":true}`},
		{"/api/stop", `{"id":"done"}`},
		{"/api/merge", `{"id":"busy"}`},
		{"/api/close-built", `{"id":"busy","numbers":[2]}`},
		{"/api/end-job", `{"id":"busy"}`},
		{"/api/dismiss", `{"id":"done"}`},
	} {
		post(t, h, c.path, c.body)
	}
	want := []struct{ msg, key, val string }{
		{"console: auto", "on", "true"},
		{"console: auto", "on", "false"},
		{"console: pause", "on", "true"},
		{"console: stop refused", "why", "job widgets-spec-1 isn't running: it's stopped"},
		{"console: merge refused", "job", "widgets-spec-2"},
		{"console: close built refused", "why", "job widgets-spec-2 isn't waiting with nothing to build: it's working"},
		{"console: end job refused", "job", "widgets-spec-2"},
		{"console: dismiss", "job", "widgets-spec-1"},
	}
	var got []logtest.Record
	for _, r := range logs.All() {
		if strings.HasPrefix(r.Msg, "console: ") {
			got = append(got, r)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%d console lines, want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Msg != w.msg || got[i].Attrs[w.key] != w.val {
			t.Errorf("line %d = %v, want %q with %s=%q", i, got[i], w.msg, w.key, w.val)
		}
	}
	if logs.Contains(logToken) {
		t.Error("the token is in the log")
	}
}

// The real binary logs to stderr from a terminal: a job's status changes, your actions, its start; never the token.
func TestTheServersLog(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	j := startWorking(t, s)
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	token := s.Token
	out := s.KillAndLog()
	for _, want := range []string{
		`msg="Code Factory started" port=`,
		`msg="console: start" repo=acme/widgets kind=spec numbers=[3] account=default`,
		`msg="job status" job=` + j.Name + ` repo=acme/widgets from=none to=working`,
		`msg="job status" job=` + j.Name + ` repo=acme/widgets from=working to=stopped`,
		`msg="console: stop" job=` + j.Name,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in the log:\n%s", want, out)
		}
	}
	if strings.Contains(out, token) {
		t.Errorf("the token is in the log:\n%s", out)
	}
}
