package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const clearScreen = "\033[H\033[2J"

// workingScreen is Claude Code at work: the screen check reads it as busy.
const workingScreen = "✶ Working… (1s · esc to interrupt)\n"

// inputBox is Claude Code's input box holding text, and the status line under it.
func inputBox(text string) string {
	rule := strings.Repeat("─", 40)
	return rule + "\n❯ " + text + "\n" + rule + "\n  widgets  code-factory/term\n  ⏵⏵ auto mode on (shift+tab to cycle)\n"
}

// hooks fires the session's hooks as Claude Code does: each http hook in its --settings, with the headers it names
// and only the variables it allows. Every post's outcome is appended to hooks.jsonl.
type hooks struct {
	dir, session string
	mode         string        // permission_mode: --permission-mode's value, or default
	quiet        chan struct{} // closed to end a !quiet-run's output
	settings     struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type           string            `json:"type"`
				URL            string            `json:"url"`
				Command        string            `json:"command"`
				Timeout        int               `json:"timeout"`
				Headers        map[string]string `json:"headers"`
				AllowedEnvVars []string          `json:"allowedEnvVars"`
			} `json:"hooks"`
		} `json:"hooks"`
		StatusLine struct {
			Command string `json:"command"`
		} `json:"statusLine"`
	}
}

func sessionHooks(dir string, args []string, session string) *hooks {
	h := &hooks{dir: dir, session: session, mode: "default"}
	if i := slices.Index(args, "--permission-mode"); i >= 0 && i+1 < len(args) {
		h.mode = args[i+1]
	}
	if i := slices.Index(args, "--settings"); i >= 0 && i+1 < len(args) {
		_ = json.Unmarshal([]byte(args[i+1]), &h.settings)
	}
	return h
}

