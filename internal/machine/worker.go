package machine

// A worker's gate and its opening of a window (ADR 0007): the readiness check, then code-factory's binary (built for
// the worker's OS and CPU) and its plugin copied to ~/.code-factory there, each once per version, and the window
// opened in code-factory's tmux session there through the copied binary's launcher.

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workerbin"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// needs is the kind as a worker's readiness asks what the start needs of it (workers.Readiness.HoldsBack).
func (k Kind) needs() workers.Starting {
	switch k {
	case Shell:
		return workers.StartsShell
	case Claude:
		return workers.StartsClaude
	}
	return workers.StartsJob
}

// gate on a worker: its readiness check, for a job's account and its repo's tools a worker needs, for a blank
// Claude terminal's account, and for a shell with no account, whatever other repos' accounts lack there. It notes
// whether the worker answered.
func (w worker) gate(ctx context.Context, wh What) (gated, error) {
	if w.ssh == nil {
		return gated{}, errNoWorkers
	}
	var accts []workers.Account
	if wh.Kind != Shell {
		acct := workers.AccountFor(wh.Account, w.macHome)
		if wh.Kind == Job {
			acct.Repos = []string{wh.Repo.Name} // which the GitHub sign-in must be able to push to
		}
		accts = []workers.Account{acct}
	}
	var needs []workers.RepoTools
	if wh.Kind == Job && len(wh.Repo.WorkerTools) > 0 {
		needs = append(needs, workers.RepoTools{Repo: wh.Repo.Name, Tools: wh.Repo.WorkerTools})
	}
	r := w.ssh.Check(ctx, w.alias, accts, needs...)
	if r.Status == workers.Unreachable {
		w.reach.Note(w.alias, workers.UnreachableError{Msg: r.Error})
		return gated{}, refusal{kind: ErrUnreachable, msg: r.Error}
	}
	w.reach.Note(w.alias, nil)
	if missing := r.MachineMissing(); len(missing) > 0 {
		return gated{}, refusedBy(ErrNotReady, "worker "+w.alias, workers.It(fmt.Sprintf("isn't ready: it needs %s", strings.Join(missing, ", "))))
	}
	if why := r.HoldsBack(wh.Repo, wh.Kind.needs()); why != "" {
		return gated{}, refusedBy(ErrNotReady, "worker "+w.alias, workers.It(fmt.Sprintf("isn't ready for %s: %s", wh.Repo.Name, why)))
	}
	if r.Status != workers.Ready {
		return gated{}, refusedBy(ErrNotReady, "worker "+w.alias, workers.It(fmt.Sprintf("isn't ready: it needs %s", strings.Join(r.Missing, ", "))))
	}
	if !strings.HasPrefix(r.Home, "/") {
		return gated{}, fmt.Errorf("worker %s has no home folder (HOME is %q)", w.alias, r.Home)
	}
	g := gated{ready: r, home: r.Home}
	if wh.Kind != Shell {
		var err error
		if g.skills, err = w.skillsFor(ctx, wh, r.Home); err != nil {
			return gated{}, err
		}
	}
	return g, nil
}

func (w worker) starting(kind uses.Kind) (func(), error) { return w.uses.Begin(w.alias, kind) }

// tmuxServer is code-factory's tmux server on the worker, reached over its shared connection.
func (w worker) tmuxServer() *tmux.Tmux {
	ssh, alias := w.ssh, w.alias
	return &tmux.Tmux{Bin: "tmux", Socket: w.socket, Host: alias, Over: func(ctx context.Context, script string, tty bool) *exec.Cmd {
		return ssh.Cmd(ctx, alias, script, tty)
	}}
}

// terminalShell is a shell blank terminal's command on a worker: its login shell there, $SHELL run with -l, so it
// reads the worker's profile as a login over ssh would.
var terminalShell = []string{"/bin/sh", "-c", `exec "${SHELL:-/bin/sh}" -l`}

