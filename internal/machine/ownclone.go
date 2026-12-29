package machine

// A repo's own clone on the Mac: the one Code Factory makes and looks after for a repo whose folder the config leaves
// out (config.Repo.OwnClone), at ~/code-factory/<owner>/<repo>, as on a worker. The Mac's gate makes it, so the first
// start there does, and nothing else.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// CloneBlocked is a repo's own clone that can't be at its place, Path, as something else is there: Why follows the path.
// What is there is left as it is.
type CloneBlocked struct{ Repo, Path, Why string }

func (e CloneBlocked) Error() string {
	return fmt.Sprintf("Code Factory's clone of %s goes in %s, which %s: move that away, or set the repo's folder in the config file", e.Repo, e.Path, e.Why)
}

// errCloneStopped is a start that was stopped while its repo's own clone was made on the Mac.
var errCloneStopped = errors.New("stopped while its repo was being cloned")

// defaultCloneLimit is how long a clone on the Mac may take, so that a stuck one ends: a big repo over a slow line takes
// many times the fetch's limit.
const defaultCloneLimit = time.Hour

// clone is a repo's own clone being looked for and made, for every start that waits for it.
type clone struct {
	starts int                // how many wait for it; none: it is being stopped, or is over
	making bool               // it wasn't there: gh is cloning it
	stop   context.CancelFunc // ends it
	over   chan struct{}      // closed once it has ended, err then set
	err    error
}

// clones are those under way, by their place, so that starts at once in one repo make one clone and none clears up what
// another is making. The lock guards every clone's starts and making too.
var clones = struct {
	sync.Mutex
	under map[string]*clone
}{under: map[string]*clone{}}

// Cloning says whether a start is making the clone at folder now.
func Cloning(folder string) bool {
	clones.Lock()
	defer clones.Unlock()
	c := clones.under[folder]
	return c != nil && c.making
}

// ownClone has repo's own clone be at folder (makeClone), with the other starts that ask for it meanwhile: they share its
// failure too. The clone is no one start's: ctx's end stops the wait (errCloneStopped), and the clone once no start waits
// for it, when what it made is gone before ownClone returns.
func (m mac) ownClone(ctx context.Context, repo, folder string) error {
	if !filepath.IsAbs(folder) {
		return fmt.Errorf("no home folder for Code Factory's clone of %s", repo)
	}
	stopped := fmt.Errorf("%w (%s)", errCloneStopped, repo)
	for {
		if ctx.Err() != nil {
			return stopped
		}
		clones.Lock()
		c := clones.under[folder]
		if c != nil && c.starts == 0 { // being stopped: this start makes its own after it
			clones.Unlock()
			select {
			case <-c.over:
			case <-ctx.Done():
			}
			continue
		}
		if c == nil {
			c = &clone{over: make(chan struct{})}
			var on context.Context
			on, c.stop = context.WithCancel(context.WithoutCancel(ctx))
			clones.under[folder] = c
			go func() {
				err := m.makeClone(on, repo, folder, func() {
					clones.Lock()
					defer clones.Unlock()
					c.making = true
				})
				c.stop()
				clones.Lock()
				defer clones.Unlock()
				delete(clones.under, folder)
				c.err = err
				close(c.over)
			}()
		}
		c.starts++
		clones.Unlock()

		select {
		case <-c.over:
			return c.err
		case <-ctx.Done():
		}
		clones.Lock()
		c.starts--
		last := c.starts == 0
		clones.Unlock()
		if last {
			c.stop()
			<-c.over
		}
		return stopped
	}
}

// makeClone has repo's own clone be at folder: a checkout of the repo already there is used as it is, and otherwise
// making is called, and it is cloned beside folder and moved there once complete, so a clone that failed or was cut off
// never looks finished.
// Refused: a clone that fails or reaches its time limit (CloneFailed), and anything else at folder (CloneBlocked).
func (m mac) makeClone(ctx context.Context, repo, folder string, making func()) error {
	if there, err := cloneThere(repo, folder); there || err != nil {
		return err
	}
	making()
	owner, name := filepath.Split(folder)
	clearCutOff(owner, name)
	if err := os.MkdirAll(owner, 0o755); err != nil {
		return fmt.Errorf("making the folder for Code Factory's clone of %s: %w", repo, err)
	}
	tmp, err := os.MkdirTemp(owner, cloningPrefix(name))
	if err != nil {
		return fmt.Errorf("making the folder for Code Factory's clone of %s: %w", repo, err)
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			slog.Warn("what a clone left wasn't removed", "folder", tmp, "error", err)
		}
	}()
	made := filepath.Join(tmp, name)
	slog.Info("cloning a repo on the Mac", "repo", repo, "folder", folder)
	limit := m.cloneLimit
	if limit == 0 {
		limit = defaultCloneLimit
	}
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := cloneOverHTTPS(limited, repo, made); err != nil {
		if ctx.Err() != nil {
			slog.Info("a clone on the Mac was stopped", "repo", repo)
			return errCloneStopped
		}
		if limited.Err() != nil {
			err = fmt.Errorf("it reached its time limit of %v minutes and was stopped", limit.Minutes())
		}
		slog.Warn("a clone on the Mac failed", "repo", repo, "error", err)
		return CloneFailed{Machine: m.name(), Said: err.Error()}
	}
	if there, err := cloneThere(repo, folder); there || err != nil { // put there meanwhile
		return err
	}
	if err := os.Rename(made, folder); err != nil {
		return fmt.Errorf("moving Code Factory's clone of %s to its place: %w", repo, err)
	}
	// Again, as a gh that outlived a crash may have been writing the first time, and no later start clones here.
	clearCutOff(owner, name)
	return nil
}

