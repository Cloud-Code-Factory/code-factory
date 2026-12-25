package testworker

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// GitHub's sign-in over real SSH: canceled, its gh is gone from the worker; approved, git there uses gh, and the worker
// is checked again.
func TestAWorkerSignsInToGitHubOverSSH(t *testing.T) {
	w := Start(t)
	s := serveOn(t, w)
	if out, err := w.Command(`printf '{"workerSignedOut": true}' > ~/.fake-gh/issues.json; ! gh auth status 2>/dev/null`).CombinedOutput(); err != nil {
		t.Fatalf("signing gh out: %v\n%s", err, out)
	}
	type signIn struct{ Phase, Code, Error string }
	post := func(path string) signIn {
		t.Helper()
		code, b := s.Post(path, `{"alias":"`+w.Alias+`"}`)
		var v struct{ Login signIn }
		if err := json.Unmarshal(b, &v); err != nil || code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, code, b)
		}
		return v.Login
	}
	wait := func(phase string) {
		t.Helper()
		var v struct{ Login signIn }
		s.WaitFor("the sign-in to be "+phase, func() bool {
			s.GetJSON("/api/worker/github?alias="+w.Alias, &v)
			return v.Login.Phase == phase || v.Login.Phase == "failed"
		})
		if v.Login.Phase != phase || phase == "waiting" && v.Login.Code == "" {
			t.Fatalf("the sign-in is %+v, want %s", v.Login, phase)
		}
	}
	post("/api/worker/github")
	wait("waiting")
	waitFor(t, w, "pgrep -f '[f]akegh auth login' && echo running", "running")
	if st := post("/api/worker/github/cancel"); st.Phase != "failed" {
		t.Errorf("canceled: %+v", st)
	}
	waitFor(t, w, "pgrep -f '[f]akegh auth login' || echo gone", "gone")

	post("/api/worker/github")
	wait("waiting")
	if out, err := w.Command("echo 'approve octocat' > ~/.fake-gh/github-device").CombinedOutput(); err != nil {
		t.Fatalf("approving: %v\n%s", err, out)
	}
	wait("done")
	waitFor(t, w, "git config --global --get-all credential.https://github.com.helper; [ ! -e ~/.fake-gh/github-browser.txt ] && echo no browser", "fakegh auth git-credential\nno browser")

	// A token in place of the code reaches gh there, and nothing of the sign-in is left behind.
	if out, err := w.Command(`printf '{"workerSignedOut": true, "workerTokens": {"made-up-token": "hubot"}}' > ~/.fake-gh/issues.json`).CombinedOutput(); err != nil {
		t.Fatalf("signing gh out: %v\n%s", err, out)
	}
	if code, b := s.Post("/api/worker/github/token", `{"alias":"`+w.Alias+`","token":"made-up-token"}`); code != http.StatusOK || strings.Contains(string(b), "made-up-token") {
		t.Fatalf("sign in with a token: %d %s", code, b)
	}
	wait("done")
	waitFor(t, w, "ls -d /tmp/tmp.* 2>/dev/null; pgrep -f '[g]h auth login' || echo gone", "gone")
	var v struct {
		Workers []struct {
			Readiness struct{ GitHubLogin string }
		}
	}
	s.GetJSON("/api/workers", &v)
	if len(v.Workers) != 1 || v.Workers[0].Readiness.GitHubLogin != "hubot" {
		t.Errorf("the worker's GitHub login: %+v, want hubot", v)
	}
}
