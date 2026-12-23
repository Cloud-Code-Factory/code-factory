package statusline_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/statusline"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

func TestMain(m *testing.M) { testharness.Main(m) }

// statusLine runs `code-factory statusline <path>` as Claude Code runs a job's status line: the status JSON on its
// stdin. It returns the line it prints.
func statusLine(t *testing.T, input, path string) string {
	t.Helper()
	cmd := exec.Command(testharness.Binary(t), "statusline", path)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("code-factory statusline: %v", err)
	}
	return string(out)
}

type saved struct {
	Windows map[string]struct {
		UsedPercentage float64 `json:"used_percentage"`
		ResetsAt       float64 `json:"resets_at"`
	} `json:"windows"`
	At float64 `json:"at"`
}

func read(t *testing.T, path string) saved {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s saved
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The status line shows the model and context, and saves the account's usage windows for the scheduler's cap.
func TestStatusLineSavesUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage", "work.json")
	got := statusLine(t, `{"model":{"display_name":"Opus"},"context_window":{"used_percentage":12.4},
		"rate_limits":{"five_hour":{"used_percentage":30,"resets_at":4102444800},"seven_day":{"used_percentage":71.5,"resets_at":4102444900}}}`, path)
	if got != "Opus · ctx 12% · 5h 30% · 7d 72%\n" {
		t.Errorf("line %q", got)
	}
	s := read(t, path)
	if w := s.Windows["five_hour"]; w.UsedPercentage != 30 || w.ResetsAt != 4102444800 {
		t.Errorf("five_hour %+v", w)
	}
	if w := s.Windows["seven_day"]; w.UsedPercentage != 71.5 || s.At == 0 {
		t.Errorf("seven_day %+v at %v", w, s.At)
	}

	// A report without one window keeps the last one while it hasn't reset.
	statusLine(t, `{"model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":40,"resets_at":4102444800}}}`, path)
	if s := read(t, path); s.Windows["five_hour"].UsedPercentage != 40 || s.Windows["seven_day"].UsedPercentage != 71.5 {
		t.Errorf("after a partial report: %+v", s.Windows)
	}
}

// A window a report leaves out is carried over only for statusline.CarryOver after the last report that had it,
// not until it resets: a weekly window at 71% reported two hours ago, and a report since with only the
// 5-hour window, leaves the weekly window out of the file. Each window keeps when it was last reported.
func TestStatusLineDropsAWindowLeftOutSinceLongAgo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage", "default.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour).Unix()
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"windows":{"seven_day":{"used_percentage":71,"resets_at":4102444900,"at":%d},`+
		`"five_hour":{"used_percentage":3,"resets_at":4102444800,"at":%d}},"at":%d}`, old, old, old)), 0o600); err != nil {
		t.Fatal(err)
	}
	statusLine(t, `{"rate_limits":{"five_hour":{"used_percentage":4,"resets_at":4102444800}}}`, path)
	var s statusline.Saved
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Windows["seven_day"]; ok {
		t.Errorf("the weekly window left out since two hours ago was kept: %+v", s.Windows)
	}
	if w := s.Windows["five_hour"]; w.UsedPercentage != 4 || w.At != s.At || s.At < float64(time.Now().Add(-time.Minute).Unix()) {
		t.Errorf("five_hour %+v, file at %v", w, s.At)
	}
}

// No rate limits (an API response not in yet, or a plan without them): no usage file, and the line still shows.
// Bad input prints an empty line: the status line never fails a session.
func TestStatusLineWithoutUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "default.json")
	if got := statusLine(t, `{"model":{"display_name":"Sonnet"}}`, path); got != "Sonnet\n" {
		t.Errorf("line %q", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a usage file without usage: %v", err)
	}
	if got := statusLine(t, `not json`, path); got != "\n" {
		t.Errorf("bad input: %q", got)
	}
}

// statusLineWith runs `code-factory statusline <path> <command>`, the account's own status line command, in dir.
func statusLineWith(t *testing.T, input, path, command, dir string) string {
	t.Helper()
	cmd := exec.Command(testharness.Binary(t), "statusline", path, command)
	cmd.Stdin, cmd.Dir = strings.NewReader(input), dir
	cmd.Env = append(os.Environ(), "STATUS_TEST_VAR=from-the-session")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("code-factory statusline: %v", err)
	}
	return string(out)
}

const usageInput = `{"model":{"display_name":"Opus"},"context_window":{"used_percentage":12.4},
	"rate_limits":{"five_hour":{"used_percentage":30,"resets_at":4102444800},"seven_day":{"used_percentage":71.5,"resets_at":4102444900}}}`

// With the account's own status line command, the line is that command's output, unchanged (colours and lines
// kept): run by a shell, in the session's folder and environment, with the same JSON on its stdin. The usage is
// still saved.
func TestStatusLineRunsTheAccountsCommand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "work.json")
	got := statusLineWith(t, usageInput, path,
		`printf '\033[32m%s\033[0m\n' "$(pwd -P)"; printf '%s|' "$STATUS_TEST_VAR"; cat`, dir)
	real, _ := filepath.EvalSymlinks(dir)
	want := "\033[32m" + real + "\033[0m\nfrom-the-session|" + usageInput
	if got != want {
		t.Errorf("line %q, want %q", got, want)
	}
	if s := read(t, path); s.Windows["five_hour"].UsedPercentage != 30 {
		t.Errorf("usage %+v", s.Windows)
	}
}

// A command with spaces, single quotes and a leading ~ runs as Claude Code runs it: the shell expands the ~.
func TestStatusLineCommandWithQuotesAndTilde(t *testing.T) {
	home := t.TempDir()
	script := filepath.Join(home, "my status's line.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"mine: $1\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(testharness.Binary(t), "statusline", filepath.Join(t.TempDir(), "u.json"),
		`~/"my status's line.sh" 'it'\''s'`)
	cmd.Stdin = strings.NewReader(usageInput)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "mine: it's\n" {
		t.Errorf("line %q", out)
	}
}

