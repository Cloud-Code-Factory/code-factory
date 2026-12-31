package config

import (
	"fmt"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Worker is another machine that runs sessions for this one (ADR 0007), reached by an alias from the user's
// ~/.ssh/config, or by its own Address. Workers are added and changed from this machine only: its console or the CLI, never a remote device.
type Worker struct {
	// Alias is its name, and the ssh Host it is reached by: one in ~/.ssh/config, or with Address or Cloud, one in
	// code-factory's own ssh config.
	Alias string `json:"alias"`
	// SessionsAtOnce is how many jobs, across every repo, hold a slot on it at once; at least 1.
	SessionsAtOnce int `json:"sessionsAtOnce"`
	// ImplementersAtOnce is how many implementer subagents a job on it runs together, 1 to MaxImplementersAtOnce; 0
	// (not set) is DefaultImplementersAtOnce.
	ImplementersAtOnce int `json:"implementersAtOnce,omitempty"`
	// Cloud is set on a cloud worker: one Code Factory Cloud runs, whose Host entry code-factory writes in its
	// own ssh config from this; nil for a worker of the operator's own.
	Cloud *CloudWorker `json:"cloud,omitempty"`
	// Address is set on a worker added by its address and user, whose Host entry code-factory writes in its own ssh
	// config from this; nil for one reached by an alias from ~/.ssh/config, and for a cloud worker.
	Address *WorkerAddress `json:"address,omitempty"`
	// SettingUp marks a worker added in the console until the operator presses Finish in its setup checklist: it takes no
	// jobs or terminals until then. But for SuggestNumbers it is all that is saved of a setup: each step's state comes from the readiness check.
	SettingUp bool `json:"settingUp,omitempty"`
	// SuggestNumbers marks a worker added with neither number given: the first check that reads the machine sets both
	// (SetSuggested) and ends it, as does a change by the operator.
	SuggestNumbers bool `json:"suggestNumbers,omitempty"`
	// Added is when it was added (AddWorker), which tells it from one removed since that had the same alias; "" for one
	// added before this was kept.
	Added string `json:"added,omitempty"`
	// NumbersChanged is when either number last changed, by the console, the CLI or SetSuggested, which starts the count
	// of the jobs run at them again (workers.NoteMemory); "" when neither has since this was kept.
	NumbersChanged string `json:"numbersChanged,omitempty"`
	// WallDisplay is set while code-factory has a wall display on its screen (ADR 0020); nil: none.
	WallDisplay *WallDisplay `json:"wallDisplay,omitempty"`
}

// WallDisplay is what is kept of a wall display set up on a worker: never its token.
type WallDisplay struct {
	// Link is when the display token was made whose link was last written there, which tells one replaced since; "" while
	// no setup has gone through.
	Link string `json:"link,omitempty"`
	// Theme is the colours chosen for it, ThemeLight or ThemeDark; "": it matches its device.
	Theme string `json:"theme,omitempty"`
}

// The themes a wall display can have, but for matching its device.
const (
	ThemeLight = "light"
	ThemeDark  = "dark"
)

// WorkerAddress is how a worker added by its address is reached over SSH: its host name or IP address, the user, the
// port (0: 22), and the host key the operator confirmed, "<type> <base64>" (HostKey), the only one it may answer with.
type WorkerAddress struct {
	Host    string `json:"host"`
	User    string `json:"user"`
	Port    int    `json:"port,omitempty"`
	HostKey string `json:"hostKey"`
}

// workerHost is a host name, or an IPv4 address: it never starts with -, which a command would read as an option. An IPv6
// address is checked as one.
var workerHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,252})$`)

// workerUser is a user name on a worker, which never starts with - either.
var workerUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)

// CheckTarget refuses a host, user or port that isn't one, or that ssh or its config file could read as anything else
// (Invalid).
func (a WorkerAddress) CheckTarget() error {
	ip, err := netip.ParseAddr(a.Host)
	if isIP := err == nil && ip.Zone() == ""; !isIP && !workerHost.MatchString(a.Host) {
		return Invalid{fmt.Sprintf("%q isn't an address: give the machine's host name or IP address, such as mini.local or 192.168.1.20, with the user and port in their own fields", a.Host)}
	}
	if !workerUser.MatchString(a.User) {
		return Invalid{fmt.Sprintf("%q isn't a user name on the machine: use letters, digits, dots, hyphens and underscores, such as me", a.User)}
	}
	if a.Port < 0 || a.Port > 65535 {
		return Invalid{fmt.Sprintf("%d isn't a port: give 1 to 65535, or none for 22", a.Port)}
	}
	return nil
}

// CloudWorker is how a cloud worker is known to Code Factory Cloud and reached over SSH: its ID at the control plane,
// and the SSH host, user and port (0: 22) it answered.
type CloudWorker struct {
	ID   string `json:"id"`
	Host string `json:"host"`
	User string `json:"user"`
	Port int    `json:"port,omitempty"`
	// HostKeys are its host's public SSH keys as Code Factory Cloud named them, each "<type> <base64>" (HostKey): the
	// only ones it may answer with. None: not named, and the first connection takes its key.
	HostKeys []string `json:"hostKeys,omitempty"`
	// Creating is set until Code Factory Cloud has it ready and how it is reached, its host keys too, is saved: until
	// then it isn't connected to, across a restart as well.
	Creating bool `json:"creating,omitempty"`
	// SuggestSessions is how Code Factory 0.7 and earlier marked, with Creating, a worker whose number was left to its
	// machine. It is only read: normalizeWorkers makes it Worker.SuggestNumbers.
	SuggestSessions bool `json:"suggestSessions,omitempty"`
}

// HostKey is line, a host's public SSH key as an authorized_keys line with no options, as it goes in a known-hosts
// file: its type and key, any comment left out. An error for anything else.
func HostKey(line string) (string, error) {
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || len(rest) > 0 || strings.ContainsAny(line, "\r\n") {
		return "", fmt.Errorf("%q isn't a host's public SSH key", line)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

// cloudWorkerName is a cloud worker's name, which is its alias, its Host in code-factory's ssh config and its
// Sprite's name: lowercase letters, digits and hyphens.
var cloudWorkerName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// CheckCloudWorkerName refuses a name a cloud worker can't have (Invalid).
func CheckCloudWorkerName(name string) error {
	if !cloudWorkerName.MatchString(name) {
		return Invalid{fmt.Sprintf("%q can't name a cloud worker: use lowercase letters, digits and hyphens, up to 40, such as forge", name)}
	}
	return nil
}

// CheckWorkerName refuses a name a worker added by its address can't have (Invalid). It is the name of a cloud worker's
// kind: ssh compares a Host as it is written but a known host in lowercase, and each worker's known hosts file has its
// name, so two that differ only in case would share one on a Mac.
func CheckWorkerName(name string) error {
	if !cloudWorkerName.MatchString(name) {
		return Invalid{fmt.Sprintf("%q can't name a worker: use lowercase letters, digits and hyphens, up to 40, such as mini", name)}
	}
	return nil
}

// sshWord is a cloud worker's host or user as its ssh config entry takes it.
var sshWord = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)

// Implementers is the worker's implementers at once: its own, or DefaultImplementersAtOnce.
func (w Worker) Implementers() int {
	return implementersOr(w.ImplementersAtOnce)
}

func implementersOr(n int) int {
	if n <= 0 {
		return DefaultImplementersAtOnce
	}
	return n
}

// workerAlias is a host as ssh takes it on its command line: no spaces or shell characters, and never starting with -,
// which ssh would read as an option.
var workerAlias = regexp.MustCompile(`^[A-Za-z0-9_.@%+:\[\]][A-Za-z0-9_.@%+:\[\]-]{0,252}$`)

// CheckWorkerAlias refuses an alias ssh wouldn't take as a host (Invalid).
func CheckWorkerAlias(alias string) error {
	if !workerAlias.MatchString(alias) {
		return Invalid{fmt.Sprintf("%q isn't an ssh alias: give a Host from ~/.ssh/config, such as mini", alias)}
	}
	return nil
}

func (w Worker) check() error {
	if err := CheckWorkerAlias(w.Alias); err != nil {
		return err
	}
	if c := w.Cloud; c != nil {
		if err := CheckCloudWorkerName(w.Alias); err != nil {
			return err
		}
		if c.ID == "" || !sshWord.MatchString(c.Host) || !sshWord.MatchString(c.User) || c.Port < 0 || c.Port > 65535 {
			return Invalid{fmt.Sprintf("cloud worker %s: its id, host, user or port isn't usable", w.Alias)}
		}
		for _, k := range c.HostKeys {
			if key, err := HostKey(k); err != nil || key != k {
				return Invalid{fmt.Sprintf("cloud worker %s: a host key of its isn't usable", w.Alias)}
			}
		}
	}
	if a := w.Address; a != nil {
		if w.Cloud != nil {
			return Invalid{fmt.Sprintf("worker %s: a cloud worker has no address of its own", w.Alias)}
		}
		if err := CheckWorkerName(w.Alias); err != nil {
			return err
		}
		if err := a.CheckTarget(); err != nil {
			return Invalid{fmt.Sprintf("worker %s: %v", w.Alias, err)}
		}
		if key, err := HostKey(a.HostKey); err != nil || key != a.HostKey {
			return Invalid{fmt.Sprintf("worker %s: its host key isn't usable", w.Alias)}
		}
	}
	if d := w.WallDisplay; d != nil && d.Theme != "" && d.Theme != ThemeLight && d.Theme != ThemeDark {
		return Invalid{fmt.Sprintf("worker %s: its wall display's theme is %q, not %s or %s", w.Alias, d.Theme, ThemeLight, ThemeDark)}
	}
	if w.SessionsAtOnce < 1 {
		return Invalid{fmt.Sprintf("worker %s: sessions at once is %d: it must be at least 1", w.Alias, w.SessionsAtOnce)}
	}
	if w.ImplementersAtOnce != 0 {
		if err := checkRange(w.ImplementersAtOnce, MaxImplementersAtOnce, "worker "+w.Alias+": implementers at once"); err != nil {
			return err
		}
	}
	return nil
}

// normalizeWorkers checks the workers and this machine's sessions at once, as Load does.
func (c *Config) normalizeWorkers() error {
	if len(c.Workers) == 0 {
		c.Workers = nil // none is one value, so a reload compares it as unchanged
	}
	seen := map[string]bool{}
	for i, w := range c.Workers {
		if w.Cloud != nil && w.Cloud.SuggestSessions {
			cw := *w.Cloud
			cw.SuggestSessions = false
			// Numbers other than those it was added with are the operator's, and stay.
			w.Cloud, w.SuggestNumbers = &cw, w.SessionsAtOnce == 1 && w.ImplementersAtOnce == 0
			c.Workers[i] = w
		}
		if err := w.check(); err != nil {
			return err
		}
		if seen[w.Alias] {
			return Invalid{"two workers named " + w.Alias}
		}
		seen[w.Alias] = true
	}
	if c.MachineSessions < 0 {
		return Invalid{fmt.Sprintf("the Mac's sessions at once is %d: it can't be negative (0 is no cap)", c.MachineSessions)}
	}
	if c.MachineImplementers != 0 {
		if err := checkRange(c.MachineImplementers, MaxImplementersAtOnce, "the Mac's implementers at once"); err != nil {
			return err
		}
	}
	return nil
}

// WorkerList is every worker, in the config's order (copies).
func (c *Config) WorkerList() []Worker {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Clone(c.Workers)
}

// Worker is the worker with this alias.
func (c *Config) Worker(alias string) (Worker, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	i := slices.IndexFunc(c.Workers, func(w Worker) bool { return w.Alias == alias })
	if i < 0 {
		return Worker{}, false
	}
	return c.Workers[i], true
}

// MachineSessionsAtOnce is this machine's own sessions at once across every repo: 0 is no cap (the default).
func (c *Config) MachineSessionsAtOnce() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.MachineSessions
}

// MachineImplementersAtOnce is this machine's own implementers at once: its own, or DefaultImplementersAtOnce.
func (c *Config) MachineImplementersAtOnce() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return implementersOr(c.MachineImplementers)
}

// ImplementersOn is the implementers at once of the machine a job runs on: the worker with this alias, or this
// machine for "" (and for a worker the config no longer has, DefaultImplementersAtOnce).
func (c *Config) ImplementersOn(worker string) int {
	if worker == "" {
		return c.MachineImplementersAtOnce()
	}
	w, _ := c.Worker(worker)
	return w.Implementers()
}

// SetMachine sets this machine's own sessions at once (0: no cap) and its implementers at once (0: the default), each
// unless nil, in one change: a value the checks refuse changes neither.
func (c *Config) SetMachine(sessions, implementers *int) error {
	return c.editWorkers(func(next *Config) error {
		if sessions != nil {
			next.MachineSessions = *sessions
		}
		if implementers != nil {
			next.MachineImplementers = *implementers
		}
		return nil
	})
}

// SetMachineImplementersAtOnce sets this machine's own implementers at once, 1 to MaxImplementersAtOnce; 0 is the
// default.
func (c *Config) SetMachineImplementersAtOnce(n int) error {
	return c.editWorkers(func(next *Config) error {
		next.MachineImplementers = n
		return nil
	})
}

// AddWorker adds a worker; an alias the config already has is a Conflict.
func (c *Config) AddWorker(w Worker) error {
	return c.editWorkers(func(next *Config) error {
		if slices.ContainsFunc(next.Workers, func(o Worker) bool { return o.Alias == w.Alias }) {
			return Conflict{"there is already a worker " + w.Alias}
		}
		if w.Added == "" {
			w.Added = time.Now().UTC().Format(time.RFC3339Nano)
		}
		next.Workers = append(next.Workers, w)
		return nil
	})
}

// SetWorker changes the worker with w's alias to w, keeping when it was added, whether it is being set up (FinishWorker) and how it is reached
// (SetCloudWorker changes a cloud worker's), so a change made from an older read never undoes its host keys; an alias the config
// doesn't have is NotFound.
func (c *Config) SetWorker(w Worker) error {
	return c.editWorkers(func(next *Config) error {
		i := slices.IndexFunc(next.Workers, func(o Worker) bool { return o.Alias == w.Alias })
		if i < 0 {
			return NotFound{"no worker " + w.Alias + " in the config"}
		}
		was := next.Workers[i]
		w.Added, w.SettingUp, w.Cloud, w.Address, w.WallDisplay = was.Added, was.SettingUp, was.Cloud, was.Address, was.WallDisplay
		w.SuggestNumbers = false // these are the operator's
		w.NumbersChanged = numbersChanged(was, w)
		next.Workers[i] = w
		return nil
	})
}

// SetWorkerNumbers sets the worker's sessions at once and its implementers at once (0: the default), each unless nil: one
// left out keeps the one the config file has, which the CLI or SetSuggested may have changed since it was last read. An
// alias the config doesn't have is NotFound.
func (c *Config) SetWorkerNumbers(alias string, sessions, implementers *int) error {
	return c.editWorkers(func(next *Config) error {
		i := slices.IndexFunc(next.Workers, func(o Worker) bool { return o.Alias == alias })
		if i < 0 {
			return NotFound{"no worker " + alias + " in the config"}
		}
		w := &next.Workers[i]
		was := *w
		if sessions != nil {
			w.SessionsAtOnce = *sessions
		}
		if implementers != nil {
			w.ImplementersAtOnce = *implementers
		}
		w.SuggestNumbers = false // these are the operator's
		w.NumbersChanged = numbersChanged(was, *w)
		return nil
	})
}

// numbersChanged is now's NumbersChanged after a change from was: the time, when either number differs.
func numbersChanged(was, now Worker) string {
	if was.SessionsAtOnce == now.SessionsAtOnce && was.Implementers() == now.Implementers() {
		return was.NumbersChanged
	}
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// SetSuggested sets the worker's sessions at once and implementers at once to those suggested for its machine, once, when
// it was added with neither (SuggestNumbers). added is the Added of the worker whose machine was read: nothing changes for
// one added since under its alias, which may be another machine, for any other worker, nor for an alias the config doesn't have.
func (c *Config) SetSuggested(alias, added string, sessions, implementers int) error {
	if w, ok := c.Worker(alias); !ok || !w.SuggestNumbers || w.Added != added {
		return nil
	}
	return c.editWorkers(func(next *Config) error {
		i := slices.IndexFunc(next.Workers, func(o Worker) bool { return o.Alias == alias })
		if i >= 0 && next.Workers[i].SuggestNumbers && next.Workers[i].Added == added { // as the file has it now: the CLI may have set them
			w := &next.Workers[i]
			was := *w
			w.SessionsAtOnce, w.ImplementersAtOnce, w.SuggestNumbers = sessions, implementers, false
			w.NumbersChanged = numbersChanged(was, *w)
		}
		return nil
	})
}

// FinishWorker ends the worker's setup: it takes jobs from now on. Nothing changes for one that isn't being set up; an
// alias the config doesn't have is NotFound.
func (c *Config) FinishWorker(alias string) error {
	return c.editWorkers(func(next *Config) error {
		i := slices.IndexFunc(next.Workers, func(o Worker) bool { return o.Alias == alias })
		if i < 0 {
			return NotFound{"no worker " + alias + " in the config"}
		}
		next.Workers[i].SettingUp = false
		return nil
	})
}

// NoteWallDisplay keeps that the worker has a wall display, with the display link made at link, and the theme it has; an
// alias the config doesn't have is NotFound.
func (c *Config) NoteWallDisplay(alias, link string) error {
	return c.editWallDisplay(alias, func(d *WallDisplay) (*WallDisplay, error) {
		if d == nil {
			d = &WallDisplay{}
		}
		d.Link = link
		return d, nil
	})
}

// SetWallDisplayTheme sets the theme of the worker's wall display, "" to match its device. One without a wall display is a
// Conflict, and an alias the config doesn't have NotFound.
func (c *Config) SetWallDisplayTheme(alias, theme string) error {
	return c.editWallDisplay(alias, func(d *WallDisplay) (*WallDisplay, error) {
		if d == nil {
			return nil, Conflict{alias + " has no wall display"}
		}
		d.Theme = theme
		return d, nil
	})
}

// ForgetWallDisplay drops all that is kept of the worker's wall display, its theme too, once it is removed; an alias the
// config doesn't have is NotFound.
func (c *Config) ForgetWallDisplay(alias string) error {
	return c.editWallDisplay(alias, func(*WallDisplay) (*WallDisplay, error) { return nil, nil })
}

// editWallDisplay keeps what edit makes of a copy of the worker's wall display, nil for none.
func (c *Config) editWallDisplay(alias string, edit func(d *WallDisplay) (*WallDisplay, error)) error {
	return c.editWorkers(func(next *Config) error {
		i := slices.IndexFunc(next.Workers, func(o Worker) bool { return o.Alias == alias })
		if i < 0 {
			return NotFound{"no worker " + alias + " in the config"}
		}
		d := next.Workers[i].WallDisplay
		if d != nil {
			was := *d // the config being replaced holds d too
			d = &was
		}
		d, err := edit(d)
		if err == nil {
			next.Workers[i].WallDisplay = d
		}
		return err
	})
}

// SetCloudWorker changes how the cloud worker alias, the one with cw's ID, is reached, and nothing else of it; NotFound
// when the config has no such worker.
func (c *Config) SetCloudWorker(alias string, cw CloudWorker) error {
	return c.editWorkers(func(next *Config) error {
		i := slices.IndexFunc(next.Workers, func(o Worker) bool {
			return o.Alias == alias && o.Cloud != nil && o.Cloud.ID == cw.ID
		})
		if i < 0 {
			return NotFound{"no cloud worker " + alias + " in the config"}
		}
		next.Workers[i].Cloud = &cw
		return nil
	})
}

// RemoveWorker takes the worker out, unless jobs (nil: none) names jobs it still has: that is a Conflict naming them.
func (c *Config) RemoveWorker(alias string, jobs func(alias string) []string) error {
	return c.editWorkers(func(next *Config) error {
		i := slices.IndexFunc(next.Workers, func(o Worker) bool { return o.Alias == alias })
		if i < 0 {
			return NotFound{"no worker " + alias + " in the config"}
		}
		if err := removable(alias, jobs); err != nil {
			return err
		}
		next.Workers = slices.Delete(next.Workers, i, i+1)
		return nil
	})
}

func removable(alias string, jobs func(alias string) []string) error {
	if jobs != nil {
		if names := jobs(alias); len(names) > 0 {
			return Conflict{"worker " + alias + " can't be removed while it has jobs or terminals: " + strings.Join(names, ", ")}
		}
	}
	return nil
}

// SetMachineSessionsAtOnce sets this machine's own sessions at once across every repo: 0 is no cap.
func (c *Config) SetMachineSessionsAtOnce(n int) error {
	return c.editWorkers(func(next *Config) error {
		next.MachineSessions = n
		return nil
	})
}

// editWorkers changes the config file's workers and this machine's sessions at once, as EditRemote does the remote
// block: under the config file's lock, from the file read again, so the CLI and the running code-factory never undo
// each other's change. The rest of the file is kept as it is on disk; c takes the new workers in.
func (c *Config) editWorkers(change func(next *Config) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == "" {
		next := &Config{Workers: slices.Clone(c.Workers), MachineSessions: c.MachineSessions, MachineImplementers: c.MachineImplementers}
		if err := change(next); err != nil {
			return err
		}
		if err := next.normalizeWorkers(); err != nil {
			return err
		}
		c.Workers, c.MachineSessions, c.MachineImplementers = next.Workers, next.MachineSessions, next.MachineImplementers
		return nil
	}
	unlock, err := c.lockFile()
	if err != nil {
		return err
	}
	defer unlock()
	onDisk, err := Load(c.path)
	if err != nil {
		return fmt.Errorf("workers: the config file doesn't load, so it isn't changed: %w", err)
	}
	if err := change(onDisk); err != nil {
		return err
	}
	if err := onDisk.normalizeWorkers(); err != nil {
		return err
	}
	if err := writeFile(c.path, onDisk); err != nil {
		return err
	}
	c.Workers, c.MachineSessions, c.MachineImplementers = onDisk.Workers, onDisk.MachineSessions, onDisk.MachineImplementers
	return nil
}

// ReloadWorkers takes the config file's workers and this machine's sessions at once into memory when they differ
// from the ones held (the CLI changed them), and says whether it did. A file that doesn't load changes nothing.
func (c *Config) ReloadWorkers() (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == "" {
		return false, nil
	}
	onDisk, err := Load(c.path)
	if err != nil {
		return false, err
	}
	if reflect.DeepEqual(c.Workers, onDisk.Workers) && c.MachineSessions == onDisk.MachineSessions &&
		c.MachineImplementers == onDisk.MachineImplementers {
		return false, nil
	}
	c.Workers, c.MachineSessions, c.MachineImplementers = onDisk.Workers, onDisk.MachineSessions, onDisk.MachineImplementers
	return true, nil
}