// cue acts on a typed line; it is true when a dialog now waits for an answer.
func (h *hooks) cue(line string) bool {
	if h.quiet != nil { // any cue ends a !quiet-run
		close(h.quiet)
		h.quiet = nil
	}
	// `!stop <message>`: the turn ends with that as its last assistant message (\n in it is a line break).
	if msg, ok := strings.CutPrefix(strings.TrimSpace(line), "!stop "); ok {
		msg = strings.ReplaceAll(msg, `\n`, "\n")
		fmt.Print(clearScreen + msg + "\n\n✻ Worked for 3s\n\n> \n")
		h.transcript(msg)
		h.fire("Stop", map[string]any{"stop_hook_active": false, "last_assistant_message": msg, "background_tasks": []any{}})
		return false
	}
	// `!plain <message>`: a finished turn as Claude Code draws it, with a suggested reply in its input box and a two-line
	// status line, and no hook. `!plain-shells <message>`: the same with background shells still running,
	// and `!plain-monitor <message>` with a shell and a monitor.
	for cue, running := range map[string]string{"!plain ": "", "!plain-shells ": " · 2 shells still running",
		"!plain-monitor ": " · 1 shell, 1 monitor still running"} {
		if msg, ok := strings.CutPrefix(strings.TrimSpace(line), cue); ok {
			fmt.Print(clearScreen + "⏺ " + msg + "\n\n✻ Worked for 3s · done 11:15 AM" + running + "\n\n" + inputBox("yes, do that"))
			return false
		}
	}
	// `!stop-bare <message>`: the turn ends as with !stop, but its Stop hook carries no last assistant message, so it
	// is read from the transcript the hook names. The screen shows only the finished line, so nothing but the
	// transcript holds the message.
	if msg, ok := strings.CutPrefix(strings.TrimSpace(line), "!stop-bare "); ok {
		msg = strings.ReplaceAll(msg, `\n`, "\n")
		fmt.Print(clearScreen + "✻ Worked for 3s\n\n> \n")
		h.transcript(msg)
		h.fire("Stop", map[string]any{"stop_hook_active": false, "background_tasks": []any{}})
		return false
	}
	// `!stop-lost [message]`: the turn ends as with !stop, but its Stop hook never arrives (as when code-factory
	// was restarting).
	if line := strings.TrimSpace(line); line == "!stop-lost" || strings.HasPrefix(line, "!stop-lost ") {
		msg := strings.TrimSpace(strings.TrimPrefix(line, "!stop-lost"))
		if msg == "" {
			msg = "Done."
		}
		msg = strings.ReplaceAll(msg, `\n`, "\n")
		fmt.Print(clearScreen + msg + "\n\n✻ Worked for 3s\n\n> \n")
		h.transcript(msg)
		return false
	}
	// `!notify <type>`: the turn is over with nothing left running and Claude Code sends the Notification hook of that
	// type (idle_prompt about a minute after a turn ends). `!notify-shells <type>`: the same while background shells
	// still run, as the finished line says.
	if typ, ok := strings.CutPrefix(strings.TrimSpace(line), "!notify "); ok {
		fmt.Print(clearScreen + "✻ Worked for 3s\n\n> \n")
		h.fire("Notification", map[string]any{"message": "Claude is waiting for your input", "notification_type": typ})
		return false
	}
	// `!notify-shells-wrapped <type>`: as !notify-shells on a narrow pane, where Claude Code wraps the finished line
	// onto an indented line of its own. `!notify-monitor <type>`: with a monitor running beside a shell.
	for cue, finished := range map[string]string{
		"!notify-shells ":         "✻ Worked for 3s · done 11:15 AM · 1 shell still running",
		"!notify-monitor ":        "✻ Baked for 0s · done 4:33 PM · 1 shell, 1 monitor still running",
		"!notify-shells-wrapped ": "✻ Cogitated for 1m 23s · done 9:06 PM · 1 shell still\n  running",
	} {
		if typ, ok := strings.CutPrefix(strings.TrimSpace(line), cue); ok {
			fmt.Print(clearScreen + "A background run is waiting on the CI checks and the Claude review.\n\n" + finished + "\n\n> \n")
			h.fire("Notification", map[string]any{"message": "Claude is waiting for your input", "notification_type": typ})
			return false
		}
	}
	// `!quiet-run`: a long tool run with no working line: a new line of output every 50ms, until the next cue.
	if strings.TrimSpace(line) == "!quiet-run" {
		fmt.Print(clearScreen)
		h.quiet = make(chan struct{})
		go func(stop chan struct{}) {
			for i := 1; ; i++ {
				select {
				case <-stop:
					return
				case <-time.After(50 * time.Millisecond):
					fmt.Printf("test output line %d\n", i)
				}
			}
		}(h.quiet)
		return false
	}
	// `!usage <5h %> <7d %>`: the status line runs with those rate_limits, both windows resetting in an hour.
	if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "!usage "); ok {
		var five, seven float64
		if _, err := fmt.Sscanf(rest, "%g %g", &five, &seven); err == nil {
			h.statusLine(five, seven)
		}
		return false
	}
	switch strings.TrimSpace(line) {
	case "!clear":
		fmt.Print(clearScreen + "❯ /clear\n  ⎿  (no content)\n\n" + inputBox(""))
	case "!ask", "!ask-quiet":
		fmt.Print(clearScreen + "Bash command\n\n  make test\n\nDo you want to proceed?\n❯ 1. Yes\n  2. No\n")
		if line == "!ask" {
			h.fire("Notification", map[string]any{"message": "Claude needs your permission to use Bash",
				"notification_type": "permission_prompt"})
		}
		return true
	case "!question":
		// A question asked in a dialog (AskUserQuestion), with no hook.
		fmt.Print(clearScreen + "Which label fits?\n\n❯ 1. ready-for-agent\n  2. needs-info\n  3. Type something.\n\n" +
			"Enter to select · ↑/↓ to navigate · Esc to cancel\n")
		return true
	case "!trust":
		// The folder-trust check, as a first session in a folder its account hasn't trusted shows it: no hook fires.
		wd, _ := os.Getwd()
		fmt.Print(clearScreen + "Accessing workspace:\n\n " + wd + "\n\nQuick safety check: Is this a project you created or one you trust?\n\n" +
			"❯ 1. Yes, I trust this folder\n  2. No, exit\n\nEnter to confirm · Esc to cancel\n")
		return true
	case "!first-run":
		// Claude Code's first-run setup, on an account that hasn't finished it: the welcome and its theme
		// picker. No hook fires, and there is no transcript.
		fmt.Print(clearScreen + " Welcome to Claude Code v2.0.76\n\n Let's get started.\n\n" +
			" Choose the text style that looks best with your terminal\n To change this later, run /theme\n\n" +
			" ❯ 1. Dark mode ✔\n   2. Light mode\n   3. Dark mode (colorblind-friendly)\n")
		return true
	case "!login":
		// The setup's sign-in screen, after the theme picker: an idle-looking screen with no hook and no transcript.
		fmt.Print(clearScreen + " Claude Code can be used with your Claude subscription or billed based on API usage " +
			"through your Console account.\n\n Select login method:\n\n" +
			" ❯ 1. Claude account with subscription · Pro, Max, Team, or Enterprise\n\n" +
			"   2. Anthropic Console account · API usage billing\n")
		return true
	case "!starting":
		// Claude Code still starting (a cold machine, a changelog to show): its screen reads idle and stays still, its
		// prompt not yet submitted, so there is no transcript yet.
		fmt.Print(clearScreen + " Claude Code v2.0.76\n\n What's new:\n • Faster startup\n\n> \n")
		return false
	case "!stop-lost-untranscribed":
		// A turn that ran (a hook fired: here a Notification code-factory doesn't act on) and ended with its Stop hook
		// lost, its transcript somewhere code-factory doesn't look: no transcript is found.
		fmt.Print(clearScreen + workingScreen)
		h.fire("Notification", map[string]any{"message": "Claude Code has an update", "notification_type": "auth_success"})
		fmt.Print(clearScreen + "Done.\n\n✻ Worked for 3s\n\n> \n")
		return false
	case "!stop-ask":
		// The turn ends, and a permission dialog is on screen as it does (no Notification hook).
		fmt.Print(clearScreen + "Bash command\n\n  make test\n\nDo you want to proceed?\n❯ 1. Yes\n  2. No\n")
		h.fire("Stop", map[string]any{"stop_hook_active": false, "last_assistant_message": "Done.", "background_tasks": []any{}})
		return true
	case "!stop":
		fmt.Print(clearScreen + "✻ Worked for 3s\n\n> \n")
		h.transcript("Done.")
		h.fire("Stop", map[string]any{"stop_hook_active": false, "last_assistant_message": "Done.", "background_tasks": []any{}})
	case "!stop-bg":
		// The main turn is over; the skill's background agents still run, as the finished line says.
		fmt.Print(clearScreen + "✻ Worked for 3s · done 11:15 AM · 1 still running\n\n> \n")
		h.fire("Stop", map[string]any{"stop_hook_active": false, "last_assistant_message": "Waiting on agents.",
			"background_tasks": []any{map[string]any{"id": "a1", "type": "agent", "status": "running", "description": "builds #3"}}})
	case "!stop-bg-unseen", "!stop-bg-idle":
		// As !stop-bg, but the finished line doesn't say the agents run, as when Claude Code draws that in a form the
		// screen check doesn't know: only the Stop hook's background_tasks says so. !stop-bg-idle: the idle_prompt Notification follows it.
		fmt.Print(clearScreen + "✻ Worked for 3s\n\n> \n")
		h.transcript("I'll merge each branch as it reports.")
		h.fire("Stop", map[string]any{"stop_hook_active": false, "last_assistant_message": "I'll merge each branch as it reports.",
			"background_tasks": []any{map[string]any{"id": "a1", "type": "agent", "status": "running", "description": "builds #3"}}})
		if strings.TrimSpace(line) == "!stop-bg-idle" {
			h.fire("Notification", map[string]any{"message": "Claude is waiting for your input", "notification_type": "idle_prompt"})
		}
	case "!stop-shells":
		// The merge skill's turn is over while it waits on CI and the Claude review in background shells, which the
		// Stop hook lists. The task type is a guess: code-factory reads only each task's status.
		fmt.Print(clearScreen + "A background run is waiting on the CI checks and the Claude review.\n\n" +
			"✻ Worked for 3s · done 11:15 AM · 2 shells still running\n\n> \n")
		h.transcript("A background run is waiting on the CI checks and the Claude review.")
		h.fire("Stop", map[string]any{"stop_hook_active": false,
			"last_assistant_message": "A background run is waiting on the CI checks and the Claude review.",
			"background_tasks": []any{
				map[string]any{"id": "b1", "type": "local_bash", "status": "running", "description": "gh pr checks --watch"},
				map[string]any{"id": "b2", "type": "local_bash", "status": "running", "description": "wait for the Claude review"},
			}})
	case "!stop-shells-unlisted":
		// As !stop-shells, but the Stop hook doesn't list the shells: only the screen says they run.
		fmt.Print(clearScreen + "A background run is waiting on the CI checks and the Claude review.\n\n" +
			"✻ Worked for 3s · done 11:15 AM · 1 shell still running\n\n> \n")
		h.transcript("A background run is waiting on the CI checks and the Claude review.")
		h.fire("Stop", map[string]any{"stop_hook_active": false,
			"last_assistant_message": "A background run is waiting on the CI checks and the Claude review.",
			"background_tasks":       []any{}})
	case "!stop-shells-late":
		// As !stop-shells-unlisted, but the Stop hook fires before the finished line is drawn, as Claude Code may
		// run it: the screen still reads busy when the hook arrives, and says the shells run a moment later.
		fmt.Print(clearScreen + workingScreen)
		h.transcript("A background run is waiting on the CI checks and the Claude review.")
		go h.fire("Stop", map[string]any{"stop_hook_active": false,
			"last_assistant_message": "A background run is waiting on the CI checks and the Claude review.",
			"background_tasks":       []any{}})
		time.Sleep(300 * time.Millisecond)
		fmt.Print(clearScreen + "A background run is waiting on the CI checks and the Claude review.\n\n" +
			"✻ Churned for 54s · 2 shells still running\n\n> \n")
	case "!shells-running":
		// The finished line saying background shells still run, drawn with no hook.
		fmt.Print(clearScreen + "A background run is waiting on the CI checks and the Claude review.\n\n" +
			"✻ Churned for 54s · 2 shells still running\n\n> \n")
	case "!monitor-running":
		// As !shells-running, with a monitor.
		fmt.Print(clearScreen + "✻ Baked for 0s · done 4:33 PM · 1 monitor still running\n\n> \n")
	case "!idle-shells-late":
		// The idle_prompt Notification arrives while the screen still reads busy, and the finished line saying the
		// background shells run is drawn just after: the hook alone can't tell they run.
		fmt.Print(clearScreen + workingScreen)
		h.fire("Notification", map[string]any{"message": "Claude is waiting for your input", "notification_type": "idle_prompt"})
		fmt.Print(clearScreen + "A background run is waiting on the CI checks and the Claude review.\n\n" +
			"✻ Churned for 54s · 2 shells still running\n\n> \n")
	}
	return false
}

