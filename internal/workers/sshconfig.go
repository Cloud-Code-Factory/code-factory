package workers

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// SSHConfigName is code-factory's own SSH config file, in its folder: workers are always reached with ssh -F
// and this file, which includes the operator's ~/.ssh/config, so their aliases keep working and their file is never
// written. The Host entries of cloud workers, and of workers added by their address, go here.
const SSHConfigName = "ssh_config"

// systemSSHConfig is ssh's system-wide file, which ssh skips when given -F: the file includes it after the
// operator's, as ssh reads them without -F.
const systemSSHConfig = "/etc/ssh/ssh_config"

// WriteWorkersSSHConfig is WriteSSHConfig with the Host entries of cfg's workers, as the config file has them now. The app
// and the CLI both write the file, so each holds a lock from that read to the end of its write: from an older read, one
// would take out the entry and host key of a worker the other just added. Cloud workers' entries are left out when bin,
// the ssh binary ("" is ssh on PATH), lacks their key exchange, as such an ssh refuses the whole file for naming it, or couldn't be asked; CloudCerts puts them
// back once it can be.
func WriteWorkersSSHConfig(cfg *config.Config, dir, include, bin string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "."+SSHConfigName+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	defer lock.Close() // which lets the lock go
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", fmt.Errorf("locking %s: %w", lock.Name(), err)
	}
	_, _ = cfg.ReloadWorkers() // a config file that doesn't load leaves those held
	hosts := HostEntriesOf(cfg, dir)
	isCloud := func(h HostEntry) bool { return h.Key != "" }
	if slices.ContainsFunc(hosts, isCloud) && cloudKexWith(bin) != nil {
		hosts = slices.DeleteFunc(hosts, isCloud)
	}
	return WriteSSHConfig(dir, include, hosts...)
}

// WriteSSHConfig writes code-factory's own SSH config file in dir, owner-only, and returns its path. It includes
// include, the ssh config file workers were configured to be reached with; "" is the operator's ~/.ssh/config (and
// ssh's system-wide file), as ssh reads them by default. The workers' own Host entries (hosts) come first, so the
// included files' Host * defaults can't change how one is reached. Host keys kept in dir for a worker not among hosts
// are removed.
func WriteSSHConfig(dir, include string, hosts ...HostEntry) (string, error) {
	var includes []string
	if include != "" {
		abs, err := filepath.Abs(include)
		if err != nil {
			return "", err
		}
		includes = []string{abs}
	} else {
		// $HOME, or else the account's home directory, as ssh itself finds ~/.ssh/config, so an unset HOME doesn't
		// keep the app from starting.
		home, err := os.UserHomeDir()
		if err != nil {
			u, uerr := user.Current()
			if uerr != nil || u.HomeDir == "" {
				return "", fmt.Errorf("finding ~/.ssh/config: %w", err)
			}
			home = u.HomeDir
		}
		includes = []string{filepath.Join(home, ".ssh", "config"), systemSSHConfig}
	}
	var b strings.Builder
	b.WriteString("# Code Factory reaches its workers with this file (ssh -F). It is rewritten on each start: change\n" +
		"# your own ~/.ssh/config instead, which this file includes.\n")
	for _, h := range hosts {
		e, err := h.entry()
		if err != nil {
			return "", err
		}
		b.WriteString(e)
	}
	if len(hosts) > 0 {
		b.WriteString("Host *\n") // ends the last entry: what follows applies to every host
	}
	for _, p := range includes {
		if err := checkInclude(p); err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "Include \"%s\"\n", p)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, SSHConfigName)
	for _, h := range hosts {
		if err := h.writeHostKeys(); err != nil { // before the config that names it
			return "", err
		}
	}
	if err := replaceFile(path, b.String()); err != nil {
		return "", err
	}
	if err := dropHostKeys(dir, hosts); err != nil { // after the config that named them
		return "", err
	}
	return path, nil
}

// replaceFile writes text to path, owner-only: whole to a file of its own, then moved over the old one, so a connection
// starting meanwhile reads either.
func replaceFile(path, text string) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// checkInclude refuses a path ssh's Include would read as other than itself: a quote or line break ends it, and
// ssh expands glob characters (*, ?, [ and ]), backslash escapes and its %-tokens and ${ } variables in it, so it
// could include other files than this one, or none.
func checkInclude(p string) error {
	if strings.ContainsAny(p, "\"\r\n*?[]\\%") || strings.Contains(p, "${") {
		return fmt.Errorf("can't include %q in an ssh config: a quote, line break, *, ?, [, ], \\, %% or ${ in its path", p)
	}
	return nil
}
