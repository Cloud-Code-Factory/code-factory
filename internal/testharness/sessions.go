package testharness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// ScreenCheck is how often the server under test reads its sessions' screens: quicker than a real one, so a test
// sees the fallback within its wait.
var ScreenCheck = 200 * time.Millisecond

// Refresh is how often the server under test's scheduler reads the queues from GitHub (a real one: minutes).
var Refresh = 300 * time.Millisecond

// TypeInto types line and Enter into the session of the job named name, as someone at its terminal would. The fake
// claude reads cues from it (fakeclaude: !ask, !ask-quiet, !stop, !stop-bg).
func (s *Server) TypeInto(name, line string) {
	s.t.Helper()
	s.typeOn(s.Tmux, name, line)
}

// TypeIntoWorker is TypeInto for a job whose session runs on the fake worker (Options.FakeWorker).
func (s *Server) TypeIntoWorker(name, line string) {
	s.t.Helper()
	s.typeOn(s.WorkerTmux, name, line)
}

func (s *Server) typeOn(tm *tmux.Tmux, name, line string) {
	s.t.Helper()
	ctx := context.Background()
	ws, err := tm.Windows(ctx, "code-factory")
	if err != nil {
		s.t.Fatal(err)
	}
	for _, w := range ws {
		if w.Name == name {
			if err := tm.SendKeys(ctx, w.Pane, line, true); err != nil {
				s.t.Fatal(err)
			}
			if err := tm.SendKeys(ctx, w.Pane, "Enter", false); err != nil {
				s.t.Fatal(err)
			}
			return
		}
	}
	s.t.Fatalf("no window named %s in %+v", name, ws)
}

// Screen is what the job named name's session shows now.
func (s *Server) Screen(name string) string {
	ws, _ := s.Tmux.Windows(context.Background(), "code-factory")
	for _, w := range ws {
		if w.Name == name {
			out, _ := s.Tmux.Capture(context.Background(), w.Pane, 0)
			return out
		}
	}
	return ""
}

// HookPost is one hook the fake claude fired: its event and the server's answer (0: no answer, with the error).
type HookPost struct {
	Event  string `json:"event"`
	Status int    `json:"status"`
	Error  string `json:"error"`
}

// HookPosts is every hook the fake claude fired, so far.
func (s *Server) HookPosts() []HookPost {
	var out []HookPost
	for _, line := range jsonLines(s, "hooks.jsonl") {
		var h HookPost
		if err := json.Unmarshal([]byte(line), &h); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, h)
	}
	return out
}

// Notifications is every macOS notification the server sent, so far, as the fake osascript's arguments.
func (s *Server) Notifications() [][]string {
	var out [][]string
	for _, line := range jsonLines(s, "osascript.jsonl") {
		var a []string
		if err := json.Unmarshal([]byte(line), &a); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

func jsonLines(s *Server, file string) []string {
	b, err := os.ReadFile(filepath.Join(s.claudeDir, file))
	if err != nil || len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// SetAuth changes what the fake `claude auth status` prints from now on; empty is a claude.ai login.
func (s *Server) SetAuth(auth string) {
	s.t.Helper()
	p := filepath.Join(s.claudeDir, "auth.json")
	if auth == "" {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			s.t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(p, []byte(auth), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// BreakTmuxReads makes the server's tmux fail to list windows from now on, or, with broken false, work again. The
// server must have been started with Options.BreakableTmux.
func (s *Server) BreakTmuxReads(broken bool) {
	s.t.Helper()
	if s.tmuxBroken == "" {
		s.t.Fatal("BreakTmuxReads needs Options.BreakableTmux")
	}
	if !broken {
		if err := os.Remove(s.tmuxBroken); err != nil && !os.IsNotExist(err) {
			s.t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(s.tmuxBroken, nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// FolderPick is what the fake osascript's folder picker does: answer Folder (as osascript does, with a trailing
// slash), or Cancel (AppleScript error -128), or Fail with this message. Hold keeps it open until
// ReleaseFolderPicker.
type FolderPick struct {
	Folder string `json:"folder,omitempty"`
	Cancel bool   `json:"cancel,omitempty"`
	Fail   string `json:"fail,omitempty"`
	Hold   bool   `json:"hold,omitempty"`
}

// SetFolderPicker says what the fake folder picker does from now on.
func (s *Server) SetFolderPicker(p FolderPick) {
	s.t.Helper()
	_ = os.Remove(filepath.Join(s.claudeDir, "picker-open"))
	_ = os.Remove(filepath.Join(s.claudeDir, "picker-release"))
	writeJSON(s.t, filepath.Join(s.claudeDir, "picker.json"), p)
}

// FolderPickerOpen is whether a held fake folder picker is open now.
func (s *Server) FolderPickerOpen() bool {
	_, err := os.Stat(filepath.Join(s.claudeDir, "picker-open"))
	return err == nil
}

// ReleaseFolderPicker lets a held fake folder picker answer.
func (s *Server) ReleaseFolderPicker() {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.claudeDir, "picker-release"), nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// FolderPicks is every folder picker the server opened, so far, as the fake osascript's arguments.
func (s *Server) FolderPicks() [][]string {
	var out [][]string
	for _, line := range jsonLines(s, "picker.jsonl") {
		var a []string
		if err := json.Unmarshal([]byte(line), &a); err != nil {
			s.t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// ShellOutput is what the commands the session sessionID ran with the fake claude's !sh cue printed, each after a
// "$ <command>" line and ending with an "exit <status>" line.
func (s *Server) ShellOutput(sessionID string) string {
	b, _ := os.ReadFile(filepath.Join(s.claudeDir, "sh-"+sessionID+".txt"))
	return string(b)
}
