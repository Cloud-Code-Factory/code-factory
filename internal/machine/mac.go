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
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
)

// gate on the Mac, once a repo's own clone is there (ownClone), as what follows works in it: a job's account through the sign-in check, with the job's cleaned environment in the repo's
// folder; a blank terminal only its repo's folder, there.
func (m mac) gate(ctx context.Context, w What) (gated, error) {
	folder := w.Repo.MacFolder(m.home)
	if w.Repo.OwnClone() {
		if err := m.ownClone(ctx, w.Repo.Name, folder); err != nil {
			return gated{}, err
		}
	}
	if w.Kind == Job {
		if err := sessions.SignInCheck(ctx, m.claude, sessions.CleanEnv(m.env, w.Account.ConfigDir), folder); err != nil {
			return gated{}, refusal{kind: ErrSignInRefused, msg: err.Error()}
		}
		return gated{}, nil
	}
	if st, err := os.Stat(folder); err != nil || !st.IsDir() {
		return gated{}, refusal{kind: ErrNotReady, msg: fmt.Sprintf("%s's folder %s is missing or isn't a folder", w.Repo.Name, folder)}
	}
	return gated{}, nil
}

func (m mac) starting(kind uses.Kind) (func(), error) { return m.uses.Begin("", kind) }

// LaunchDir is where the launch files of the Mac's windows go, in dir, code-factory's folder.
func LaunchDir(dir string) string { return filepath.Join(dir, "launch") }

// open on the Mac: the window's environment is code-factory's own, cleaned, with the account's config folder; a
// job's hooks post to the hook listener with its token, which only its environment carries. A Claude session's has its
// Nodes too (withNode).
func (m mac) open(ctx context.Context, s *Start, o Opening) (Opened, error) {
	tm := m.tm
	if tm == nil {
		tm = &tmux.Tmux{Bin: "tmux"}
	}
	launch := LaunchDir(m.dir)
	acct := s.what.Account
	env := sessions.CleanEnv(m.env, acct.ConfigDir)
	claude, notice := m.claude, ""
	if s.what.Kind != Shell {
		env, claude, notice = m.withNode(ctx, env, s.what.Kind, o.Dir)
	}
	if s.what.Kind != Job {
		plugin, plugins := "", []string(nil)
		if o.Plugin {
			plugin, plugins = m.plugin, []string{m.plugin}
		}
		argv := terminalArgv(claude, []string{loginShell(env)}, s.what.Kind, o.Name, s.what.Model, plugins, o.Prompt)
		w, err := sessions.Open(ctx, tm, m.self, launch, "term-"+o.Terminal, o.Name, false, o.Terminal,
			sessions.Launch{Dir: o.Dir, Argv: argv, Env: env, Claude: s.what.Kind != Shell})
		return Opened{Window: w, PluginDir: plugin}, err
	}
	statusLine := quote(m.self) + " statusline " + quote(accounts.UsageFile(m.dir, acct.Name))
	if own := accounts.OwnStatusLine(acct.ConfigDir, m.home); own != "" {
		statusLine += " " + quote(own)
	}
	spec := sessions.Spec{
		Name: o.Name, Dir: o.Dir, SessionID: o.SessionID, Resume: o.Resume, Claude: claude, PluginDirs: []string{m.plugin}, Prompt: o.Prompt,
		Model:    s.what.Model,
		Settings: sessions.Settings(sessions.Hooks{URL: m.hookBase + "/hook/" + o.JobID, Token: o.HookToken}, statusLine),
		Env:      append(env, sessions.HookTokenVar+"="+o.HookToken),
		// This Mac's ~/.claude/CLAUDE.md and rules, which the account's CLAUDE_CONFIG_DIR skips.
		HomeInstructions: acct.LoadHomeClaudeMd,
	}
	w, err := sessions.Start(ctx, tm, m.self, launch, spec)
	return Opened{Window: w, PluginDir: m.plugin, Notice: notice}, err
}