// A command that fails, prints nothing or runs past the time limit gives code-factory's own line; the usage is
// saved in every case.
func TestStatusLineFallsBackToItsOwnLine(t *testing.T) {
	for name, command := range map[string]string{
		"fails":     "echo partial; exit 3",
		"silent":    "true",
		"blank":     "echo '   '",
		"hangs":     "echo late; sleep 30",
		"not found": "/no/such/status-line",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "work.json")
			start := time.Now()
			if got := statusLineWith(t, usageInput, path, command, t.TempDir()); got != "Opus · ctx 12% · 5h 30% · 7d 72%\n" {
				t.Errorf("line %q", got)
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("took %v", d)
			}
			if s := read(t, path); s.Windows["seven_day"].UsedPercentage != 71.5 {
				t.Errorf("usage %+v", s.Windows)
			}
		})
	}
}

// A command that leaves a background child holding its output (a cache refresh, say) still shows what it printed.
func TestStatusLineCommandWithABackgroundChild(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.json")
	if got := statusLineWith(t, usageInput, path, "echo mine; sleep 30 &", t.TempDir()); got != "mine\n" {
		t.Errorf("line %q", got)
	}
}

// Input code-factory can't read still goes to the account's command, which may read it.
func TestStatusLineBadInputStillRunsTheCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.json")
	if got := statusLineWith(t, `{"model":"a string"}`, path, "cat", t.TempDir()); got != `{"model":"a string"}` {
		t.Errorf("line %q", got)
	}
}

// A JSON value followed by other bytes is still read and its usage saved.
func TestStatusLineTrailingBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.json")
	if got := statusLine(t, usageInput+"\n{}", path); got != "Opus · ctx 12% · 5h 30% · 7d 72%\n" {
		t.Errorf("line %q", got)
	}
	if s := read(t, path); s.Windows["five_hour"].UsedPercentage != 30 {
		t.Errorf("usage %+v", s.Windows)
	}
}

// A command that prints without end is cut off at MaxOutput (or times out), never filling memory.
func TestStatusLineCapsTheCommandsOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.json")
	got := statusLineWith(t, usageInput, path, "head -c 200000 /dev/zero | tr '\\0' x", t.TempDir())
	if len(got) != 64<<10 {
		t.Errorf("line of %d bytes", len(got))
	}
}

// A background child the command leaves is killed once the command has exited.
func TestStatusLineKillsTheBackgroundChild(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-ran")
	statusLineWith(t, usageInput, filepath.Join(t.TempDir(), "work.json"),
		"echo mine; (sleep 2; touch '"+marker+"') &", t.TempDir())
	time.Sleep(3 * time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Error("the background child outlived the status line")
	}
}

