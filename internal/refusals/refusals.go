// Package refusals records the server's refusals for the console's tests (ADR 0011). Each refusal the console's
// tests show is a golden file, web/src/test/refusals/<name>.json, holding its status and its sentence, written by the
// Go test that reaches it through the real handler; the console's fake API (web/src/test/fakeApi.ts) serves it when
// a test asks for it by name (web/src/test/refusals.ts). Check fails when the server's refusal differs from its
// recording; run the test again with CF_UPDATE_REFUSALS=1 to record it anew:
//
//	CF_UPDATE_REFUSALS=1 go test ./internal/server
//
// The switch is an environment variable, not a flag: a package that registered a flag at init would make any test
// binary importing it that defines a flag of the same name panic.
package refusals

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// updateVar, set to 1, has Check write the console's refusal recordings (web/src/test/refusals) instead of comparing
// with them.
const updateVar = "CF_UPDATE_REFUSALS"

// Refusal is a recording: the status the server refused with, and its sentence.
type Refusal struct {
	Status int    `json:"status"`
	Error  string `json:"error"`
}

// Check compares a refusal the server answered (its status and its JSON body, {"error": ...}) with the recording
// named name, or writes it under CF_UPDATE_REFUSALS=1. A sentence that names a value (a job, a folder) must come from a fixed
// test state, so it records the same each run: replace is old, new pairs replaced in the sentence first, for what
// can't be fixed, such as a test's temp folder.
func Check(t testing.TB, name string, code int, body []byte, replace ...string) {
	t.Helper()
	dir, err := folder()
	if err != nil {
		t.Fatal(err)
	}
	check(t, dir, os.Getenv(updateVar) == "1", name, code, body, replace...)
}

func check(t testing.TB, dir string, update bool, name string, code int, body []byte, replace ...string) {
	t.Helper()
	if code < 400 {
		t.Fatalf("refusal %s: the server answered %d %s, not a refusal", name, code, body)
		return
	}
	var answered struct {
		Error *string `json:"error"`
	}
	if err := json.Unmarshal(body, &answered); err != nil || answered.Error == nil {
		t.Fatalf("refusal %s: no error in the answer %d %s", name, code, body)
		return
	}
	if len(replace)%2 != 0 {
		t.Fatalf("refusal %s: replace takes old, new pairs: %q", name, replace)
		return
	}
	got := Refusal{Status: code, Error: strings.NewReplacer(replace...).Replace(*answered.Error)}
	file := filepath.Join(dir, name+".json")
	if update {
		b, err := encode(got)
		if err == nil {
			err = os.WriteFile(file, b, 0o644)
		}
		if err != nil {
			t.Fatalf("refusal %s: %v", name, err)
		}
		return
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("refusal %s: no recording (%v): run the test with %s=1", name, err, updateVar)
		return
	}
	var want Refusal
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatalf("refusal %s: %s: %v", name, file, err)
		return
	}
	if got != want {
		t.Errorf("refusal %s changed: the server answers %d %q, the console's tests are given %d %q (%s). Run the test with %s=1 and commit it.",
			name, got.Status, got.Error, want.Status, want.Error, file, updateVar)
	}
}

func encode(r Refusal) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(r)
	return b.Bytes(), err
}

// folder is web/src/test/refusals in the module the test runs in: up from the package's folder to go.mod's.
func folder() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "web", "src", "test", "refusals"), nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", errors.New("no go.mod above the test's folder")
		}
		dir = up
	}
}