// cloneThere says whether a checkout of repo is at folder; false when nothing is, and CloneBlocked for anything else.
func cloneThere(repo, folder string) (bool, error) {
	blocked := func(why string) (bool, error) { return false, CloneBlocked{Repo: repo, Path: folder, Why: why} }
	if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return blocked("can't be read (" + err.Error() + ")")
	}
	at, err := os.Stat(folder)
	if err != nil || !at.IsDir() {
		return blocked("isn't a folder")
	}
	top, name, err := config.Checkout(folder)
	if top == "" {
		return blocked("isn't a git checkout")
	}
	if above, serr := os.Stat(top); serr != nil || !os.SameFile(at, above) {
		return blocked("is a folder inside another checkout, " + top)
	}
	if err != nil {
		return blocked("is a checkout with no GitHub remote")
	}
	if !strings.EqualFold(name, repo) {
		return blocked("is a checkout of " + name)
	}
	return true, nil
}

// cloningPrefix is how the name of the folder a clone of the repo name is made in starts. GitHub allows no + in a repo's
// name, so no repo's clone is called so.
func cloningPrefix(name string) string { return "." + name + "+cloning-" }

// clearCutOff removes what clones of the repo name that were cut off left in the folder owner.
func clearCutOff(owner, name string) {
	es, _ := os.ReadDir(owner)
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), cloningPrefix(name)) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(owner, e.Name())); err != nil {
			slog.Warn("what a cut-off clone left wasn't removed", "folder", filepath.Join(owner, e.Name()), "error", err)
		}
	}
}

// cloneOverHTTPS clones repo into the folder to with gh. Its error is the last of what gh and git said.
//
// The clone's own git config (git clone's -c) has it reach GitHub over HTTPS with gh's sign-in, whatever the operator's
// global one says, which stays as it is: gh is its only credential helper there, and its address is written as itself,
// since the longest url.<base>.insteadOf that matches wins and a global one may send all of GitHub over SSH. gh gets the
// address rather than the name, as it clones a name by its git_protocol, which may be ssh. A fork's parent it fetches by
// that protocol all the same, so GitHub's SSH addresses are written as HTTPS ones there. A parent that can't be fetched
// even so, as a global insteadOf sends it over SSH or the sign-in can't see it, is no failure: nothing here uses it.
func cloneOverHTTPS(ctx context.Context, repo, to string) error {
	url := "https://github.com/" + repo
	cmd := exec.CommandContext(ctx, "gh", "repo", "clone", url, to, "--", "-q",
		"-c", "credential.https://github.com.helper=",
		"-c", "credential.https://github.com.helper=!gh auth git-credential",
		"-c", "url."+url+".insteadOf="+url,
		"-c", "url."+url+".pushInsteadOf="+url,
		"-c", "url.https://github.com/.insteadOf=git@github.com:")
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said
	if err := unasked(ctx, cmd); err != nil && (ctx.Err() != nil || !parentAdded(ctx, to)) {
		if strings.TrimSpace(said.String()) == "" {
			return err
		}
		return errors.New(lastLines(urlUser.ReplaceAllString(said.String(), "://")))
	}
	// gh gives origin the name GitHub has now. By the config's, the settings above and the next start's look at whose
	// clone it is hold for a repo that was renamed too: GitHub sends the old name on.
	if out, err := exec.CommandContext(ctx, "git", "-C", to, "remote", "set-url", "origin", url+".git").CombinedOutput(); err != nil {
		return fmt.Errorf("git remote set-url: %w %s", err, strings.TrimSpace(string(out)))
	}
	return onlyOrigin(ctx, to)
}

// onlyOrigin has gh, run in the new clone at folder, work on origin's repo. Of a fork, gh repo clone adds the parent as a
// remote and makes it the one gh reads issues from and opens pull requests in. (gh's --no-upstream is too new to count on.)
func onlyOrigin(ctx context.Context, folder string) error {
	run := func(args ...string) error {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", folder}, args...)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	remotes, err := ownRemotes(ctx, folder)
	if err != nil {
		return err
	}
	for _, r := range remotes {
		if r != "origin" {
			if err := run("remote", "remove", r); err != nil {
				return err
			}
		}
	}
	return run("config", "remote.origin.gh-resolved", "base")
}

// parentAdded says whether gh repo clone, which failed, got as far as adding a fork's parent as a remote of the clone at
// folder: it does so only once the clone itself is complete.
func parentAdded(ctx context.Context, folder string) bool {
	remotes, err := ownRemotes(ctx, folder)
	return err == nil && slices.Contains(remotes, "origin") && len(remotes) > 1
}

// ownRemotes are the remotes in the own config of the checkout at folder. git remote lists those the operator's global
// config has settings for too, which can't be removed from the checkout.
func ownRemotes(ctx context.Context, folder string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "git", "--git-dir", filepath.Join(folder, ".git"), "config", "--local", "--name-only", "--get-regexp", `^remote\..*\.url$`).Output()
	if err != nil {
		return nil, fmt.Errorf("reading the clone's remotes: %w", err)
	}
	var names []string
	for _, key := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		names = append(names, strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url"))
	}
	return names, nil
}
