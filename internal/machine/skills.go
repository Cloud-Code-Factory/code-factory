package machine

// The Mac's mattpocock-skills plugin on a worker: a Claude session there loads the one installed on the Mac for its
// account, copied to code-factory's own folder on the worker (copyOver). On the Mac the account's own is there already.

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// skillsCopy is what of the plugin goes to a worker, read whole, so what is sent is what key names even when the plugin
// is updated meanwhile.
type skillsCopy struct {
	key   string // the first 16 hex digits of the SHA-256 of every file's path, mode and content
	files []skillsFile
}

type skillsFile struct {
	name string // slash-separated, under the plugin's folder
	mode fs.FileMode
	data []byte
}

// errNoSkills is an account without the plugin on the Mac.
var errNoSkills = errors.New("not installed")

// macSkills reads the plugin installed on the Mac for acct, from the first of its folders that can be read; errNoSkills
// when the account hasn't got it.
func (w worker) macSkills(acct config.Account) (*skillsCopy, error) {
	installed, folders := accounts.InstalledSkills(acct.ConfigDir, w.macHome)
	if !installed {
		return nil, errNoSkills
	}
	err := errors.New("its install names no folder")
	for _, dir := range folders {
		var c *skillsCopy
		if c, err = readSkills(dir); err == nil {
			return c, nil
		}
	}
	return nil, err
}

// readSkills reads what the plugin in dir needs to run: its manifest folder, its skills and its license. The rest of an
// installed folder is left out: its node_modules is most of its size, and claude writes to its .in_use as sessions run.
// A link is read as the file it names inside dir. One that names anything else, a folder inside dir too, is skipped, and
// the log says so.
func readSkills(dir string) (*skillsCopy, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fsys := root.FS()
	if _, err := fs.Stat(fsys, ".claude-plugin/plugin.json"); err != nil {
		return nil, err
	}
	tops := []string{".claude-plugin", "skills"}
	licenses, err := fs.Glob(fsys, "LICENSE*")
	if err != nil {
		return nil, err
	}
	for _, l := range licenses {
		// WalkDir gives a link it starts at no entry to skip it by, only the error.
		if _, err := fs.Stat(fsys, l); err == nil {
			tops = append(tops, l)
		}
	}
	c, h := &skillsCopy{}, sha256.New()
	for _, top := range tops {
		err := fs.WalkDir(fsys, top, func(p string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".in_use"):
				return fs.SkipDir
			case d.IsDir():
				return nil
			}
			info, err := fs.Stat(fsys, p)
			if d.Type()&fs.ModeSymlink != 0 && (err != nil || !info.Mode().IsRegular()) {
				slog.Warn("a link in the "+accounts.SkillsPlugin+" plugin names no file inside it: workers go without it", "plugin", dir, "link", p)
				return nil
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			data, err := fs.ReadFile(fsys, p)
			if err != nil {
				return err
			}
			f := skillsFile{name: p, mode: info.Mode().Perm(), data: data}
			fmt.Fprintf(h, "%s\x00%o\x00%d\x00", f.name, f.mode, len(f.data))
			h.Write(f.data)
			c.files = append(c.files, f)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	c.key = hex.EncodeToString(h.Sum(nil))[:16]
	return c, nil
}

// writeTar writes the files to w as a tar archive.
func (c *skillsCopy) writeTar(w io.Writer) error {
	tw := tar.NewWriter(w)
	for _, f := range c.files {
		if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: f.name, Mode: int64(f.mode), Size: int64(len(f.data))}); err != nil {
			return err
		}
		if _, err := tw.Write(f.data); err != nil {
			return err
		}
	}
	return tw.Close()
}

// skillsFor is the plugin a Claude session on the worker gets, for its account; nil when the Mac has none to copy. A
// session opens without it, but for a triage terminal, whose first prompt is one of its skills: that is refused
// (ErrNotReady), unless the worker's own account has the plugin installed.
func (w worker) skillsFor(ctx context.Context, wh What, home string) (*skillsCopy, error) {
	c, err := w.macSkills(wh.Account)
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, errNoSkills) {
		slog.Warn("the account's "+accounts.SkillsPlugin+" plugin can't be read: its sessions on a worker go without it", "worker", w.alias,
			"account", wh.Account.Name, "error", err)
	}
	if !wh.Triage {
		return nil, nil
	}
	file := path.Join(accountFolder(workers.AccountFor(wh.Account, w.macHome).Dir, home), "plugins", "installed_plugins.json")
	b, rerr := w.run(ctx, fmt.Sprintf("cat %s 2>/dev/null; exit 0", quote(file)), nil)
	if rerr != nil {
		return nil, rerr
	}
	if own, _ := accounts.SkillsIn(b); own {
		return nil, nil
	}
	acct := "the default account"
	if wh.Account.Name != "" {
		acct = "account " + wh.Account.Name
	}
	if errors.Is(err, errNoSkills) {
		return nil, refusal{kind: ErrNotReady, msg: fmt.Sprintf("/triage comes from the %s plugin, which isn't installed in %s on this Mac: install it there to triage on worker %s",
			accounts.SkillsPlugin, acct, w.alias)}
	}
	return nil, refusal{kind: ErrNotReady, msg: fmt.Sprintf("/triage comes from the %s plugin, whose files in %s on this Mac can't be read (%v): install it again there to triage on worker %s",
		accounts.SkillsPlugin, acct, err, w.alias)}
}

// accountFolder is the absolute path on a worker of an account's config folder dir (workers.Account's: "" the default
// account's), with the worker's home folder home.
func accountFolder(dir, home string) string {
	if dir == "" {
		return path.Join(home, ".claude")
	}
	if rel, ok := strings.CutPrefix(dir, "~/"); ok {
		return path.Join(home, rel)
	}
	return dir
}