// open on a worker: code-factory copied over, then the launch file written and the window opened through the copied
// binary's launcher. The window's environment is the worker's own, cleaned by the launcher, with the account's
// config folder there. A job's session gets hooks that append to its spool there, the account's own status line
// (ownStatusLine), and the name "<job> @ <alias>"; once its window has opened on a Fly Sprite, the Sprite's
// keep-awake hold is taken.
func (w worker) open(ctx context.Context, s *Start, o Opening) (Opened, error) {
	acct, job := s.what.Account, s.what.Kind == Job
	home := s.gated.home
	cf := path.Join(home, ".code-factory")
	configDir := workers.AccountFor(acct, w.macHome).Dir
	settingsFile := ""
	if job {
		settingsFile = path.Join(accountFolder(configDir, home), "settings.json")
	}
	there, err := w.copyOver(ctx, cf, s.gated.ready, s.gated.skills, settingsFile)
	if err != nil {
		return Opened{}, err
	}
	bin, plugin := there.bin, there.plugin
	l := sessions.Launch{Dir: o.Dir, OwnEnv: true, Claude: s.what.Kind != Shell}
	switch {
	case strings.HasPrefix(configDir, "~/"):
		l.Env = []string{"CLAUDE_CONFIG_DIR=$HOME/" + strings.TrimPrefix(configDir, "~/")}
	case configDir != "":
		l.Env = []string{"CLAUDE_CONFIG_DIR=" + configDir}
	}
	l.Env = append(l.Env, s.grantEnv...) // a job's or blank terminal's GitHub access on a cloud worker
	var got Opened
	id, keepDead, terminal := "term-"+o.Terminal, false, o.Terminal
	if job {
		got.PluginDir, got.Spool = plugin, path.Join(cf, "spool", o.JobID+".jsonl")
		statusLine := quote(bin) + " statusline " + quote(accounts.UsageFile(cf, acct.Name))
		if own := w.ownStatusLine(ctx, cf, acct, there.settings); own != "" {
			statusLine += " " + quote(own)
		}
		spec := sessions.Spec{
			Name: o.Name, ClaudeName: sessions.WorkerClaudeName(o.Name, w.alias), Dir: o.Dir, SessionID: o.SessionID,
			Claude: "claude", PluginDirs: there.plugins(true), Prompt: o.Prompt, Model: s.what.Model,
			Settings: sessions.SpoolSettings(quote(bin)+" spool "+quote(got.Spool), statusLine),
		}
		// HomeInstructions: the worker's own ~/.claude/CLAUDE.md and rules, read there as the job launches.
		l.Argv, l.HomeInstructions = spec.Argv(), acct.LoadHomeClaudeMdOnWorkers
		id, keepDead, terminal = o.SessionID, true, ""
	} else {
		if o.Plugin {
			got.PluginDir = plugin
		}
		l.Argv = terminalArgv("claude", terminalShell, s.what.Kind, o.Name, s.what.Model, there.plugins(o.Plugin), o.Prompt)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return got, err
	}
	file := path.Join(cf, "launch", id+".json")
	if _, err := w.run(ctx, fmt.Sprintf("umask 077; mkdir -p %s && cat > %s", quote(path.Dir(file)), quote(file)), bytes.NewReader(b)); err != nil {
		return got, fmt.Errorf("writing the launch file: %w", err)
	}
	// tmux runs the window's command with no shell: sh puts the usual places of claude and its tools on its PATH,
	// whatever the worker's tmux server was started with.
	argv := []string{"/bin/sh", "-c", fmt.Sprintf(`PATH="%s:$PATH"; export PATH; exec %s launch %s`, w.ssh.SearchPath(), quote(bin), quote(file))}
	win, err := w.tmuxServer().NewWindow(ctx, sessions.TmuxSession, tmux.WindowName(o.Name), o.Dir, keepDead, terminal, argv)
	if err != nil {
		// No launch file is left there: a prompt and its settings don't sit in a file nobody reads.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endLimit)
		defer cancel()
		if _, rerr := w.run(rctx, "rm -f "+quote(file), nil); rerr != nil {
			slog.Warn("a launch file left on a worker", "worker", w.alias, "file", file, "error", rerr)
		}
		if workers.IsUnreachable(err) || errors.Is(err, context.DeadlineExceeded) {
			w.reach.Note(w.alias, workers.UnreachableError{Msg: err.Error()})
			return got, fmt.Errorf("worker %s %w: %w", w.alias, ErrUnreachable, err)
		}
		return got, err
	}
	got.Window = win
	if job && s.gated.ready.Sprite {
		// A Fly Sprite holds itself awake while it has jobs. Without the hold the job still runs, and pauses
		// only while the Mac sleeps past the Sprite's idle timeout, so a failure is logged, not the job's.
		// It runs beside the start, so a slow fly (minting a token) doesn't hold the job up.
		ssh, alias, socket := w.ssh, w.alias, w.socket
		go func() {
			hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			if herr := ssh.HoldAwake(hctx, alias, socket); herr != nil {
				slog.Warn("a Fly Sprite's keep-awake hold: its jobs pause while the Mac sleeps", "worker", alias, "error", herr)
			}
		}()
	}
	return got, nil
}

