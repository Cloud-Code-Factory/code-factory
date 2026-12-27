package machine

// The Mac's gate and its opening of a window.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

// gate on the Mac: a job's account through the sign-in check, with the job's cleaned environment in the repo's
// folder; a blank terminal only its repo's folder, there.
func (m mac) gate(ctx context.Context, w What) (gated, error) {
	if w.Kind == Job {
		if err := sessions.SignInCheck(ctx, m.claude, sessions.CleanEnv(m.env, w.Account.ConfigDir), w.Repo.Folder); err != nil {
			return gated{}, refusal{kind: ErrSignInRefused, msg: err.Error()}
		}
		return gated{}, nil
	}
	if st, err := os.Stat(w.Repo.Folder); err != nil || !st.IsDir() {
		return gated{}, refusal{kind: ErrNotReady, msg: fmt.Sprintf("%s's folder %s is missing or isn't a folder", w.Repo.Name, w.Repo.Folder)}
	}
	return gated{}, nil
}

// starting on the Mac counts the start in Starts, as a capacity test there waits for none to be under way.
func (m mac) starting() (func(), bool) { return m.starts.add("") }

// open on the Mac: the window's environment is code-factory's own, cleaned, with the account's config folder; a
// job's hooks post to the hook listener with its token, which only its environment carries.
func (m mac) open(ctx context.Context, s *Start, o Opening) (Opened, error) {
	tm := m.tm
	if tm == nil {
		tm = &tmux.Tmux{Bin: "tmux"}
	}
	launch := filepath.Join(m.dir, "launch")
	acct := s.what.Account
	env := sessions.CleanEnv(m.env, acct.ConfigDir)
	if s.what.Kind != Job {
		plugin, plugins := "", []string(nil)
		if o.Plugin {
			plugin, plugins = m.plugin, []string{m.plugin}
		}
		argv := terminalArgv(m.claude, []string{loginShell(env)}, s.what.Kind, o.Name, s.what.Model, plugins, o.Prompt)
		w, err := sessions.Open(ctx, tm, m.self, launch, "term-"+o.Terminal, o.Name, false, o.Terminal,
			sessions.Launch{Dir: o.Dir, Argv: argv, Env: env, Claude: s.what.Kind != Shell})
		return Opened{Window: w, PluginDir: plugin}, err
	}
	statusLine := quote(m.self) + " statusline " + quote(accounts.UsageFile(m.dir, acct.Name))
	if own := accounts.OwnStatusLine(acct.ConfigDir, m.home); own != "" {
		statusLine += " " + quote(own)
	}
	spec := sessions.Spec{
		Name: o.Name, Dir: o.Dir, SessionID: o.SessionID, Claude: m.claude, PluginDirs: []string{m.plugin}, Prompt: o.Prompt,
		Model:    s.what.Model,
		Settings: sessions.Settings(sessions.Hooks{URL: m.hookBase + "/hook/" + o.JobID, Token: o.HookToken}, statusLine),
		Env:      append(env, sessions.HookTokenVar+"="+o.HookToken),
		// This Mac's ~/.claude/CLAUDE.md and rules, which the account's CLAUDE_CONFIG_DIR skips.
		HomeInstructions: acct.LoadHomeClaudeMd,
	}
	w, err := sessions.Start(ctx, tm, m.self, launch, spec)
	return Opened{Window: w, PluginDir: m.plugin}, err
}
