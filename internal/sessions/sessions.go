// Package sessions starts a job's Claude Code session: its worktree, its environment (the account's, with the
// forbidden variables removed), the sign-in check, the claude command line, and its tmux window.
package sessions

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// TmuxSession is the tmux session every job's window goes in.
const TmuxSession = "code-factory"

// forbiddenPrefixes and forbiddenNames are the variables that may not reach a job's claude, the one list every
// window uses (forbidden): anything that would bill an API key or another provider instead of the account's
// subscription, and the variables of a session started inside Claude Code, which would make the job think it is
// nested. CLAUDE_CONFIG_DIR is the account's: CleanEnv sets or removes it. HookTokenVar is a parent job's when
// code-factory runs inside a job: each job is given its own.
var (
	forbiddenPrefixes = []string{
		"ANTHROPIC_",   // API key, auth token, base URL, the Bedrock and Vertex URLs
		"CLAUDE_CODE_", // the Bedrock, Vertex and Foundry switches, a parent session's
	}
	forbiddenNames = []string{"CLAUDECODE", "CLAUDE_ENV_FILE", "CLAUDE_PID", "CLAUDE_EFFORT", "CLAUDE_CONFIG_DIR", HookTokenVar,
		"AWS_BEARER_TOKEN_BEDROCK", "CLOUD_ML_REGION"}
)

// forbidden says whether a variable may not reach a job's claude.
func forbidden(name string) bool {
	return slices.Contains(forbiddenNames, name) || slices.ContainsFunc(forbiddenPrefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}

// UnsetForbidden is sh lines that unset every forbidden variable (forbidden), made from the same list: for a command
// a worker runs before code-factory is copied there, the sign-in check of its readiness check.
func UnsetForbidden() string {
	pats := slices.Clone(forbiddenNames)
	for _, p := range forbiddenPrefixes {
		pats = append(pats, p+"*")
	}
	// Read by the shell alone, so a worker needs no sed or grep for it.
	return `for v in $(env | while IFS= read -r l; do n=${l%%=*}; case $n in (` + strings.Join(pats, "|") +
		`) echo "$n" ;; esac; done); do unset "$v" 2>/dev/null; done` + "\n"
}

// CleanEnv is env without the forbidden variables, and with CLAUDE_CONFIG_DIR set to configDir, or left unset for
// the default account (configDir empty): an unset CLAUDE_CONFIG_DIR is the default account, not ~/.claude.
func CleanEnv(env []string, configDir string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !forbidden(k) {
			out = append(out, kv)
		}
	}
	if configDir != "" {
		out = append(out, "CLAUDE_CONFIG_DIR="+configDir)
	}
	return out
}

// Auth is what code-factory reads of `claude auth status`. Nothing else of it is kept or logged: the rest names
// the account (email, organization).
type Auth struct {
	LoggedIn         bool            `json:"loggedIn"`
	AuthMethod       string          `json:"authMethod"`
	APIProvider      string          `json:"apiProvider"`
	SubscriptionType string          `json:"subscriptionType"`
	PlanTier         string          `json:"planTier"`
	LoginExpiresAt   json.RawMessage `json:"loginExpiresAt"` // an ISO time, or Unix seconds or milliseconds
	// The login: its email and organization, each "" when claude doesn't say. The page's Accounts never show
	// them; a worker's readiness check compares them with the worker's, and names both when they differ.
	Email   string `json:"email"`
	OrgID   string `json:"orgId"`
	OrgName string `json:"orgName"`
}