// copied is what copyOver put, or found, on the worker: the paths there of code-factory's binary, its plugin and the
// Mac's skills plugin ("" none), and the settings file it read.
type copied struct {
	bin, plugin, skills string
	settings            []byte
}

// plugins are the plugin folders a session loads: code-factory's own, when own, and the skills plugin, when there is one.
func (c copied) plugins(own bool) []string {
	var out []string
	if own {
		out = append(out, c.plugin)
	}
	if c.skills != "" {
		out = append(out, c.skills)
	}
	return out
}

// copyOver copies code-factory's binary for the worker's OS and CPU, and its plugin, to cf on the worker, each under
// a folder named for its content, so one already there (this version's) isn't copied again, and returns their paths
// there. The Mac's skills plugin (nil: none) is copied the same way, to a folder beside the plugin's. The round trip that
// looks for them also reads settingsFile there, when one is named ("": none).
func (w worker) copyOver(ctx context.Context, cf string, r workers.Readiness, skills *skillsCopy, settingsFile string) (copied, error) {
	find := w.bin
	if find == nil {
		find = workerbin.Path
	}
	local, err := find(r.OS, r.Arch)
	if err != nil {
		return copied{}, fmt.Errorf("code-factory for worker %s: %w", w.alias, err)
	}
	binKey, err := fileHash(local)
	if err != nil {
		return copied{}, err
	}
	pluginKey, err := treeHash(w.plugin)
	if err != nil {
		return copied{}, fmt.Errorf("the plugin: %w", err)
	}
	c := copied{bin: path.Join(cf, "bin", binKey, "code-factory"), plugin: path.Join(cf, "plugin", pluginKey)}
	script := fmt.Sprintf(`[ -x %s ] || echo bin; [ -e %s/.complete ] || echo plugin; `, quote(c.bin), quote(c.plugin))
	if skills != nil {
		c.skills = path.Join(cf, accounts.SkillsPlugin, skills.key)
		script += fmt.Sprintf(`[ -e %s/.complete ] || echo skills; `, quote(c.skills))
	}
	if settingsFile != "" {
		script += fmt.Sprintf(`echo settings; cat %s 2>/dev/null; `, quote(settingsFile))
	}
	out, err := w.run(ctx, script+"exit 0", nil)
	if err != nil {
		return copied{}, err
	}
	head, rest, found := strings.Cut(string(out), "settings\n")
	if found {
		c.settings = []byte(rest)
	}
	for _, n := range strings.Fields(head) {
		switch n {
		case "bin":
			f, err := os.Open(local)
			if err != nil {
				return copied{}, err
			}
			_, err = w.run(ctx, fmt.Sprintf(`b=%s; mkdir -p "$(dirname "$b")" && cat > "$b.$$" && chmod 755 "$b.$$" && mv -f "$b.$$" "$b"`, quote(c.bin)), f)
			f.Close()
			if err != nil {
				return copied{}, fmt.Errorf("copying code-factory over: %w", err)
			}
		case "plugin":
			if err := w.copyFolder(ctx, c.plugin, func(to io.Writer) error { return writeTar(to, w.plugin) }); err != nil {
				return copied{}, fmt.Errorf("copying the plugin over: %w", err)
			}
		case "skills":
			if err := w.copyFolder(ctx, c.skills, skills.writeTar); err != nil {
				return copied{}, fmt.Errorf("copying the %s plugin over: %w", accounts.SkillsPlugin, err)
			}
		}
	}
	return c, nil
}

// copyFolder unpacks the tar archive write writes into the folder p on the worker, whole or not at all, and leaves one
// already there as it is.
func (w worker) copyFolder(ctx context.Context, p string, write func(io.Writer) error) error {
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() { pw.CloseWithError(write(pw)) }()
	_, err := w.run(ctx, fmt.Sprintf(`p=%s; t="$p.tmp.$$"; rm -rf "$t"; mkdir -p "$t" && tar -xf - -C "$t" && touch "$t/.complete" && `+
		`if [ -e "$p" ]; then rm -rf "$t"; else mv "$t" "$p"; fi`, quote(p)), pr)
	return err
}

// fileHash is the first 16 hex digits of the file's SHA-256.
func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// treeHash is fileHash for a folder: every file's path, mode and content.
func treeHash(dir string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%o\x00", filepath.ToSlash(rel), info.Mode().Perm())
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(h, f)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// writeTar writes dir's files and folders to w as a tar archive.
func writeTar(w io.Writer, dir string) error {
	tw := tar.NewWriter(w)
	if err := tw.AddFS(os.DirFS(dir)); err != nil {
		return err
	}
	return tw.Close()
}
