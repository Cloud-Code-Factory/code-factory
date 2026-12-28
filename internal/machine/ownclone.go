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
	"strings"
	"sync"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// CloneBlocked is a repo's own clone that can't be at its place, Path, as something else is there: Why follows the path.
// What is there is left as it is.
type CloneBlocked struct{ Repo, Path, Why string }

func (e CloneBlocked) Error() string {
	return fmt.Sprintf("Code Factory's clone of %s goes in %s, which %s: move that away, or set the repo's folder in the config file", e.Repo, e.Path, e.Why)
}

// cloning has a lock (a channel holding one) for each clone's place, so that starts at once in one repo make one clone,
// and none clears up what another is making.
var cloning sync.Map

// ownClone has repo's own clone be at folder: a checkout of the repo already there is used as it is, and otherwise it is
// cloned beside folder and moved there once complete, so a clone that failed or was cut off never looks finished.
// Refused: a clone that fails (CloneFailed), and anything else at folder (CloneBlocked).
func (m mac) ownClone(ctx context.Context, repo, folder string) error {
	if !filepath.IsAbs(folder) {
		return fmt.Errorf("no home folder for Code Factory's clone of %s", repo)
	}
	l, _ := cloning.LoadOrStore(folder, make(chan struct{}, 1))
	lock := l.(chan struct{})
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return fmt.Errorf("waiting for another start's clone of %s: %w", repo, ctx.Err())
	}

	if there, err := cloneThere(repo, folder); there || err != nil {
		return err
	}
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
	if err := cloneOverHTTPS(ctx, repo, made); err != nil {
		slog.Warn("a clone on the Mac failed", "repo", repo, "error", err)
		if ctx.Err() != nil {
			return fmt.Errorf("the clone of %s was stopped: %w", repo, ctx.Err())
		}
		return CloneFailed{Machine: m.name(), Said: err.Error()}
	}
	if there, err := cloneThere(repo, folder); there || err != nil { // put there meanwhile
		return err
	}
	if err := os.Rename(made, folder); err != nil {
		return fmt.Errorf("moving Code Factory's clone of %s to its place: %w", repo, err)
	}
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
// address rather than the name, as it clones a name by its git_protocol, which may be ssh.
func cloneOverHTTPS(ctx context.Context, repo, to string) error {
	url := "https://github.com/" + repo
	cmd := exec.CommandContext(ctx, "gh", "repo", "clone", url, to, "--", "-q",
		"-c", "credential.https://github.com.helper=",
		"-c", "credential.https://github.com.helper=!gh auth git-credential",
		"-c", "url."+url+".insteadOf="+url,
		"-c", "url."+url+".pushInsteadOf="+url)
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said
	if err := unasked(ctx, cmd); err != nil {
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
	return nil
}
