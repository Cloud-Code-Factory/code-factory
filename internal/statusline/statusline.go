// Package statusline is the jobs' status line (`code-factory statusline <usage file> [<command>]`): it saves the
// usage windows to the account's usage file for the scheduler's cap, then prints the account's own status line
// command's output, or its own line (the model, the context used and the account's usage) when there is no such
// command or it gives nothing. Written fresh after busd's statusline.py (SOURCE.md).
package statusline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// CommandTimeout is how long the account's own status line command may run before code-factory's line is shown
// instead, so a hung script can't pile up status line processes.
const CommandTimeout = 3 * time.Second

// MaxOutput is the most of the account's command's output kept; a command that prints more is cut off there.
const MaxOutput = 64 << 10

type window struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"`
}

type input struct {
	Model struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
	ContextWindow struct {
		UsedPercentage *float64 `json:"used_percentage"`
	} `json:"context_window"`
	RateLimits map[string]window `json:"rate_limits"`
}

// CarryOver is how long after the last report that had a window a report that leaves it out still keeps it.
// Claude Code can leave a window out of rate_limits (an account with only the weekly window), so a report without
// one isn't proof the window is gone; but a window kept until its reset could hold Auto paused on a reading days old.
const CarryOver = 15 * time.Minute

// Saved is a usage file: each window's used percentage (0-100) and reset time (Unix seconds), and when it was saved.
type Saved struct {
	Windows map[string]SavedWindow `json:"windows"`
	At      float64                `json:"at"`
}

// SavedWindow is one usage window: At is when a report last had it (Unix seconds); 0 in a file an older code-factory saved,
// where the file's At stands in (Reported).
type SavedWindow struct {
	UsedPercentage float64 `json:"used_percentage"`
	ResetsAt       float64 `json:"resets_at"`
	At             float64 `json:"at,omitempty"`
}

// Reported is when a report last had the window: its own At, or the file's (fileAt) when it has none.
func (w SavedWindow) Reported(fileAt float64) float64 {
	if w.At == 0 {
		return fileAt
	}
	return w.At
}

// Current is whether a window in a file saved at fileAt still counts: it was reported within CarryOver of the file.
func (w SavedWindow) Current(fileAt float64) bool {
	return fileAt-w.Reported(fileAt) < CarryOver.Seconds()
}

var labels = []struct{ key, label string }{{"five_hour", "5h"}, {"seven_day", "7d"}}

// Run reads the status line's JSON from in, saves rate_limits to usageFile, and writes the line to out: the output
// of command (the account's own status line command, "" for none), run by sh -c in this process's folder and
// environment with the same JSON on its stdin, or code-factory's own line when there is no command or it fails,
// times out or prints nothing. It never fails: on bad input the line is empty.
func Run(in io.Reader, out io.Writer, usageFile, command string) {
	raw, err := io.ReadAll(in)
	var d input
	if err == nil {
		// A Decoder, not Unmarshal: a JSON value followed by other bytes is still read, as before.
		err = json.NewDecoder(bytes.NewReader(raw)).Decode(&d)
	}
	if err != nil {
		// Input code-factory can't read is still the account's command's to show: it may read what this doesn't.
		if line, ok := runCommand(command, raw); ok {
			_, _ = out.Write(line)
			return
		}
		fmt.Fprintln(out)
		return
	}
	parts := []string{}
	if d.Model.DisplayName != "" {
		parts = append(parts, d.Model.DisplayName)
	}
	if p := d.ContextWindow.UsedPercentage; p != nil {
		parts = append(parts, fmt.Sprintf("ctx %.0f%%", *p))
	}
	now := float64(time.Now().Unix())
	fresh := map[string]SavedWindow{}
	for _, l := range labels {
		w, ok := d.RateLimits[l.key]
		if !ok || w.UsedPercentage == nil || w.ResetsAt == nil {
			continue
		}
		fresh[l.key] = SavedWindow{UsedPercentage: *w.UsedPercentage, ResetsAt: *w.ResetsAt}
		parts = append(parts, fmt.Sprintf("%s %.0f%%", l.label, *w.UsedPercentage))
	}
	// The usage is saved first, so a slow or broken command never stops the save.
	if len(fresh) > 0 {
		_ = save(usageFile, fresh, now)
	}
	if line, ok := runCommand(command, raw); ok {
		_, _ = out.Write(line)
		return
	}
	fmt.Fprintln(out, strings.Join(parts, " · "))
}

// runCommand runs the account's own status line command as Claude Code does (sh -c, the status JSON on stdin) for at
// most CommandTimeout; ok is false when there is none, or it failed, timed out or printed only blanks. Its whole
// process group is killed at the time limit, or when this process is told to stop (Claude Code replacing or ending
// the status line), and again once it has exited, so a script's children (a background `&` too) don't outlive it.
// A command that exits but leaves a background child holding its output still counts: what it printed is shown.
// Only the first MaxOutput bytes of its output are kept.
func runCommand(command string, stdin []byte) ([]byte, bool) {
	if strings.TrimSpace(command) == "" {
		return nil, false
	}
	sig, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(sig, CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var buf capped
	cmd.Stdout = &buf
	err := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // whatever of its group is left
	}
	out := buf.Bytes()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		err = nil // it exited cleanly; only a background child kept its output open
	}
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return nil, false
	}
	return out, true
}

// capped is a buffer that keeps the first MaxOutput bytes written to it and drops the rest, while telling the
// writer everything was written so the command isn't stopped by a broken pipe. The buffer is a named field, not
// embedded, so io.Copy can't reach bytes.Buffer's ReadFrom and skip the cap.
type capped struct{ buf bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := MaxOutput - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (c *capped) Bytes() []byte { return c.buf.Bytes() }

// save writes the report's windows (each reported at now, unless it says when), keeping a window this report left
// out from the last file while it hasn't reset and was reported within CarryOver of now, atomically (a
// temporary file in the same folder, renamed).
func save(path string, fresh map[string]SavedWindow, now float64) error {
	var last Saved
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &last)
	}
	out := map[string]SavedWindow{}
	for k, w := range fresh {
		w.At = w.Reported(now)
		if w.Current(now) {
			out[k] = w
		}
	}
	for k, w := range last.Windows {
		if _, ok := fresh[k]; ok || w.ResetsAt <= now {
			continue
		}
		w.At = w.Reported(last.At)
		if w.Current(now) {
			out[k] = w
		}
	}
	fresh = out
	b, err := json.Marshal(Saved{Windows: fresh, At: now})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".usage-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// clockAhead is how far ahead of this machine's clock another's may be.
const clockAhead = time.Minute

// ErrAhead is that a usage reading says it is from later than now.
var ErrAhead = errors.New("the reading's time is later than now: is the clock there fast?")

// Merge takes in a usage file another machine saved (a worker's): usage is the account's, so when other is
// the newer reading (its At) it is saved to path as a report there would be, at its own time: a window it leaves out
// is kept only as save keeps one. It is true when path changed. A file that isn't a usage file, has no windows, or
// says it is from later than now (clockAhead aside) changes nothing: kept, such a reading would be the newest for good.
// The last is ErrAhead.
func Merge(path string, other []byte) (bool, error) {
	var in, last Saved
	if json.Unmarshal(other, &in) != nil || len(in.Windows) == 0 {
		return false, nil
	}
	latest := float64(time.Now().Add(clockAhead).Unix())
	at := in.At
	for _, w := range in.Windows {
		at = max(at, w.At)
	}
	if at > latest {
		return false, ErrAhead
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &last)
	}
	if in.At <= last.At {
		return false, nil
	}
	return true, save(path, in.Windows, in.At)
}
