package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// A job on a worker shows the account's own status line, as on the Mac: the worker account's own command
// first, else the Mac's with the script it runs copied to code-factory's folder on the worker, else code-factory's.

func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// workerStatusLine is the status line command the nth session on the fake worker was started with, and what follows
// its `statusline <usage file>`: the own command, quoted, or "" for none.
func workerStatusLine(t *testing.T, s *testharness.Server, n int) (cmd, own string) {
	t.Helper()
	s.WaitFor("the session to start", func() bool { return len(s.ClaudeRuns()) > n })
	var settings struct {
		StatusLine struct {
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if err := json.Unmarshal([]byte(flagValue(s.ClaudeRuns()[n].Args, "--settings")), &settings); err != nil {
		t.Fatal(err)
	}
	cmd = settings.StatusLine.Command
	_, after, ok := strings.Cut(cmd, " statusline ")
	if !ok || !strings.HasPrefix(after, "'") {
		t.Fatalf("status line command %q", cmd)
	}
	end := strings.Index(after[1:], "'") + 2 // the usage file's path has no quote in it
	return cmd, strings.TrimPrefix(after[end:], " ")
}

// onWorkerWithMacLine is onWorker with a Mac home whose default account's status line is command, and script written
// at ~/.claude/<name> there when name isn't "".
func onWorkerWithMacLine(t *testing.T, command, name, script string) (*testharness.Server, string) {
	t.Helper()
	home := t.TempDir()
	file := ""
	if name != "" {
		file = filepath.Join(home, ".claude", name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(script), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if command != "" {
		writeStatusLine(t, filepath.Join(home, ".claude"), command)
	}
	s, _ := onWorker(t, testharness.Options{Home: home})
	return s, file
}

func copiesOnWorker(t *testing.T, s *testharness.Server, name string) []string {
	t.Helper()
	got, _ := filepath.Glob(filepath.Join(s.WorkerHome, ".code-factory", "statusline", "*", name))
	return got
}

func ls(dir string) []string {
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// The worker account's own status line comes first, even when the Mac has one too.
func TestAJobOnAWorkerShowsTheWorkerAccountsOwnStatusLine(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorkerWithMacLine(t, "~/.claude/statusline.sh", "statusline.sh", "#!/bin/sh\necho MAC\n")
	writeStatusLine(t, filepath.Join(s.WorkerHome, ".claude"), "~/bin/worker-line --x")
	startOnWorker(t, s)
	if _, own := workerStatusLine(t, s, 0); own != quoted("~/bin/worker-line --x") {
		t.Errorf("own command %s, want the worker's", own)
	}
	if got := copiesOnWorker(t, s, "statusline.sh"); len(got) != 0 {
		t.Errorf("the Mac's script was copied: %q", got)
	}
}

// Without one on the worker, the Mac's command runs on the worker, its script copied into code-factory's own folder
// there with its mode, never into the account's config folder; a second job doesn't copy it again.
func TestAJobOnAWorkerRunsTheMacsStatusLineScriptCopiedOver(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorkerWithMacLine(t, "~/.claude/statusline.sh", "statusline.sh", "#!/bin/sh\necho MAC\n")
	for _, is := range withTickets(testharness.Issue{Number: 9, Title: "Spec: sprockets", Labels: []string{"ready-for-agent"}}) {
		s.AddIssue("acme/widgets", is)
	}
	accountDir := filepath.Join(s.WorkerHome, ".claude")
	before := ls(accountDir)
	startOnWorker(t, s)
	_, own := workerStatusLine(t, s, 0)
	got := copiesOnWorker(t, s, "statusline.sh")
	if len(got) != 1 {
		t.Fatalf("copies of the script on the worker: %q", got)
	}
	if own != quoted(quoted(got[0])) {
		t.Errorf("own command %s, want the copy %s", own, got[0])
	}
	info, err := os.Stat(got[0])
	if b, _ := os.ReadFile(got[0]); err != nil || info.Mode().Perm() != 0o750 || string(b) != "#!/bin/sh\necho MAC\n" {
		t.Errorf("the copy: %v %v %q", info, err, b)
	}
	if after := ls(accountDir); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Errorf("the account's config folder on the worker changed: %q, was %q", after, before)
	}

	log := filepath.Join(s.WorkerHome, "..", "ssh.log")
	b1, _ := os.ReadFile(log)
	if code, b := s.Post("/api/start", `{"repo":"acme/widgets","number":9,"worker":"cf-test"}`); code != http.StatusOK {
		t.Fatalf("second start: %d %s", code, b)
	}
	if _, own2 := workerStatusLine(t, s, 1); own2 != own {
		t.Errorf("second job's own command %s, want %s", own2, own)
	}
	b2, _ := os.ReadFile(log)
	for _, line := range strings.Split(string(b2[len(b1):]), "\n") {
		if strings.Contains(line, "/statusline/") && strings.Contains(line, "cat >") {
			t.Errorf("the script was copied again: %s", line)
		}
	}
}

// Only the script's word changes: the rest of the command stays as written.
func TestTheMacsStatusLineKeepsTheRestOfItsCommand(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorkerWithMacLine(t, "bash ~/.claude/x.sh --flag", "x.sh", "echo X\n")
	startOnWorker(t, s)
	_, own := workerStatusLine(t, s, 0)
	got := copiesOnWorker(t, s, "x.sh")
	if len(got) != 1 || own != quoted("bash "+quoted(got[0])+" --flag") {
		t.Errorf("own command %s, copies %q", own, got)
	}
}

// A Mac command that names no file is sent as written.
func TestTheMacsStatusLineWithNoScriptIsSentAsWritten(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorkerWithMacLine(t, "echo hi", "", "")
	startOnWorker(t, s)
	if _, own := workerStatusLine(t, s, 0); own != quoted("echo hi") {
		t.Errorf("own command %s", own)
	}
}

// With a status line on neither, the command is code-factory's alone, as before.
func TestAJobOnAWorkerWithNoStatusLineShowsCodeFactorys(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorkerWithMacLine(t, "", "", "")
	startOnWorker(t, s)
	if cmd, own := workerStatusLine(t, s, 0); own != "" {
		t.Errorf("status line command %s has an own command", cmd)
	}
}

// A worker's settings that can't be read, or a script that can't be copied, never fail the start: the Mac's command
// is sent as written.
func TestAStatusLineProblemOnAWorkerDoesNotFailTheStart(t *testing.T) {
	testharness.Parallel(t)
	s, _ := onWorkerWithMacLine(t, "~/.claude/statusline.sh", "statusline.sh", "echo MAC\n")
	if err := os.MkdirAll(filepath.Join(s.WorkerHome, ".claude", "settings.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.WorkerHome, ".code-factory"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.WorkerHome, ".code-factory", "statusline"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	j := startOnWorker(t, s)
	if j.Status != "working" {
		t.Errorf("job: %+v", j)
	}
	if _, own := workerStatusLine(t, s, 0); own != quoted("~/.claude/statusline.sh") {
		t.Errorf("own command %s, want the Mac's as written", own)
	}
}
