// Package config is code-factory's config file: the repos it serves and the accounts their jobs run on.
package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Config is the whole config file. Read it through its methods (Repo, RepoList, Account, AccountList): the page
// edits it while jobs and Auto read it. Every edit goes through Update, which checks it and saves the file.
type Config struct {
	mu   sync.RWMutex
	path string // the file Load read, and Update writes

	Repos    []Repo    `json:"repos"`
	Accounts []Account `json:"accounts"`
	// DefaultAccountUsageCap is the default account's usage cap (it has no entry in Accounts), 1 to 100; 0 (not
	// set) is DefaultUsageCap.
	DefaultAccountUsageCap int `json:"defaultAccountUsageCap,omitempty"`
	// DefaultModel is the default model: the one the sessions of every repo without a Model of its own start with,
	// ModelOpus or ModelSonnet; empty (not set) is ModelOpus. Read it through GlobalModel and ModelFor.
	DefaultModel string `json:"defaultModel,omitempty"`
	// SkipCloseTerminalConfirm closes a terminal from the console without its dialog first: the dialog's Don't show this
	// again. Read it through SkipsCloseTerminalConfirm.
	SkipCloseTerminalConfirm bool `json:"skipCloseTerminalConfirm,omitempty"`
	// Claude is the claude binary jobs run, such as ~/.local/bin/claude; empty is `claude` on PATH. Never the
	// user's shell wrapper: the dispatcher sets the account itself.
	Claude string `json:"claude"`
	// Remote is remote access (remote.go): off unless the file turns it on.
	Remote Remote `json:"remote"`
	// Workers are the other machines that run sessions for this one (workers.go, ADR 0007): none unless added.
	Workers []Worker `json:"workers,omitempty"`
	// MachineSessions is this machine's own sessions at once across every repo: 0 (not set) is no cap.
	MachineSessions int `json:"machineSessionsAtOnce,omitempty"`
	// MachineImplementers is this machine's own implementers at once: how many implementer subagents a job on it runs
	// together, 1 to 10; 0 (not set) is DefaultImplementersAtOnce.
	MachineImplementers int `json:"machineImplementersAtOnce,omitempty"`
	// NightHours are when the wall displays may be dimmed (nighthours.go); nil, not set, is never. Not in Remote: they
	// give no access. Read them through WallDisplayNightHours.
	NightHours *NightHours `json:"nightHours,omitempty"`
	// WallDisplayTheme is whether every wall display is light or dark (displaytheme.go); empty, not set, each matches its
	// device. As NightHours, not in Remote. Read it through DisplayTheme.
	WallDisplayTheme string `json:"wallDisplayTheme,omitempty"`
}