// A worker's newer usage file is taken in under the same rule as a local report: a window it leaves out is
// carried over from the Mac's file only while it was reported within statusline.CarryOver of the worker's
// reading; a window it carries keeps when it was reported.
func TestMergeDropsAWindowLeftOutSinceLongAgo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage", "default.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"windows":{"seven_day":{"used_percentage":71,"resets_at":9999999999},`+
		`"five_hour":{"used_percentage":3,"resets_at":9999999999}},"at":1000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	later := 1000 + statusline.CarryOver.Seconds() + 60
	worker := fmt.Sprintf(`{"windows":{"five_hour":{"used_percentage":5,"resets_at":9999999999}},"at":%v}`, later)
	if changed, err := statusline.Merge(path, []byte(worker)); !changed || err != nil {
		t.Fatalf("a newer reading: changed %v, %v", changed, err)
	}
	var s statusline.Saved
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Windows["seven_day"]; ok {
		t.Errorf("the weekly window left out of a later worker reading was kept: %+v", s.Windows)
	}
	if w := s.Windows["five_hour"]; w.UsedPercentage != 5 || w.At != later {
		t.Errorf("five_hour %+v", w)
	}

	// A window left out of a reading soon after the last that had it is still carried over, with its own time.
	soon := later + 60
	if _, err := statusline.Merge(path, []byte(fmt.Sprintf(`{"windows":{"seven_day":{"used_percentage":20,"resets_at":9999999999}},"at":%v}`, soon))); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	s = statusline.Saved{}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if w := s.Windows["five_hour"]; w.UsedPercentage != 5 || w.At != later {
		t.Errorf("five_hour carried over: %+v", s.Windows)
	}
	if w := s.Windows["seven_day"]; w.UsedPercentage != 20 || w.At != soon {
		t.Errorf("seven_day: %+v", s.Windows)
	}
}

// A worker's usage file is taken in when it is the newer reading, and left out when the Mac's is newer.
func TestMergeKeepsTheNewestReading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage", "default.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"windows":{"five_hour":{"used_percentage":10,"resets_at":9999999999}},"at":100}`), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func() statusline.Saved {
		t.Helper()
		var s statusline.Saved
		b, _ := os.ReadFile(path)
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if changed, err := statusline.Merge(path, []byte(`{"windows":{"five_hour":{"used_percentage":80,"resets_at":9999999999}},"at":50}`)); changed || err != nil {
		t.Errorf("an older reading: changed %v, %v", changed, err)
	}
	if got := read().Windows["five_hour"].UsedPercentage; got != 10 {
		t.Errorf("after an older reading: %v%%, want 10", got)
	}
	if changed, err := statusline.Merge(path, []byte(`{"windows":{"five_hour":{"used_percentage":80,"resets_at":9999999999}},"at":200}`)); !changed || err != nil {
		t.Errorf("a newer reading: changed %v, %v", changed, err)
	}
	if s := read(); s.Windows["five_hour"].UsedPercentage != 80 || s.At != 200 {
		t.Errorf("after a newer reading: %+v", s)
	}
	if changed, _ := statusline.Merge(path, []byte(`not json`)); changed {
		t.Errorf("a broken file was taken in")
	}
}

// A worker's reading from later than now, in the file's time or a window's, is left out: taken in, it would be the
// newest for good and keep every true reading out. A clock a little ahead is no more than that.
func TestMergeLeavesOutAReadingFromTheFuture(t *testing.T) {
	now := float64(time.Now().Unix())
	hour := now + 3600
	reading := func(at, windowAt float64) []byte {
		return []byte(fmt.Sprintf(`{"windows":{"five_hour":{"used_percentage":1,"resets_at":9999999999,"at":%f}},"at":%f}`, windowAt, at))
	}
	path := filepath.Join(t.TempDir(), "usage", "default.json")
	for name, b := range map[string][]byte{"the file": reading(hour, now), "a window": reading(now, hour), "both": reading(9e18, 9e18)} {
		if changed, err := statusline.Merge(path, b); changed || !errors.Is(err, statusline.ErrAhead) {
			t.Errorf("%s from the future: changed %v, %v", name, changed, err)
		}
	}
	if changed, err := statusline.Merge(path, reading(now+20, now+20)); !changed || err != nil {
		t.Errorf("a clock 20 seconds ahead: changed %v, %v", changed, err)
	}
	if changed, err := statusline.Merge(path, reading(now+30, now+25)); !changed || err != nil {
		t.Errorf("the next reading: changed %v, %v", changed, err)
	}
}