// transcriptPath is where Claude Code keeps the session's transcript, which its hooks get as transcript_path:
// <config dir>/projects/<the working folder, everything but letters and digits made "-">/<session>.jsonl, the
// config dir being $CLAUDE_CONFIG_DIR, or ~/.claude when it is unset.
func (h *hooks) transcriptPath() string {
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	if cfg == "" {
		home, _ := os.UserHomeDir()
		cfg = filepath.Join(home, ".claude")
	}
	wd, _ := os.Getwd()
	enc := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, wd)
	return filepath.Join(cfg, "projects", enc, h.session+".jsonl")
}

// transcript appends the turn's last assistant message to the session's transcript (transcriptPath). Only for a
// named account (CLAUDE_CONFIG_DIR set): the default one's folder is the real ~/.claude.
func (h *hooks) transcript(msg string) {
	if os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		return
	}
	path := h.transcriptPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	b, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": h.session,
		"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": msg}}}})
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// fire runs the event's hooks from --settings with what Claude Code passes them: the event's own fields plus
// session_id, transcript_path, cwd, permission_mode and hook_event_name. An http hook gets them as its POST's body, a
// command hook (as a worker's are, ADR 0007) on stdin, run through a shell in the session's folder.
func (h *hooks) fire(event string, payload map[string]any) {
	payload["session_id"], payload["hook_event_name"] = h.session, event
	payload["cwd"], _ = os.Getwd()
	payload["transcript_path"], payload["permission_mode"] = h.transcriptPath(), h.mode
	body, _ := json.Marshal(payload)
	for _, m := range h.settings.Hooks[event] {
		for _, hk := range m.Hooks {
			if hk.Type == "command" {
				h.runCommand(event, hk.Command, hk.Timeout, body)
				continue
			}
			if hk.Type != "http" {
				continue
			}
			req, err := http.NewRequest("POST", hk.URL, bytes.NewReader(body))
			if err != nil {
				h.log(event, 0, err.Error())
				continue
			}
			req.Header.Set("Content-Type", "application/json")
			for k, v := range hk.Headers {
				req.Header.Set(k, os.Expand(v, func(name string) string {
					if slices.Contains(hk.AllowedEnvVars, name) {
						return os.Getenv(name)
					}
					return ""
				}))
			}
			c := http.Client{Timeout: 10 * time.Second}
			resp, err := c.Do(req)
			if err != nil {
				h.log(event, 0, err.Error())
				continue
			}
			resp.Body.Close()
			h.log(event, resp.StatusCode, "")
		}
	}
}