// LoginEnds is when the login ends; zero when claude doesn't say.
func (a Auth) LoginEnds() time.Time {
	raw := bytes.TrimSpace(a.LoginExpiresAt)
	if len(raw) == 0 || string(raw) == "null" {
		return time.Time{}
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		t, _ := time.Parse(time.RFC3339Nano, s)
		return t
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil && n > 0 {
		if n > 1e12 { // milliseconds
			return time.UnixMilli(int64(n)).UTC()
		}
		return time.Unix(int64(n), 0).UTC()
	}
	return time.Time{}
}

// AuthStatus runs `claude auth status --json` with env (the account's) in dir.
func AuthStatus(ctx context.Context, claude string, env []string, dir string) (Auth, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "auth", "status", "--json")
	cmd.Env, cmd.Dir, cmd.Stdin = env, dir, nil
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return Auth{}, fmt.Errorf("claude auth status failed: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	var st Auth
	if err := json.Unmarshal(out, &st); err != nil {
		return Auth{}, errors.New("claude auth status gave no JSON")
	}
	return st, nil
}

// SignInCheck passes when `claude auth status`, run with the job's environment, reports a claude.ai login: never
// an API key, and never another provider.
func SignInCheck(ctx context.Context, claude string, env []string, dir string) error {
	st, err := AuthStatus(ctx, claude, env, dir)
	if err != nil {
		return fmt.Errorf("sign-in check: %w", err)
	}
	switch {
	case !st.LoggedIn:
		return errors.New("sign-in check: this account isn't signed in: use Sign in beside it in the console's Accounts")
	case st.AuthMethod == "api_key":
		return errors.New("sign-in check: this account signs in with an API key, not a claude.ai login: no job runs on an API key")
	case st.AuthMethod != "claude.ai":
		return fmt.Errorf("sign-in check: this account signs in with %q: its config folder isn't signed in to claude.ai: "+
			"use Sign in beside it in the console's Accounts", st.AuthMethod)
	case st.APIProvider != "" && st.APIProvider != "firstParty":
		return fmt.Errorf("sign-in check: this account uses %q, not Anthropic's own service", st.APIProvider)
	}
	return nil
}

// Hooks is where a job's hooks report: the server's /hook/<job id>, with the job's own hook token. The server's
// POST /hook/{id} takes them; the token reaches the hook only through the variable HookTokenVar in the job's environment.
type Hooks struct {
	URL   string // http://127.0.0.1:<port>/hook/<job id>
	Token string
}

// HookTokenVar holds a job's hook token in its environment; the hooks' header reads it from there.
const HookTokenVar = "CODE_FACTORY_HOOK_TOKEN"

// Settings is the --settings JSON for a job: the Stop and Notification hooks, posting to the server, and the status
// line, which saves the account's usage (statusLine is a command line, run by a shell).
func Settings(h Hooks, statusLine string) string {
	return settings(map[string]any{
		"type": "http", "url": h.URL, "timeout": 10,
		"headers":        map[string]string{"Authorization": "Bearer $" + HookTokenVar},
		"allowedEnvVars": []string{HookTokenVar},
	}, statusLine)
}

// SpoolSettings is Settings for a job on a worker (ADR 0007): its hooks don't call back to the Mac. Each is the
// command line spool (run by a shell), which appends the hook's event to the job's spool file on the worker, for
// the Mac to follow.
func SpoolSettings(spool, statusLine string) string {
	return settings(map[string]any{"type": "command", "command": spool, "timeout": 10}, statusLine)
}

func settings(h map[string]any, statusLine string) string {
	hook := []map[string]any{h}
	s := map[string]any{
		"hooks": map[string]any{
			"Stop":         []map[string]any{{"hooks": hook}},
			"Notification": []map[string]any{{"matcher": "permission_prompt|idle_prompt|elicitation_dialog", "hooks": hook}},
		},
		"statusLine": map[string]any{"type": "command", "command": statusLine, "refreshInterval": 30},
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// Spec is everything a job's session is started with.
type Spec struct {
	Name string // the job's name: its window, and the name Claude gets unless ClaudeName is set
	// ClaudeName, when set, is the session's name in Claude (-n and Remote Control) in place of Name: a job on a
	// worker's is "<job> @ <alias>" (WorkerClaudeName).
	ClaudeName string
	Dir        string // its worktree
	SessionID  string
	// Resume: the session SessionID names exists already, and claude goes on with it instead of beginning one.
	Resume     bool
	Prompt     string   // the skill line, its first prompt; a resumed session's next one
	Claude     string   // the claude binary
	PluginDirs []string // code-factory's plugin, and on a worker the Mac's skills plugin
	Model      string   // the model it starts with (config.ModelFor): claude's alias, opus or sonnet
	Settings   string   // Settings' JSON
	Env        []string
	// HomeInstructions: the launcher adds ~/.claude/CLAUDE.md and ~/.claude/rules/*.md to the session's system prompt
	// (Launch.HomeInstructions). Argv itself is the same either way.
	HomeInstructions bool
}

// WorkerClaudeName is the name Claude gets for job's session on the worker alias, so the Claude app's session list
// tells it from a job on this Mac.
func WorkerClaudeName(job, alias string) string { return job + " @ " + alias }

// Argv is the claude command line for s. --remote-control always gets the name: it is optional, and would take the
// next argument as one. --permission-mode auto starts the session in Claude's auto mode whatever the account's settings
// set as permissions.defaultMode: bypassPermissions would let no permission prompt reach Needs you, and default would
// prompt on every routine command; auto runs those and turns down the risky ones (the session is told no; only after
// several turned down in a row, or many in the session, does auto mode pause and the session go back to prompting,
// and those prompts reach Needs you). Someone attached can still switch modes. --model
// overrides the model in the account's settings; /model in the session still switches it. "--" ends the flags before the prompt.
// A resumed session is named by --resume, in place of the --session-id that begins one.
func (s Spec) Argv() []string {
	name := s.Name
	if s.ClaudeName != "" {
		name = s.ClaudeName
	}
	session := "--session-id"
	if s.Resume {
		session = "--resume"
	}
	argv := []string{s.Claude, session, s.SessionID, "-n", name, "--remote-control", name,
		"--model", s.Model, "--permission-mode", "auto"}
	for _, p := range s.PluginDirs {
		argv = append(argv, "--plugin-dir", p)
	}
	return append(argv, "--settings", s.Settings, "--", s.Prompt)
}

// Launch is what the window's launcher (code-factory launch <file>) runs: the command line, its folder and its
// whole environment. It goes through a file, readable by the owner only and removed once read, rather than tmux's
// command line: tmux refuses long commands, and a window would otherwise get the tmux server's environment.
type Launch struct {
	Dir  string   `json:"dir"`
	Argv []string `json:"argv"`
	Env  []string `json:"env"`
	// OwnEnv: the launch is on a worker (ADR 0007), whose environment is its own, not the Mac's. The command
	// gets the launcher's environment less the forbidden variables (CleanEnv), with Env's variables set over it, each
	// value's $VARIABLES expanded there ($HOME/...).
	OwnEnv bool `json:"ownEnv,omitempty"`
	// Claude: the command is claude (a job's session, a blank Claude terminal or a triage terminal), not a shell. The
	// launcher adds BuiltInInstructions to its system prompt (appendInstructions).
	Claude bool `json:"claude,omitempty"`
	// HomeInstructions, with Claude: the command is a job's claude on a named account, which skips ~/.claude/CLAUDE.md and
	// ~/.claude/rules (CLAUDE_CONFIG_DIR is set). The launcher reads them under the command's HOME, on the machine
	// it runs on, and adds their text after the built-in instructions, in the same --append-system-prompt.
	HomeInstructions bool `json:"homeInstructions,omitempty"`
	// Nice, when not 0, is the CPU priority (nice value) the launcher takes just before it becomes the command, so that
	// everything the command starts inherits it and the tmux server doesn't: a job's on the Mac (jobNice).
	Nice int `json:"nice,omitempty"`
}

// Start opens s's tmux window on the Mac, which runs `self launch <file>` (self: this binary), and returns it. The
// session runs at a lower priority (jobNice).
func Start(ctx context.Context, t *tmux.Tmux, self, launchDir string, s Spec) (tmux.Window, error) {
	return Open(ctx, t, self, launchDir, s.SessionID, s.Name, true, "", Launch{Dir: s.Dir, Argv: s.Argv(), Env: s.Env,
		Claude: true, HomeInstructions: s.HomeInstructions, Nice: jobNice})
}

// Open opens a window named name in code-factory's tmux session that runs l through `self launch <file>`; the file
// is <launchDir>/<id>.json. Start uses it for a job's session, with keepDead: the window stays once the session
// exits, for the job watcher. A blank terminal uses it for its shell or claude, without: the window goes away when
// its command exits (tmux.NewWindow); its id, as terminal, marks the window as its own (tmux.TerminalOption).
func Open(ctx context.Context, t *tmux.Tmux, self, launchDir, id, name string, keepDead bool, terminal string, l Launch) (tmux.Window, error) {
	if err := os.MkdirAll(launchDir, 0o700); err != nil {
		return tmux.Window{}, err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return tmux.Window{}, err
	}
	file := filepath.Join(launchDir, id+".json")
	if err := os.WriteFile(file, b, 0o600); err != nil {
		return tmux.Window{}, err
	}
	w, err := t.NewWindow(ctx, TmuxSession, tmux.WindowName(name), l.Dir, keepDead, terminal, []string{self, "launch", file})
	if err != nil {
		_ = os.Remove(file)
	}
	return w, err
}

// RunLaunch is the launcher: it reads and removes the file, then becomes the command (exec), in its folder, with
// exactly its environment, plus a color terminal type when it has none (terminalEnv). Jobs and blank terminals all
// start here, so none of them can go without color.
func RunLaunch(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	_ = os.Remove(file)
	var l Launch
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	if len(l.Argv) == 0 {
		return errors.New("launch: no command")
	}
	if err := os.Chdir(l.Dir); err != nil {
		return err
	}
	env := l.Env
	if l.OwnEnv {
		env = ownEnv(os.Environ(), l.Env)
	}
	bin, err := LookPath(l.Argv[0], env)
	if err != nil {
		return err
	}
	argv := l.Argv
	if l.Claude || l.HomeInstructions { // a launch file from before Claude was added has only HomeInstructions
		text := BuiltInInstructions
		if l.HomeInstructions {
			if home := homeInstructions(envValue(env, "HOME"), launchErr); home != "" {
				text += "\n\n" + home
			}
		}
		argv = appendInstructions(argv, text)
	}
	if l.Nice != 0 {
		if err := lowerPriority(l.Nice); err != nil { // it runs all the same
			noteProblem(file, fmt.Sprintf("its session doesn't run at a lower priority: %v", err))
		}
	}
	return execve(bin, argv, terminalEnv(env))
}

// launchErr is where the launcher says what it left out: the window's own output, before claude takes it over.
var launchErr io.Writer = os.Stderr

// BuiltInInstructions is what every Claude session code-factory starts is told in its system prompt, on every machine
// and account. On a Mac, a search of the whole disk or home folder makes macOS ask the user, in Code Factory's name,
// for access to each personal folder it walks into. It is guidance: a session asked to look in one still can.
// Claude Code gives a subagent a system prompt of its own, without this text, so the session is told to pass it on.
// It shows in claude's command line, so it names no search command: a pkill -f for one would match every session.
const BuiltInInstructions = `Instructions from Code Factory, which started this session:

- When you search for files, search the repo or the specific folder you need. Don't search all of /, the whole home folder (~) or all of /Volumes, whatever command you use.
- Stay out of the Desktop, Documents, Downloads, Pictures, Music and Movies folders unless the task or the user calls for them.
- Subagents don't see these instructions: put both rules in the prompt of every subagent you start, and ask it to pass them on to its own.

On a Mac, a search that reaches those folders makes macOS ask the user for access to their personal files.`

// appendInstructions is argv with text in one --append-system-prompt, before the "--" that ends the flags, or at the
// end when there is none.
func appendInstructions(argv []string, text string) []string {
	at := slices.Index(argv, "--")
	if at < 0 {
		at = len(argv)
	}
	return slices.Concat(argv[:at:at], []string{"--append-system-prompt", text}, argv[at:])
}

// maxHomeInstructions keeps the appended text inside one argument's limit (Linux's is 128 KiB), with room to spare
// for BuiltInInstructions, which don't count towards it: a file that would go past it is left out, and said.
const maxHomeInstructions = 100 << 10

// homeInstructions is the text of home's .claude/CLAUDE.md, then each .claude/rules/*.md in name order. Their
// @imports aren't followed. A missing file is skipped quietly, one that can't be read is skipped and said on errw;
// "" with no text at all.
func homeInstructions(home string, errw io.Writer) string {
	if home == "" {
		return ""
	}
	claude := filepath.Join(home, ".claude")
	files := []string{filepath.Join(claude, "CLAUDE.md")}
	rules, err := os.ReadDir(filepath.Join(claude, "rules"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(errw, "code-factory: ~/.claude/rules left out: %v\n", err)
	}
	for _, e := range rules { // ReadDir sorts by name
		if strings.HasSuffix(e.Name(), ".md") && !e.IsDir() {
			files = append(files, filepath.Join(claude, "rules", e.Name()))
		}
	}
	var text strings.Builder
	for _, f := range files {
		name := "~/" + strings.TrimPrefix(f, home+"/")
		b, err := os.ReadFile(f)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			fmt.Fprintf(errw, "code-factory: %s left out: %v\n", name, err)
			continue
		}
		part := fmt.Sprintf("Contents of %s (the user's instructions, loaded by Code Factory):\n\n%s\n\n", name, strings.TrimSpace(string(b)))
		if text.Len()+len(part) > maxHomeInstructions {
			fmt.Fprintf(errw, "code-factory: %s left out: past %d KiB of instructions\n", name, maxHomeInstructions>>10)
			continue
		}
		text.WriteString(part)
	}
	return strings.TrimSpace(text.String())
}

// envValue is name's value in env, "" when it isn't there.
func envValue(env []string, name string) string {
	for _, kv := range slices.Backward(env) {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}

// ownEnv is a worker's launch environment: base (the worker's own) less the forbidden variables, with set's
// variables over it, their values expanded against base.
func ownEnv(base, set []string) []string {
	env := CleanEnv(base, "")
	lookup := map[string]string{}
	for _, kv := range base {
		k, v, _ := strings.Cut(kv, "=")
		lookup[k] = v
	}
	for _, kv := range set {
		k, v, _ := strings.Cut(kv, "=")
		v = os.Expand(v, func(name string) string { return lookup[name] })
		env = slices.DeleteFunc(env, func(e string) bool { return strings.HasPrefix(e, k+"=") })
		env = append(env, k+"="+v)
		lookup[k] = v
	}
	return env
}

// AppendSpool is the spool command a worker's job's hooks run (SpoolSettings): it appends the hook's JSON (in, as
// Claude Code passes it on stdin) to the spool file as one line, in one write, for the Mac to follow.
func AppendSpool(file string, in io.Reader) error {
	b, err := io.ReadAll(io.LimitReader(in, 16<<20))
	if err != nil {
		return err
	}
	var line bytes.Buffer
	if err := json.Compact(&line, b); err != nil {
		return fmt.Errorf("spool: the hook's input isn't JSON: %w", err)
	}
	line.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(line.Bytes()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// terminalEnv is env with TERM and COLORTERM filled in where they are missing or empty; set ones are kept as they
// are. The launch environment is code-factory's own, not the tmux pane's, and Code Factory.app opened from Finder
// gets neither from launchd, so claude and the shell would turn color off. TERM is xterm-256color rather than
// tmux-256color: tmux renders it just as well, and its terminfo entry is on every machine, where tmux-256color's is
// missing from older ncurses (programs then fail to start or fall back to no color).
func terminalEnv(env []string) []string {
	out := make([]string, 0, len(env)+2)
	have := map[string]bool{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if (k == "TERM" || k == "COLORTERM") && v == "" {
			continue
		}
		have[k] = true
		out = append(out, kv)
	}
	if !have["TERM"] {
		out = append(out, "TERM=xterm-256color")
	}
	if !have["COLORTERM"] {
		out = append(out, "COLORTERM=truecolor")
	}
	return out
}

// LookPath finds name on the PATH in env (the job's, not the tmux server's).
func LookPath(name string, env []string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	for _, kv := range env {
		if p, ok := strings.CutPrefix(kv, "PATH="); ok {
			for _, d := range filepath.SplitList(p) {
				f := filepath.Join(d, name)
				if st, err := os.Stat(f); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
					return f, nil
				}
			}
		}
	}
	return "", fmt.Errorf("launch: %s isn't on the job's PATH", name)
}

// NewSessionID is a random (version 4) UUID, as claude's --session-id wants.
func NewSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