// Repo is one repo code-factory finds work in.
type Repo struct {
	Name string `json:"name"` // owner/name on GitHub
	// Folder is its checkout on this machine, given by the operator; empty, it has its own clone (OwnClone). Where the
	// repo is on the Mac is MacFolder's to say: nothing else reads this to work there.
	Folder  string `json:"folder,omitempty"`
	Account string `json:"account"` // the account its jobs run on; empty is the default account
	Labels  Labels `json:"labels"`
	// OnlyAssignedToMe picks only specs and issues assigned to the signed-in gh user.
	OnlyAssignedToMe bool `json:"onlyAssignedToMe"`
	// SkipLabels keep an issue or spec out of the queue, beside the human and waiting labels (Labels).
	SkipLabels []string `json:"skipLabels"`
	// SessionsAtOnce is how many of its jobs hold a slot at once, across every machine (the scheduler's limit for
	// Auto); 0 is 1.
	SessionsAtOnce int `json:"sessionsAtOnce"`
	// IssuesPerGroup is how many of its oldest available issues an issue group starts from, 1 to MaxIssuesPerGroup;
	// a group holds at most twice that with their blockers. 0 (not set) is DefaultIssuesPerGroup.
	IssuesPerGroup int `json:"issuesPerGroup,omitempty"`
	// AutoRunsOn is Where jobs run (ADR 0007): the kinds of machine Auto starts its jobs on, in the order it tries them. A
	// kind that isn't in it is off. nil (not set) is the Mac alone; an empty list is refused. It decides Auto's jobs alone:
	// read it through AutoKinds and AutoUses. A file without it loads from the older settings (UnmarshalJSON).
	AutoRunsOn []MachineKind `json:"autoRunsOn"`
	// cloudToo says AutoRunsOn was read from an older setting that used workers, whichever they were: normalize then adds
	// CloudWorkers, if the config being loaded has one.
	cloudToo bool
	// NeverUseWorkers keeps everything of the repo's off workers: Auto's jobs, those started by hand and terminals. It goes
	// only with the Mac alone in AutoRunsOn. A file without it loads with it on unless that has workers (UnmarshalJSON), so an update
	// lets nothing new reach a worker; a save writes it either way. Read it through MayRunOnWorkers.
	NeverUseWorkers bool `json:"neverUseWorkers"`
	// WorkerTools are the commands a worker needs on its PATH, beyond the ones every worker has, to run its jobs (such as
	// go and make): a worker lacking one runs none of its jobs. The worker's setup checklist installs Go
	// and the common ones on a click (ADR 0019); empty asks for nothing more.
	WorkerTools []string `json:"workerTools,omitempty"`
	// WorkerToolInstalls are the operator's own install commands for some of WorkerTools, by the tool's name: shell, run by
	// /bin/sh on a worker that lacks the tool, on a click (ADR 0019). Only the Mac sets them (ADR 0009). One for a
	// name that isn't in WorkerTools is dropped (normalize), and noOwnInstall says which can't have one.
	WorkerToolInstalls map[string]string `json:"workerToolInstalls,omitempty"`
	// Merge is "ask" (the default: a job's pull request waits for your Merge click) or "auto" (the job types
	// /code-factory:merge itself once its pull request is open).
	Merge string `json:"merge"`
	// Model pins the model its sessions start with, ModelOpus or ModelSonnet; empty (the default) follows the
	// config's DefaultModel. Read it through Config.ModelFor.
	Model string `json:"model,omitempty"`
}

// MayRunOnWorkers says whether any of the repo's jobs and terminals may go to workers: Never use workers is off. Auto's
// may still not (AutoUses).
func (r Repo) MayRunOnWorkers() bool { return !r.NeverUseWorkers }

// AutoKinds are the kinds of machine Auto starts the repo's jobs on, in the order it tries them: the Mac alone when none
// is set.
func (r Repo) AutoKinds() []MachineKind {
	if len(r.AutoRunsOn) == 0 {
		return []MachineKind{TheMac}
	}
	return r.AutoRunsOn
}

// AutoUses says whether the kind is on for the repo: Auto may start its jobs there.
func (r Repo) AutoUses(kind MachineKind) bool { return slices.Contains(r.AutoKinds(), kind) }

// theMacAlone says whether Auto keeps the repo's jobs off workers of every kind.
func (r Repo) theMacAlone() bool { return slices.Equal(r.AutoKinds(), []MachineKind{TheMac}) }

// checkAutoRunsOn refuses a list with no kind, an unknown one or one twice, and workers for a repo that never uses them.
func (r Repo) checkAutoRunsOn() error {
	if len(r.AutoRunsOn) == 0 {
		return Invalid{fmt.Sprintf("repo %s: Where jobs run (autoRunsOn) is empty: it needs at least one of %s", r.Name, kindNames())}
	}
	for i, k := range r.AutoRunsOn {
		if !slices.Contains(machineKinds, k) {
			return Invalid{fmt.Sprintf("repo %s: Where jobs run (autoRunsOn) has %q, which isn't one of %s", r.Name, k, kindNames())}
		}
		if slices.Contains(r.AutoRunsOn[:i], k) {
			return Invalid{fmt.Sprintf("repo %s: Where jobs run (autoRunsOn) has %s twice", r.Name, k)}
		}
	}
	if r.NeverUseWorkers && !r.theMacAlone() {
		return Invalid{fmt.Sprintf("repo %s: Never use workers (neverUseWorkers) is on, so Where jobs run (autoRunsOn) can only be The Mac alone ([%q])",
			r.Name, TheMac)}
	}
	return nil
}

