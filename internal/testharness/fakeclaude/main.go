// Command fakeclaude stands in for `claude` in tests. Everything it does is recorded under $FAKE_CLAUDE_DIR.
//
//   - `claude auth status [--json]` prints $FAKE_CLAUDE_DIR/auth.json, or a claude.ai login when there is none, and
//     appends {args, env, dir} to auth.jsonl. On the harness's fake worker ($FAKE_ON_WORKER set) it prints
//     worker-auth.json instead, when there is one.
//
//   - `claude auth login` (login.go) prints the sign-in link as the real one does with no terminal (an OSC 8 hyperlink,
//     then the paste prompt) and waits for a code on stdin; signed in, `auth status` with that CLAUDE_CONFIG_DIR
//     reports a claude.ai login from then on, whatever auth.json says. It leaves claude's first-run setup to do: the
//     folder's .claude.json (~/.claude.json with CLAUDE_CONFIG_DIR unset) without hasCompletedOnboarding.
//
//   - With no arguments, on an account whose first-run setup isn't finished, it is that setup (firstrun.go): it is
//     recorded in runs.jsonl as a session is, and a line typed finishes it.
//
//   - Any other call is a session: it appends {args, env, dir} to runs.jsonl, finishes the first-run setup (sets
//     hasCompletedOnboarding in .claude.json), prints a line naming its session id,
//     then reads what is typed into it, line by line, appending each to typed-<session id>.txt and echoing it.
//
//   - `--resume <session id>` goes on with a session: it is recorded as one, and ends at once, as the real one does, when
//     that session has no transcript (looked for only on a named account, whose transcripts the fake writes).
//
//   - Typed cues act like a session (hooks.go): `!ask` shows a permission dialog and fires the Notification hook,
//     `!ask-quiet` shows it without the hook, `!stop` ends the turn and fires the Stop hook, `!stop-bg` fires it with a
//     background task still running (its screen saying so), `!stop-shells` fires it with background shells running
//     (listed in the hook, and on its screen), `!stop-shells-unlisted` with them only on its screen,
//     `!stop-shells-late` as that but drawing its finished line a moment after the hook, `!stop-bare <message>` fires the Stop hook with no message (read from the transcript), `!stop-lost` ends the turn
//     with no Stop hook (as if its post was lost), `!notify <type>` fires the Notification hook of that type at an
//     idle screen, `!notify-shells <type>` at one saying background shells still run (`!notify-shells-wrapped <type>` with
//     that line wrapped, as on a narrow pane, `!notify-monitor <type>` with a monitor on it), `!stop-bg-idle` fires the
//     Stop hook with a background task running and then idle_prompt, its screen saying nothing of the task, `!idle-shells-late` fires
//     idle_prompt at a busy screen and then draws that line, `!shells-running` draws that line with no hook (`!monitor-running` with a monitor on it),
//     `!stop-ask` fires the Stop hook with a permission dialog on screen, `!question` shows a question's dialog and `!trust` the folder-trust check (no
//     hook), `!plain <message>` ends the turn on Claude Code's own screen, the message above its input box, with no hook
//     (`!plain-shells <message>` with background shells still running, `!plain-monitor <message>` with a monitor), `!clear` empties that screen as /clear does,
//     `!first-run` Claude Code's first-run theme picker and `!login` its "Select login method" (no hook, no
//     transcript), `!starting` a still, idle-looking startup screen with no transcript yet, `!quiet-run` prints a line every 50ms with no working line until the next cue (a long tool run), `!exit`
//     ends the session (as a crash or /exit would), `!sh <script>` runs script with sh in the session's folder and
//     environment, as Claude's Bash tool would, appending "\n$ <script>\n", what it printed and "exit <status>\n" to
//     sh-<session id>.txt. The line typed after a dialog answers it: the screen clears and
//     shows claude working. Any other line (not a `!` cue) also shows claude working, as does the session's start: the
//     screen check reads an idle screen on a working job as a Stop that was lost.
//
//   - Hooks are run as Claude Code runs them, with the JSON it passes: an http hook is posted to, a command hook (a
//     worker's, ADR 0007) runs through `sh -c` with the JSON on stdin. Each run's outcome goes to hooks.jsonl. The
//     worker image (packaging/worker) carries this fake as its stub claude.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Call is one recorded call.
type Call struct {
	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`
	Dir  string            `json:"dir"`
}

func main() {
	dir := os.Getenv("FAKE_CLAUDE_DIR")
	if dir == "" {
		fail("FAKE_CLAUDE_DIR isn't set")
	}
	args := os.Args[1:]
	if len(args) >= 2 && args[0] == "auth" && args[1] == "login" {
		authLogin(dir, args)
		return
	}
	if len(args) >= 2 && args[0] == "auth" && args[1] == "status" {
		record(filepath.Join(dir, "auth.jsonl"), args)
		b, err := os.ReadFile(filepath.Join(dir, "auth.json"))
		if os.Getenv("FAKE_ON_WORKER") != "" {
			if wb, werr := os.ReadFile(filepath.Join(dir, "worker-auth.json")); werr == nil {
				b, err = wb, nil
			}
		}
		if signedIn(dir) {
			b, err = []byte(`{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "subscriptionType": "pro"}`), nil
		}
		if err != nil {
			b = []byte(`{"loggedIn": true, "authMethod": "claude.ai", "apiProvider": "firstParty", "subscriptionType": "max"}`)
		}
		os.Stdout.Write(b)
		return
	}
	record(filepath.Join(dir, "runs.jsonl"), args)
	if len(args) == 0 && !onboarded() {
		firstRun(dir)
		return
	}
	finishSetup()
	session := "none"
	if i := slices.Index(args, "--session-id"); i >= 0 && i+1 < len(args) {
		session = args[i+1]
	}
	if i := slices.Index(args, "--resume"); i >= 0 && i+1 < len(args) {
		session = args[i+1]
		if p := (&hooks{session: session}).transcriptPath(); os.Getenv("CLAUDE_CONFIG_DIR") != "" {
			if _, err := os.Stat(p); err != nil {
				fail("No conversation found with session ID: " + session)
			}
		}
	}
	fmt.Printf("fake claude: session %s\n", session)
	fmt.Print(workingScreen)
	typed, err := os.OpenFile(filepath.Join(dir, "typed-"+session+".txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err.Error())
	}
	h := sessionHooks(dir, args, session)
	asking := false
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		fmt.Fprintln(typed, sc.Text())
		fmt.Printf("got: %s\n", sc.Text())
		if asking {
			asking = false
			fmt.Print(clearScreen + workingScreen)
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(sc.Text()), "!") {
			fmt.Print(workingScreen)
			continue
		}
		if strings.TrimSpace(sc.Text()) == "!exit" {
			os.Exit(0)
		}
		if script, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "!sh "); ok {
			runShell(dir, session, script)
			continue
		}
		asking = h.cue(sc.Text())
	}
}

// runShell runs script as the session's Bash tool would, and appends it, what it printed and its exit status to
// sh-<session>.txt.
func runShell(dir, session, script string) {
	out, err := exec.Command("/bin/sh", "-c", script).CombinedOutput()
	code := 0
	if err != nil {
		code = 1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	f, ferr := os.OpenFile(filepath.Join(dir, "sh-"+session+".txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if ferr != nil {
		fail(ferr.Error())
	}
	defer f.Close()
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	fmt.Fprintf(f, "\n$ %s\n%sexit %d\n", script, out, code)
}

func record(path string, args []string) {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	wd, _ := os.Getwd()
	b, _ := json.Marshal(Call{Args: args, Env: env, Dir: wd})
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err.Error())
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
