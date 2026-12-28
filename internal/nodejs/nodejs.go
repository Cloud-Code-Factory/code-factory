// Package nodejs finds Node on the Mac, for a job's session and the Mac's Test capacity: the version a repo's .nvmrc
// asks for among those installed in nvm (ForRepo), and the Node code-factory's own scripts run on (ForScripts). They are
// two answers: a repo pinned to an old Node keeps it for its own commands. It installs nothing. A worker's Node is the
// first on its PATH, which its readiness check looks at.
package nodejs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// Found is the Node for code-factory's scripts. When none is new enough (OK is false) it is the first found, to name:
// Path is "" when there is none at all, and Version "" when it doesn't run.
type Found struct {
	Path, Version string
	OK            bool
}

// versionLimit is how long a node may take to say its version.
const versionLimit = 5 * time.Second

// ForScripts is the first node that meets the plugin's engines.node (plugin.NodeMinimum): of every one on env's PATH,
// then Homebrew's, then those installed in nvm, newest first. Each is asked its version in the folder dir ("" this
// process's), as a version manager's shim answers by its folder.
func ForScripts(ctx context.Context, env []string, dir string) Found {
	var first Found
	for _, p := range candidates(env) {
		f := Found{Path: p, Version: version(ctx, p, env, dir)}
		if f.OK = plugin.AtLeast(f.Version, plugin.NodeMinimum()); f.OK {
			return f
		}
		if first.Path == "" || first.Version == "" && f.Version != "" {
			first = f
		}
	}
	return first
}

// candidates are the nodes there are, in the order ForScripts takes them.
func candidates(env []string) []string {
	dirs := filepath.SplitList(value(env, "PATH"))
	if brew := value(env, "HOMEBREW_PREFIX"); brew != "" {
		dirs = append(dirs, filepath.Join(brew, "bin"))
	} else {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	}
	for _, v := range installed(env) {
		dirs = append(dirs, v.bin)
	}
	var out []string
	for _, d := range dirs {
		p := filepath.Join(d, "node")
		// A relative folder would be one in the repo.
		if filepath.IsAbs(d) && !slices.Contains(out, p) && runnable(p) {
			out = append(out, p)
		}
	}
	return out
}

// version is what node says its version is; "" when it doesn't run or says none.
func version(ctx context.Context, node string, env []string, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, versionLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--version")
	cmd.Env, cmd.Dir = env, dir
	cmd.WaitDelay = time.Second // what a shim started can outlive it, and would hold the output open
	out, err := cmd.Output()
	v := strings.TrimSpace(string(out))
	if err != nil || plugin.ParseVersion(v) == nil {
		return ""
	}
	return v
}

// nvmVersion is a version installed in nvm: its name (v26.15.1), and the folder its node, npm and npx are in.
type nvmVersion struct{ name, bin string }

// versionName is what nvm names a version's folder.
var versionName = regexp.MustCompile(`^v[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$`)

// installed are the versions installed in nvm, newest first. nvm's folder is NVM_DIR, or else ~/.nvm.
func installed(env []string) []nvmVersion {
	nvm := value(env, "NVM_DIR")
	if nvm == "" {
		nvm = filepath.Join(value(env, "HOME"), ".nvm")
	}
	if !filepath.IsAbs(nvm) {
		return nil
	}
	root := filepath.Join(nvm, "versions", "node")
	entries, _ := os.ReadDir(root)
	var out []nvmVersion
	for _, e := range entries {
		bin := filepath.Join(root, e.Name(), "bin")
		if versionName.MatchString(e.Name()) && runnable(filepath.Join(bin, "node")) {
			out = append(out, nvmVersion{e.Name(), bin})
		}
	}
	slices.SortFunc(out, func(a, b nvmVersion) int {
		return slices.CompareFunc(plugin.ParseVersion(b.name), plugin.ParseVersion(a.name), cmp.Compare[int])
	})
	return out
}

// asks is a version ForRepo takes: in full or in part, with or without v.
var asks = regexp.MustCompile(`^v?[0-9]{1,9}(\.[0-9]{1,9}){0,2}$`)

const onDefault = "so this started on the default Node."

// ForRepo is the folder of the node, npm and npx that the .nvmrc in dir asks for: the newest version installed in nvm
// that matches. With no .nvmrc it is "", and when nothing matches it is "" with a notice that says so. nvm's aliases
// (lts/*, node) aren't looked up. The file is the repo's, so data: it is only ever compared with the versions
// installed, and never part of a path or a command.
func ForRepo(dir string, env []string) (bin, notice string) {
	text, err := readNvmrc(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ""
	}
	if err != nil {
		return "", "The repo's .nvmrc couldn't be read, " + onDefault
	}
	asked := ""
	for line := range strings.Lines(text) {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if asked != "" {
			asked = ""
			break
		}
		asked = line
	}
	if asked == "" {
		return "", "The repo's .nvmrc names no version, or more than one, " + onDefault
	}
	if !asks.MatchString(asked) {
		return "", fmt.Sprintf("The repo's .nvmrc asks for %.40q, which Code Factory can't match to a version installed in nvm "+
			"(it takes one such as 26.15.1 or 26), %s", asked, onDefault)
	}
	want := plugin.ParseVersion(asked)
	for _, v := range installed(env) {
		if slices.Equal(plugin.ParseVersion(v.name)[:len(want)], want) {
			return v.bin, ""
		}
	}
	return "", fmt.Sprintf("The repo's .nvmrc asks for Node %s, which isn't installed in nvm, %s", strings.TrimPrefix(asked, "v"), onDefault)
}

// nvmrcLimit is the most of an .nvmrc that is read: a longer one is refused.
const nvmrcLimit = 4 << 10

// readNvmrc is the text of dir's .nvmrc. A link that leads out of dir, and anything but a regular file, is an error.
func readNvmrc(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if _, err := root.Lstat(".nvmrc"); err != nil {
		return "", err
	}
	f, err := root.OpenFile(".nvmrc", os.O_RDONLY|syscall.O_NONBLOCK, 0) // a pipe there isn't waited on
	if err != nil {
		return "", fmt.Errorf(".nvmrc: %v", err) // a link to nothing isn't no .nvmrc
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return "", errors.New(".nvmrc isn't a file")
	}
	b, err := io.ReadAll(io.LimitReader(f, nvmrcLimit+1))
	if err == nil && len(b) > nvmrcLimit {
		err = errors.New(".nvmrc is too long")
	}
	return string(b), err
}

func runnable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0
}

// value is name's value in env, the last one set; "" when it isn't there.
func value(env []string, name string) string {
	for _, kv := range slices.Backward(env) {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}