// runCommand runs a command hook as Claude Code does: `sh -c command`, the hook's JSON on stdin, cut off after its
// timeout (seconds; Claude Code's default is 60). Its exit code is logged as the status.
func (h *hooks) runCommand(event, command string, timeout int, body []byte) {
	if timeout <= 0 {
		timeout = 60
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Stdin = bytes.NewReader(body)
	out, err := cmd.CombinedOutput()
	if err != nil {
		code := -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		h.log(event, code, err.Error()+": "+string(out))
		return
	}
	h.log(event, 0, "")
}

// statusLine runs the status line command from --settings as Claude Code does: through a shell, with the status
// JSON on stdin, and shows what it printed below the screen.
func (h *hooks) statusLine(five, seven float64) {
	resets := time.Now().Add(time.Hour).Unix()
	in, _ := json.Marshal(map[string]any{
		"session_id": h.session, "model": map[string]any{"display_name": "Fake"},
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": five, "resets_at": resets},
			"seven_day": map[string]any{"used_percentage": seven, "resets_at": resets},
		},
	})
	cmd := exec.Command("sh", "-c", h.settings.StatusLine.Command)
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		h.log("statusLine", 0, err.Error()+": "+string(out)+stderr.String())
		return
	}
	fmt.Print("\n" + string(out))
}

func (h *hooks) log(event string, status int, errMsg string) {
	b, _ := json.Marshal(map[string]any{"event": event, "status": status, "error": errMsg})
	f, err := os.OpenFile(filepath.Join(h.dir, "hooks.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}