// UnmarshalJSON reads a repo. With no autoRunsOn, it takes the settings that came before it: whereJobsRun (mac,
// workers-first or workers-only), or the older box mayRunOnWorkers, which on is workers-first. Workers were then of one
// kind, so where they were used, normalize also turns CloudWorkers on when the config has one. With no neverUseWorkers, it
// is on for a repo whose jobs stay on the Mac, which also kept those started by hand and terminals there before that
// setting. The next save writes autoRunsOn and neverUseWorkers alone.
func (r *Repo) UnmarshalJSON(b []byte) error {
	type plain Repo
	if err := json.Unmarshal(b, (*plain)(r)); err != nil {
		return err
	}
	var file struct {
		WhereJobsRun    string `json:"whereJobsRun"`
		MayRunOnWorkers bool   `json:"mayRunOnWorkers"`
		NeverUseWorkers *bool  `json:"neverUseWorkers"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		return err
	}
	if r.AutoRunsOn == nil {
		where := file.WhereJobsRun
		if where == "" && file.MayRunOnWorkers {
			where = "workers-first"
		}
		switch where {
		case "", "mac":
			r.AutoRunsOn = []MachineKind{TheMac}
		case "workers-first":
			r.AutoRunsOn, r.cloudToo = []MachineKind{MyWorkers, TheMac}, true
		case "workers-only":
			r.AutoRunsOn, r.cloudToo = []MachineKind{MyWorkers}, true
		default:
			return Invalid{fmt.Sprintf("repo %s: whereJobsRun is %q, not mac, workers-first or workers-only (autoRunsOn has replaced it)", r.Name, where)}
		}
	}
	if file.NeverUseWorkers == nil {
		r.NeverUseWorkers = r.theMacAlone()
	}
	return nil
}

// Merge settings.
const (
	MergeAsk  = "ask"
	MergeAuto = "auto"
)

// The models a session can start with (Config.DefaultModel, Repo.Model): claude's own aliases, each the latest version
// of its model, so no version is named here.
const (
	ModelOpus   = "opus"
	ModelSonnet = "sonnet"
)

// checkModel refuses a model that is neither empty (not set) nor one of the models (Invalid), naming its field.
func checkModel(model, field string) error {
	switch model {
	case "", ModelOpus, ModelSonnet:
		return nil
	}
	return Invalid{fmt.Sprintf("%s is %q, not %s or %s", field, model, ModelOpus, ModelSonnet)}
}

// Issues per group (Repo.IssuesPerGroup): a group starts from that many of the oldest available issues, and holds at
// most twice that with their blockers.
const (
	DefaultIssuesPerGroup = 5
	MaxIssuesPerGroup     = 10
)

// GroupSize is how many of the repo's oldest available issues an issue group starts from (IssuesPerGroup, or
// DefaultIssuesPerGroup when it isn't set).
func (r Repo) GroupSize() int {
	if r.IssuesPerGroup <= 0 {
		return DefaultIssuesPerGroup
	}
	return r.IssuesPerGroup
}

// Implementers at once (Worker.ImplementersAtOnce, Config.MachineImplementers): how many implementer subagents a
// job on a machine runs together.
const (
	DefaultImplementersAtOnce = 5
	MaxImplementersAtOnce     = 10
)

// checkRange refuses n outside 1 to max (Invalid), naming what: "<what> is 11: it must be 1 to 10".
func checkRange(n, max int, what string) error {
	if n < 1 || n > max {
		return Invalid{fmt.Sprintf("%s is %d: it must be 1 to %d", what, n, max)}
	}
	return nil
}

// DefaultUsageCap is the usage cap of an account that doesn't set its own: the used percentage of either usage
// window at which Auto pauses its repos.
const DefaultUsageCap = 70

// Account is the account a repo's jobs run on: the zero Account for the default one.
func (c *Config) Account(name string) (Account, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.account(name)
}

func (c *Config) account(name string) (Account, bool) {
	if name == "" {
		return Account{}, true
	}
	i := slices.IndexFunc(c.Accounts, func(a Account) bool { return a.Name == name })
	if i < 0 {
		return Account{}, false
	}
	return c.Accounts[i], true
}

// Repo is the configured repo with this name (a copy).
func (c *Config) Repo(name string) (Repo, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	i := slices.IndexFunc(c.Repos, func(r Repo) bool { return r.Name == name })
	if i < 0 {
		return Repo{}, false
	}
	return c.Repos[i].clone(), true
}

// RepoList is every configured repo, in the config's order (copies).
func (c *Config) RepoList() []Repo {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Repo, len(c.Repos))
	for i, r := range c.Repos {
		out[i] = r.clone()
	}
	return out
}

// ReposByName is every configured repo sorted by owner/name with letter case ignored, as the console lists them;
// two names differing only in case sort by their bytes, so the order is the same every time. The config's own
// order, which the scheduler fills by, is RepoList's.
func (c *Config) ReposByName() []Repo {
	out := c.RepoList()
	slices.SortFunc(out, func(a, b Repo) int {
		if n := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); n != 0 {
			return n
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// UsageCap is the usage cap of the account named name ("" the default account): its own, or DefaultUsageCap.
// false for a name the config doesn't have.
func (c *Config) UsageCap(name string) (int, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	n := c.DefaultAccountUsageCap
	if name != "" {
		a, ok := c.account(name)
		if !ok {
			return 0, false
		}
		n = a.UsageCap
	}
	if n == 0 {
		n = DefaultUsageCap
	}
	return n, true
}

// GlobalModel is the default model: DefaultModel, or ModelOpus when it isn't set.
func (c *Config) GlobalModel() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.DefaultModel == "" {
		return ModelOpus
	}
	return c.DefaultModel
}

// ModelFor is the model r's sessions start with, a job's and a Claude terminal's alike: its own, or the default model.
func (c *Config) ModelFor(r Repo) string {
	if r.Model != "" {
		return r.Model
	}
	return c.GlobalModel()
}

// SetDefaultModel sets the default model (see Update), ModelOpus or ModelSonnet.
func (c *Config) SetDefaultModel(model string) error {
	return c.Update(func(next *Config) error {
		if model == "" {
			return Invalid{fmt.Sprintf("defaultModel is %s or %s", ModelOpus, ModelSonnet)}
		}
		next.DefaultModel = model
		return nil
	})
}

// SkipsCloseTerminalConfirm is whether the console closes a terminal without asking first.
func (c *Config) SkipsCloseTerminalConfirm() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.SkipCloseTerminalConfirm
}

// SetSkipCloseTerminalConfirm sets whether the console closes a terminal without asking first (see Update).
func (c *Config) SetSkipCloseTerminalConfirm(skip bool) error {
	return c.Update(func(next *Config) error {
		next.SkipCloseTerminalConfirm = skip
		return nil
	})
}

// AccountList is every named account (the default account, with no name, isn't in it).
func (c *Config) AccountList() []Account {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Clone(c.Accounts)
}

// ClaudeBin is the claude binary jobs run.
func (c *Config) ClaudeBin() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Claude
}

func (r Repo) clone() Repo {
	r.SkipLabels = slices.Clone(r.SkipLabels)
	r.AutoRunsOn = slices.Clone(r.AutoRunsOn)
	r.WorkerToolInstalls = maps.Clone(r.WorkerToolInstalls)
	return r
}

// Update is the one place the config changes: change edits a copy of the whole config; the result is checked as
// Load checks a file (defaults filled in), written to the config file, and only then takes effect. An error from
// change or the check leaves the config and its file as they were. Running jobs keep what they started with,
// except a repo's Merge, which they read live.
func (c *Config) Update(change func(*Config) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	var next Config
	if err := json.Unmarshal(b, &next); err != nil {
		return err
	}
	if err := change(&next); err != nil {
		return err
	}
	if err := next.normalize(); err != nil {
		return err
	}
	if err := remoteUnchanged(c.Remote, next.Remote); err != nil {
		return err
	}
	machine := true // whether next's numbers for the Mac are the ones to take
	if c.path != "" {
		// The file's remote block is kept as it is: another process (the CLI, the menu bar) may have written it since
		// this config last took it in, and the stale copy held here mustn't undo that. ReloadRemote, the
		// server's sync, takes it into memory and applies it. Only a file that loads, as SetRemote needs to write one:
		// a file that doesn't (Start fresh replacing it) has no remote block anything here wrote or applied.
		// The workers likewise: the CLI changes them from its own process (editWorkers), and ReloadWorkers takes them in.
		// The read and the write hold the config file's lock, as the CLI's writers do, so neither undoes a change the
		// other made in between. c.mu is taken first, as everywhere, so the two locks never wait on each other.
		unlock, err := c.lockFile()
		if err != nil {
			return err
		}
		defer unlock()
		if onDisk, err := Load(c.path); err == nil {
			next.Remote = onDisk.Remote
			next.Workers, next.MachineSessions, next.MachineImplementers = onDisk.Workers, onDisk.MachineSessions, onDisk.MachineImplementers
			machine = false // as the workers: ReloadWorkers takes them in
		}
		if err := writeFile(c.path, &next); err != nil {
			return err
		}
	}
	c.Repos, c.Accounts, c.Claude, c.DefaultAccountUsageCap = next.Repos, next.Accounts, next.Claude, next.DefaultAccountUsageCap
	c.DefaultModel, c.NightHours, c.WallDisplayTheme = next.DefaultModel, next.NightHours, next.WallDisplayTheme
	c.SkipCloseTerminalConfirm = next.SkipCloseTerminalConfirm
	if machine {
		c.MachineSessions, c.MachineImplementers = next.MachineSessions, next.MachineImplementers
	}
	return nil
}

// UpdateRepo changes the repo named name (see Update) and returns it as saved.
func (c *Config) UpdateRepo(name string, change func(*Repo) error) (Repo, error) {
	err := c.Update(func(next *Config) error {
		i := slices.IndexFunc(next.Repos, func(r Repo) bool { return r.Name == name })
		if i < 0 {
			return NotFound{"no repo " + name + " in the config"}
		}
		if err := change(&next.Repos[i]); err != nil {
			return err
		}
		if next.Repos[i].Name != name {
			return Invalid{"a repo's name can't change"}
		}
		return nil
	})
	if err != nil {
		return Repo{}, err
	}
	r, _ := c.Repo(name)
	return r, nil
}

// noOwnInstall is why a tool can't have an install command of the operator's own; "" when it can.
func noOwnInstall(tool string) string {
	switch tool {
	case "docker":
		return "Code Factory installs Docker itself, only when you choose it in a worker's Tools step"
	case "tmux", "git", "gh", "node", "npm", "npx", "claude":
		return "every worker needs it or has it with Node, and Code Factory installs it its own way"
	}
	return ""
}

// ownInstalls are the repo's install commands as they are kept: trimmed, without the blank ones and those for a tool that
// isn't in WorkerTools. An error, Invalid, is one that can't be.
func (r Repo) ownInstalls() (map[string]string, error) {
	var out map[string]string
	for _, tool := range slices.Sorted(maps.Keys(r.WorkerToolInstalls)) {
		command := strings.TrimSpace(strings.ReplaceAll(r.WorkerToolInstalls[tool], "\r\n", "\n"))
		if command == "" || !slices.Contains(r.WorkerTools, tool) {
			continue
		}
		if why := noOwnInstall(tool); why != "" {
			return nil, Invalid{fmt.Sprintf("repo %s: %s can't have an install command: %s", r.Name, tool, why)}
		}
		if strings.ContainsRune(command, 0) {
			return nil, Invalid{fmt.Sprintf("repo %s: the install command for %s has a NUL character, which no shell command can", r.Name, tool)}
		}
		if out == nil {
			out = map[string]string{}
		}
		out[tool] = command
	}
	return out, nil
}

// NotFound is an edit naming a repo the config doesn't have.
type NotFound struct{ Msg string }

func (e NotFound) Error() string { return e.Msg }

// Invalid is an edit the config's checks refuse.
type Invalid struct{ Msg string }

func (e Invalid) Error() string { return e.Msg }

// writeFile saves c to path atomically (a temporary file in the same folder, renamed), readable by its owner only.
func writeFile(path string, c *Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var accountName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// expandHome turns a leading ~/ into the home folder.
func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

// folderKey is how two accounts' config folders (~ expanded) are compared: cleaned, and without regard to case, as
// macOS's disk takes ~/.claude-Work and ~/.claude-work for one folder.
func folderKey(dir string) string {
	return strings.ToLower(filepath.Clean(dir))
}

// isDefaultConfigDir says whether dir (its ~ expanded) is the default account's config folder, ~/.claude: the same
// folder once cleaned, or, where both exist, the same folder on disk (through a symlink, or another letter case on a
// case-insensitive disk such as macOS's).
func isDefaultConfigDir(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(dir) {
		return false
	}
	def := filepath.Join(home, ".claude")
	dir = filepath.Clean(dir)
	if dir == def {
		return true
	}
	fi, err1 := os.Stat(dir)
	defFi, err2 := os.Stat(def)
	return err1 == nil && err2 == nil && os.SameFile(fi, defFi)
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// Load reads the config file at path, fills in defaults and checks it. Update writes it back there.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.normalize(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.path = path
	return &c, nil
}

// Empty is a config with no repos and no accounts, bound to path, which need not exist: the first Update creates
// the file. It is the config code-factory starts with when there is no config file.
func Empty(path string) *Config {
	c := &Config{path: path, Repos: []Repo{}, Accounts: []Account{}}
	_ = c.normalize()
	return c
}

// Path is the config file Load read and Update writes.
func (c *Config) Path() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.path
}

// Reload reads the config file again, as Load does, and swaps what it holds in: the setup screen's Reload, after
// the file was fixed by hand. An error (the file missing, or failing to load) leaves the config as it was.
func (c *Config) Reload() error {
	next, err := Load(c.Path())
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Repos, c.Accounts, c.Claude, c.Remote, c.DefaultAccountUsageCap = next.Repos, next.Accounts, next.Claude, next.Remote, next.DefaultAccountUsageCap
	c.DefaultModel, c.NightHours, c.WallDisplayTheme = next.DefaultModel, next.NightHours, next.WallDisplayTheme
	c.SkipCloseTerminalConfirm = next.SkipCloseTerminalConfirm
	c.Workers, c.MachineSessions, c.MachineImplementers = next.Workers, next.MachineSessions, next.MachineImplementers
	return nil
}

// normalize fills in defaults and checks the config; an error is Invalid.
func (c *Config) normalize() error {
	seen := map[string]bool{}
	folders := map[string]string{} // each account's config folder (folderKey) to its name: one account per folder
	for i := range c.Accounts {
		a := &c.Accounts[i]
		if !accountName.MatchString(a.Name) || a.ConfigDir == "" {
			return Invalid{fmt.Sprintf("account %d needs a name (letters, digits, - and _) and a configDir", i+1)}
		}
		if a.Name == "default" {
			return Invalid{`"default" names the default account (CLAUDE_CONFIG_DIR unset): give this one another name`}
		}
		if seen[a.Name] {
			return Invalid{fmt.Sprintf("two accounts named %q", a.Name)}
		}
		seen[a.Name] = true
		a.ConfigDir = expandHome(a.ConfigDir)
		if isDefaultConfigDir(a.ConfigDir) {
			return Invalid{fmt.Sprintf("account %s: %s is the default account's folder: claude takes it as another login when "+
				"CLAUDE_CONFIG_DIR names it, so run the repo on the default account (leave its account empty) instead of adding a "+
				"named account for it", a.Name, a.ConfigDir)}
		}
		if other, ok := folders[folderKey(a.ConfigDir)]; ok {
			return Invalid{fmt.Sprintf("accounts %s and %s share the config folder %s: one folder holds one login, so give "+
				"each account a folder of its own", other, a.Name, a.ConfigDir)}
		}
		folders[folderKey(a.ConfigDir)] = a.Name
		if err := checkUsageCap(a.UsageCap, accountLabel(a.Name), 0); err != nil {
			return err
		}
	}
	if err := checkUsageCap(c.DefaultAccountUsageCap, accountLabel(""), 0); err != nil {
		return err
	}
	if err := checkModel(c.DefaultModel, "defaultModel"); err != nil {
		return err
	}
	for i := range c.Repos {
		r := &c.Repos[i]
		if !repoName.MatchString(r.Name) {
			return Invalid{fmt.Sprintf("repo %d: name %q isn't owner/name", i+1, r.Name)}
		}
		if !validRepoName(r.Name) {
			return Invalid{fmt.Sprintf("repo %d: name %q isn't one GitHub has", i+1, r.Name)}
		}
		r.Labels = r.Labels.withDefaults()
		if r.SessionsAtOnce < 0 {
			return Invalid{fmt.Sprintf("repo %s: sessionsAtOnce can't be negative", r.Name)}
		}
		if r.SessionsAtOnce == 0 {
			r.SessionsAtOnce = 1
		}
		// 0 stays 0, which GroupSize reads as the default, so a later save doesn't pin the default in the file.
		if r.IssuesPerGroup != 0 {
			if err := checkRange(r.IssuesPerGroup, MaxIssuesPerGroup, "repo "+r.Name+": issues per group"); err != nil {
				return err
			}
		}
		switch r.Merge {
		case "":
			r.Merge = MergeAsk
		case MergeAsk, MergeAuto:
		default:
			return Invalid{fmt.Sprintf("repo %s: merge is %q, not ask or auto", r.Name, r.Merge)}
		}
		if r.AutoRunsOn == nil {
			r.AutoRunsOn = []MachineKind{TheMac}
		}
		if r.cloudToo && slices.ContainsFunc(c.Workers, func(w Worker) bool { return w.Kind() == CloudWorkers }) {
			r.AutoRunsOn = slices.Insert(r.AutoRunsOn, slices.Index(r.AutoRunsOn, MyWorkers)+1, CloudWorkers)
		}
		r.cloudToo = false // a cloud worker added from now on turns nothing on
		if err := r.checkAutoRunsOn(); err != nil {
			return err
		}
		if err := checkModel(r.Model, "repo "+r.Name+": model"); err != nil {
			return err
		}
		installs, err := r.ownInstalls()
		if err != nil {
			return err
		}
		r.WorkerToolInstalls = installs
		r.Folder = expandHome(r.Folder)
		if _, ok := c.account(r.Account); !ok {
			return Invalid{fmt.Sprintf("repo %s: no account named %q", r.Name, r.Account)}
		}
	}
	if err := c.normalizeWorkers(); err != nil {
		return err
	}
	if c.NightHours != nil {
		if err := c.NightHours.normalize(); err != nil {
			return err
		}
	}
	if err := checkDisplayTheme(c.WallDisplayTheme); err != nil {
		return err
	}
	c.Claude = expandHome(c.Claude)
	if c.Claude == "" {
		c.Claude = "claude"
	}
	return c.Remote.normalize()
}

func (l Labels) withDefaults() Labels {
	if l.Ready == "" {
		l.Ready = "ready-for-agent"
	}
	if l.InProgress == "" {
		l.InProgress = "in-progress"
	}
	if l.Triage == "" {
		l.Triage = "needs-triage"
	}
	if l.Human == "" {
		l.Human = "ready-for-human"
	}
	if l.Waiting == "" {
		l.Waiting = "waiting"
	}
	return l
}

// CheckClashes refuses (Invalid) a human or waiting label that is also the ready or in-progress label, or the other of the
// two, empty ones taken as their defaults. GitHub has one label for a name in any case. It is for an edit to call: a file
// saved before these labels may have one of their defaults as its ready label, and must go on loading (Aside).
func (l Labels) CheckClashes() error {
	l = l.withDefaults()
	for _, c := range []struct{ role, name, otherRole, other, why string }{
		{"human", l.Human, "ready", l.Ready, "nothing would be picked"},
		{"human", l.Human, "in-progress", l.InProgress, "each issue a job claims would count as one for a person"},
		{"waiting", l.Waiting, "ready", l.Ready, "nothing would be picked"},
		{"waiting", l.Waiting, "in-progress", l.InProgress, "each issue a job claims would count as one that waits"},
		{"human", l.Human, "waiting", l.Waiting, "nothing would tell the two apart"},
	} {
		if strings.EqualFold(c.name, c.other) {
			return Invalid{fmt.Sprintf("the %s label and the %s label are both %q, so %s: give one of them another name", c.role, c.otherRole, c.name, c.why)}
		}
	}
	return nil
}

// Aside is which of the two labels that keep every job off an issue it has, when has says which labels it carries: "waiting" or
// "human" (waiting when it has both), with the label's name; "" for neither. One that is also the ready label, which only
// a file not saved since can have (CheckClashes), doesn't count, or nothing in the repo would be picked.
// implement-spec leaves tickets out by the same rule.
func (l Labels) Aside(has func(label string) bool) (role, label string) {
	switch counts := func(label string) bool { return !strings.EqualFold(label, l.Ready) && has(label) }; {
	case counts(l.Waiting):
		return AsideWaiting, l.Waiting
	case counts(l.Human):
		return AsideHuman, l.Human
	}
	return "", ""
}

// What Aside says an issue is.
const (
	AsideHuman   = "human"
	AsideWaiting = "waiting"
)

// checkUsageCap refuses a usage cap outside min–100. A config file may leave it 0 (not set: DefaultUsageCap), so
// Load checks from 0; an edit sets one, so it checks from 1.
func checkUsageCap(n int, label string, min int) error {
	if n < min || n > 100 {
		return Invalid{fmt.Sprintf("%s's usage cap is %d%%: it must be from 1 to 100", label, n)}
	}
	return nil
}

// accountLabel is how an error names the account named name ("" the default account).
func accountLabel(name string) string {
	if name == "" {
		return "the default account"
	}
	return "the " + name + " account"
}

// Conflict is an edit that clashes with what the config already holds, such as adding a repo twice.
type Conflict struct{ Msg string }

func (e Conflict) Error() string { return e.Msg }

// AddAccount adds a named account (see Update): a name the config already has is a Conflict; the other checks are
// Load's (the name's pattern, default reserved, a config folder, ~/ expanded).
func (c *Config) AddAccount(a Account) error {
	return c.Update(func(next *Config) error {
		if _, ok := next.account(a.Name); ok && a.Name != "" {
			return Conflict{"there is already an account named " + a.Name}
		}
		next.Accounts = append(next.Accounts, a)
		return nil
	})
}

// AccountEdit is a change to an account: a new name, a new config folder, or a new usage cap (1 to
// 100). Empty or nil fields stay as they are.
type AccountEdit struct {
	NewName   string
	ConfigDir string
	UsageCap  *int
}

// EditAccount changes the account named name (see Update), in one save. The default account ("") can only change its
// usage cap; a cap outside 1–100 is Invalid, naming the account. Renaming one that repos use is a Conflict naming
// them, as is a new name another account has.
func (c *Config) EditAccount(name string, e AccountEdit) error {
	return c.Update(func(next *Config) error {
		if e.UsageCap != nil {
			if err := checkUsageCap(*e.UsageCap, accountLabel(name), 1); err != nil {
				return err
			}
			if name == "" && e.NewName == "" && e.ConfigDir == "" {
				next.DefaultAccountUsageCap = *e.UsageCap
				return nil
			}
		}
		i, err := next.namedAccount(name)
		if err != nil {
			return err
		}
		if e.NewName != "" && e.NewName != name {
			if users := next.usersOf(name); len(users) > 0 {
				return Conflict{"the " + name + " account can't be renamed while " + strings.Join(users, ", ") + " use it"}
			}
			if slices.ContainsFunc(next.Accounts, func(a Account) bool { return a.Name == e.NewName }) {
				return Conflict{"there is already an account named " + e.NewName}
			}
			next.Accounts[i].Name = e.NewName
		}
		if e.ConfigDir != "" {
			next.Accounts[i].ConfigDir = e.ConfigDir
		}
		if e.UsageCap != nil {
			next.Accounts[i].UsageCap = *e.UsageCap
		}
		return nil
	})
}

// RemoveAccount takes the named account out (see Update). The default account can't go; one that repos use is a
// Conflict naming them.
func (c *Config) RemoveAccount(name string) error {
	return c.Update(func(next *Config) error {
		i, err := next.namedAccount(name)
		if err != nil {
			return err
		}
		if users := next.usersOf(name); len(users) > 0 {
			return Conflict{"the " + name + " account can't be removed while " + strings.Join(users, ", ") + " use it"}
		}
		next.Accounts = slices.Delete(next.Accounts, i, i+1)
		return nil
	})
}

// namedAccount is the index of the named account: Invalid for the default account, NotFound for a name the config
// doesn't have.
func (c *Config) namedAccount(name string) (int, error) {
	if name == "" || name == "default" {
		return 0, Invalid{"the default account (CLAUDE_CONFIG_DIR unset) can't be edited or removed"}
	}
	i := slices.IndexFunc(c.Accounts, func(a Account) bool { return a.Name == name })
	if i < 0 {
		return 0, NotFound{"no account named " + name + " in the config"}
	}
	return i, nil
}

// usersOf is the names of the repos whose jobs run on the named account.
func (c *Config) usersOf(name string) []string {
	var out []string
	for _, r := range c.Repos {
		if r.Account == name {
			out = append(out, r.Name)
		}
	}
	return out
}

// LoginFolder is the config folder a sign-in runs with, from dir as the page sends it: its ~ expanded and cleaned,
// and "" (CLAUDE_CONFIG_DIR unset) for none or for the default account's own folder, ~/.claude. An error is Invalid:
// a folder that isn't absolute.
func LoginFolder(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", nil
	}
	dir = expandHome(dir)
	if !filepath.IsAbs(dir) {
		return "", Invalid{"the config folder has to be a full path, such as ~/.claude-work"}
	}
	dir = filepath.Clean(dir)
	if isDefaultConfigDir(dir) {
		return "", nil
	}
	return dir, nil
}
