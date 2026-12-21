package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// Open in Claude: each Claude window's Remote Control link, https://claude.ai/code/<bridgeSessionId>, from the
// session file Claude Code writes in <config folder>/sessions/<pid>.json. A job's session is found by its sessionId, a
// blank Claude terminal's by its name; a file whose process is gone is ignored, and with none (or one that doesn't
// parse, or has no bridgeSessionId) the link is the session list, https://claude.ai/code.

const claudeCode = "https://claude.ai/code"

// writeSessionFile writes a Claude Code session file for process pid in the config folder dir.
func writeSessionFile(t *testing.T, dir string, pid int, body string) {
	t.Helper()
	d := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("%d.json", pid)), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// deadPid is the pid of a process that has exited.
func deadPid(t *testing.T) int {
	t.Helper()
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid
}

func remoteControl(t *testing.T, s *testharness.Server, query string) (int, string) {
	t.Helper()
	code, b := s.Do(s.Request("GET", "/api/remote-control?"+query, nil))
	var out struct {
		URL string `json:"url"`
	}
	if code == http.StatusOK {
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("GET /api/remote-control?%s: %s", query, b)
		}
	}
	return code, out.URL
}

func TestOpenInClaudeFindsAJobsSessionBySessionID(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	code, j, msg := start(t, s, `{"repo":"acme/widgets","number":3}`)
	if code != http.StatusOK {
		t.Fatalf("start: %d %s", code, msg)
	}
	dir := filepath.Join(s.Home, ".claude")

	// None yet: the session list.
	if code, url := remoteControl(t, s, "job="+j.ID); code != http.StatusOK || url != claudeCode {
		t.Fatalf("no session file: %d %q", code, url)
	}

	// Another session's, a stale one of its own, and its own: its own live one wins.
	writeSessionFile(t, dir, os.Getppid(), `{"pid":1,"sessionId":"other","name":"`+j.Name+`x","bridgeSessionId":"session_other","startedAt":3}`)
	writeSessionFile(t, dir, deadPid(t), `{"sessionId":"`+j.SessionID+`","bridgeSessionId":"session_stale","startedAt":2}`)
	writeSessionFile(t, dir, os.Getpid(), `{"sessionId":"`+j.SessionID+`","name":"`+j.Name+`","bridgeSessionId":"session_01job","startedAt":1}`)
	if code, url := remoteControl(t, s, "job="+j.ID); code != http.StatusOK || url != claudeCode+"/session_01job" {
		t.Fatalf("job's session: %d %q", code, url)
	}

	if code, _ := remoteControl(t, s, "job=nope"); code != http.StatusNotFound {
		t.Errorf("an unknown job: %d", code)
	}
}

func TestOpenInClaudeFindsABlankClaudeTerminalByName(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	term := openBlank(t, s, "acme/widgets", "claude")
	dir := filepath.Join(s.Home, ".claude")

	// Two live ones of its name: the newer.
	writeSessionFile(t, dir, os.Getpid(), `{"sessionId":"a","name":"`+term.Name+`","bridgeSessionId":"session_01old","startedAt":100}`)
	writeSessionFile(t, dir, os.Getppid(), `{"sessionId":"b","name":"`+term.Name+`","bridgeSessionId":"session_01new","startedAt":200}`)
	if code, url := remoteControl(t, s, "terminal="+term.ID); code != http.StatusOK || url != claudeCode+"/session_01new" {
		t.Fatalf("blank Claude terminal: %d %q", code, url)
	}

	// A shell has no link.
	shell := openBlank(t, s, "acme/widgets", "shell")
	if code, _ := remoteControl(t, s, "terminal="+shell.ID); code != http.StatusNotFound {
		t.Errorf("a shell: %d", code)
	}
}

func TestOpenInClaudeFallsBackToTheSessionList(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	term := openBlank(t, s, "acme/widgets", "claude")
	dir := filepath.Join(s.Home, ".claude")

	for _, body := range []string{
		`{not json`,
		`{"sessionId":"a","name":"` + term.Name + `"}`,
		`{"sessionId":"a","name":"` + term.Name + `","bridgeSessionId":"../evil"}`,
	} {
		writeSessionFile(t, dir, os.Getpid(), body)
		if code, url := remoteControl(t, s, "terminal="+term.ID); code != http.StatusOK || url != claudeCode {
			t.Errorf("session file %s: %d %q", body, code, url)
		}
	}
	// A stale one with the link is ignored too.
	writeSessionFile(t, dir, deadPid(t), `{"name":"`+term.Name+`","bridgeSessionId":"session_01gone"}`)
	if code, url := remoteControl(t, s, "terminal="+term.ID); code != http.StatusOK || url != claudeCode {
		t.Errorf("stale session file: %d %q", code, url)
	}
}

func TestOpenInClaudeOnAWorkerReadsTheWorkersSessionFiles(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	term := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	dir := filepath.Join(s.WorkerHome, ".claude")

	// This machine's files are not the worker's.
	writeSessionFile(t, filepath.Join(s.Home, ".claude"), os.Getppid(), `{"sessionId":"`+j.SessionID+`","bridgeSessionId":"session_01mac"}`)
	if code, url := remoteControl(t, s, "job="+j.ID); code != http.StatusOK || url != claudeCode {
		t.Fatalf("worker job before its file: %d %q", code, url)
	}

	writeSessionFile(t, dir, os.Getpid(), `{"sessionId":"`+j.SessionID+`","bridgeSessionId":"session_01wjob"}`)
	writeSessionFile(t, dir, os.Getppid(), `{"sessionId":"x","name":"`+term.Name+`","bridgeSessionId":"session_01wterm"}`)
	if code, url := remoteControl(t, s, "job="+j.ID); code != http.StatusOK || url != claudeCode+"/session_01wjob" {
		t.Errorf("worker job: %d %q", code, url)
	}
	if code, url := remoteControl(t, s, "terminal="+term.ID); code != http.StatusOK || url != claudeCode+"/session_01wterm" {
		t.Errorf("worker terminal: %d %q", code, url)
	}
}
