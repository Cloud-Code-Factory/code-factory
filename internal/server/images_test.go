package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

const png = "\x89PNG\r\n\x1a\n and the rest"

// postImage posts body as the page does an image, with contentType, to /api/image?query.
func postImage(s *testharness.Server, query, contentType string, body []byte) (int, string) {
	r := s.Request("POST", "/api/image?"+query, bytes.NewReader(body))
	r.Header.Set("Origin", s.URL)
	r.Header.Set("Content-Type", contentType)
	code, b := s.Do(r)
	return code, string(b)
}

func imagePath(t *testing.T, code int, body string) string {
	t.Helper()
	var out struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || code != http.StatusOK || out.Path == "" {
		t.Fatalf("adding an image: %d %s", code, body)
	}
	return out.Path
}

// An image for a Claude terminal is saved outside its worktree, by what its bytes are whatever the request says, and
// goes when the terminal is closed.
func TestAnImageForAClaudeTerminal(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "claude")
	code, b := postImage(s, "terminal="+bt.ID, "image/gif", []byte(png))
	p := imagePath(t, code, b)
	if got, err := os.ReadFile(p); err != nil || string(got) != png || filepath.Ext(p) != ".png" {
		t.Errorf("saved at %q: %q %v", p, got, err)
	}
	if strings.Contains(p, "worktrees") {
		t.Errorf("saved in the worktree: %q", p)
	}
	if code, b := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, b)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("the image is still there once its terminal closed: %v", err)
	}
	if code, b := postImage(s, "terminal="+bt.ID, "image/png", []byte(png)); code != http.StatusNotFound {
		t.Errorf("an image for a closed terminal: %d %s", code, b)
	}
}

// An image for a Claude terminal on a worker lands on the worker.
func TestAnImageForAClaudeTerminalOnAWorker(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	bt := openOn(t, s, `{"repo":"acme/widgets","kind":"claude","worker":"cf-test"}`)
	code, b := postImage(s, "terminal="+bt.ID, "image/png", []byte(png))
	p := imagePath(t, code, b)
	if !strings.HasPrefix(p, filepath.Join(s.WorkerHome, ".code-factory", "images")+"/") {
		t.Errorf("saved at %q, not in the worker's home %q", p, s.WorkerHome)
	}
	if got, err := os.ReadFile(p); err != nil || string(got) != png {
		t.Errorf("the image: %q %v", got, err)
	}
	s.WorkerDown(true)
	if code, b := postImage(s, "terminal="+bt.ID, "image/png", []byte(png)); code != http.StatusBadGateway || !strings.Contains(b, "can't be reached") {
		t.Errorf("with the worker down: %d %s", code, b)
	}
	s.WorkerDown(false)
}

// An image for a job goes once the job is stopped, and a stopped job takes none.
func TestAnImageForAJob(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorker(t, testharness.Options{})
	j := startOnWorker(t, s)
	code, b := postImage(s, "job="+j.ID, "image/png", []byte(png))
	p := imagePath(t, code, b)
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	if code, b := s.Post("/api/stop", `{"id":"`+j.ID+`"}`); code != http.StatusOK {
		t.Fatalf("stop: %d %s", code, b)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("the image is still there once its job stopped: %v", err)
	}
	if code, b := postImage(s, "job="+j.ID, "image/png", []byte(png)); code != http.StatusConflict {
		t.Errorf("an image for a stopped job: %d %s", code, b)
	}
}

// What isn't an image, or is too large, and a window that takes none, are refused.
func TestImagesRefused(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	claude, shell := openBlank(t, s, "acme/widgets", "claude"), openBlank(t, s, "acme/widgets", "shell")
	large := append([]byte(png), make([]byte, 10<<20)...)
	for name, c := range map[string]struct {
		query string
		body  []byte
		want  int
		name  string // its recording, for one the console's tests show
	}{
		"text called an image": {"terminal=" + claude.ID, []byte("#!/bin/sh\necho hi\n"), http.StatusUnsupportedMediaType, ""},
		"an SVG":               {"terminal=" + claude.ID, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), http.StatusUnsupportedMediaType, ""},
		"too large":            {"terminal=" + claude.ID, large, http.StatusRequestEntityTooLarge, "imageTooLarge"},
		"a shell":              {"terminal=" + shell.ID, []byte(png), http.StatusConflict, ""},
		"no such terminal":     {"terminal=nope", []byte(png), http.StatusNotFound, ""},
		"no such job":          {"job=nope", []byte(png), http.StatusNotFound, ""},
		"nothing named":        {"", []byte(png), http.StatusNotFound, ""},
	} {
		if code, b := postImage(s, c.query, "image/png", c.body); code != c.want {
			t.Errorf("%s: %d %s, want %d", name, code, b, c.want)
		} else if c.name != "" {
			refusals.Check(t, c.name, code, []byte(b))
		}
	}
}
