package server

// The types the console's API sends and decodes, as JSON. web/src/generated/server.ts is generated from this file
// (make gen; ADR 0011): a field without omitempty is required there, and a tstype tag gives a field the console reads
// as one of a few values its TypeScript type.

import (
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/scheduler"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/update"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// State is everything the page shows. It must never carry a secret (a token, an enrollment code, a passkey session): it
// is gzipped and polled, and holds text strangers write (issue titles), so whoever watches the encrypted traffic could
// work a secret in it out from the answers' sizes (BREACH).
type State struct {
	// AnsweredAt is the Mac's own time, so a time elapsed is right on a device whose clock is off.
	AnsweredAt string `json:"answeredAt"`
	// Config is whether a config is loaded (setup.go); with none, everything else is empty and the page shows setup.
	Config ConfigStatus `json:"config"`
	// Repos are sorted by owner/name with letter case ignored (config.ReposByName), not in the config's order:
	// the console's views list them as they come.
	Repos []RepoState `json:"repos"`
	Jobs  []Job       `json:"jobs"` // every job but the dismissed ones
	// Terminals are the blank terminals open now (terminals.go): not jobs, listed apart from them.
	Terminals []BlankTerminal `json:"terminals"`
	// UnknownWindows are windows in code-factory's tmux session that no running job owns: shown, never touched.
	// null when tmux couldn't be read (not the same as none: the page keeps the windows it had).
	UnknownWindows []Window   `json:"unknownWindows" tstype:"Window[] | null"`
	NeedsYou       []NeedsYou `json:"needsYou"` // every job and Claude terminal waiting on you (needsyou.go)
	// UpNext is the next item of each repo that has one in its queue as last read, those with Auto on first: the same
	// items as the wall display's summary, without its limit (display.go).
	UpNext []DisplayNext `json:"upNext"`
	Paused bool          `json:"paused"` // the global Pause: nothing starts by itself
	// AutoHeld: every machine is held back, by a memory pause (MemoryPausedOn) or, for the Mac, by being slow (MacSlow), so
	// Auto starts nothing new in any repo; running jobs carry on and Start by hand still works. Never a pause on a repo.
	AutoHeld bool `json:"autoHeld"`
	// MemoryPausedOn are the machines memory-paused now ("" the Mac, else a worker's alias): Auto places
	// nothing new on them, and the other machines carry on.
	MemoryPausedOn []string `json:"memoryPausedOn,omitempty"`
	// MacTesting: the Mac is running a capacity test, so no job or terminal starts there until it ends.
	MacTesting bool `json:"macTesting,omitempty"`
	// MacSlow: the Mac is slow, its tmux answering late (package slowness). Running jobs carry on, and Auto places nothing new there.
	MacSlow bool `json:"macSlow,omitempty"`
	// QueuesReadAt is when the last pass (the refresh, or the refresh icon's) finished reading the queues from GitHub;
	// none before the first.
	QueuesReadAt string `json:"queuesReadAt,omitempty"`
	// Estimate sums the estimates of the repos with Auto on and those with Auto off that have a typical job length; none when
	// no repo counts (auto.go).
	Estimate *GlobalEstimate `json:"estimate,omitempty"`
	// Accounts: the default account first, then the named ones; each with its plan, login and usage (config.go).
	Accounts []Account `json:"accounts"`
	// DefaultModel is the default model, which a repo with no model of its own follows (config.GlobalModel).
	DefaultModel string `json:"defaultModel" tstype:"'opus' | 'sonnet'"`
	// SkipCloseTerminalConfirm: closing a terminal doesn't ask first (config.SkipCloseTerminalConfirm).
	SkipCloseTerminalConfirm bool `json:"skipCloseTerminalConfirm,omitempty"`
	// CanChooseFolder: this server can show the folder picker (POST /api/choose-folder), as on macOS.
	CanChooseFolder bool   `json:"canChooseFolder"`
	Version         string `json:"version"` // code-factory's version
	// Update is the update check and the upgrade, as GET /api/version answers them (update.go): the page's banner.
	Update VersionInfo `json:"update"`
	// Remote is remote access as this device sees it: the Remote chip, the remote link, the terminal (remote.go).
	Remote RemoteStatus `json:"remote"`
	// GuideSeen: the getting-started guide was seen; until it is, the page opens on it once a config is loaded.
	GuideSeen bool `json:"guideSeen"`
	// OpenAtLogin: the setup wizard offers Open at login (the server runs inside Code Factory.app, and this is this
	// machine's console).
	OpenAtLogin bool `json:"openAtLogin,omitempty"`
	// Machine is the Mac's resource use, read for this state; none when it can't be read (resources.go).
	Machine *resources.Machine `json:"machine,omitempty"`
	// WorkerMachines are each ready worker's resource use as last sampled in the background, in the config's order;
	// a worker not sampled yet has none (resources.go).
	WorkerMachines []WorkerMachine `json:"workerMachines,omitempty"`
	// WorkerHealth is each worker's kind and how it is, in the config's order, as the wall display's summary says it
	// (display.go); none without workers.
	WorkerHealth []WorkerHealth `json:"workerHealth,omitempty"`
}

// RepoState is one repo as the page shows it.
type RepoState struct {
	// Its config, as its panel edits it: name, folder, account ("" is the default account; jobs started from now
	// run on it), sessions at once, only assigned to me, label names, skip labels and Merge (config.go).
	RepoConfig `tstype:",extends"`
	Queue      []QueueItem    `json:"queue"`
	Held       []tracker.Held `json:"held"`            // issues held out of its groups, and why
	Skipped    []tracker.Item `json:"skipped"`         // items the operator skipped, for Unskip
	Error      string         `json:"error,omitempty"` // why its queue couldn't be read
	// LimitedUntil is set while GitHub limits requests, for every repo at once: when code-factory asks it again. Until then
	// no queue or pull request is read from GitHub, and nothing that needs one starts. What is shown is then the last queue
	// that was read, with its open pull requests, and QueueReadAt when that was; none when it never was since code-factory
	// started. Once the wait is over, QueueReadAt without LimitedUntil says that the queue is being read again. Error is for
	// any other reason.
	LimitedUntil string `json:"limitedUntil,omitempty"`
	QueueReadAt  string `json:"queueReadAt,omitempty"`
	// QueueReading: its queue was never read yet, and is being read from GitHub (a repo just added); Queue, Held
	// and MissingLabels are empty until it lands.
	QueueReading bool `json:"queueReading"`
	// Cloning: a start on the Mac is making its own clone there, which can take minutes; every start there waits for it.
	Cloning bool `json:"cloning,omitempty"`
	// MissingLabels are its configured labels GitHub hasn't got, each with a Create button (labels.go).
	MissingLabels []tracker.MissingLabel `json:"missingLabels"`
	// Triage is its triage queue: the open issues with its triage label, oldest first, each with its open
	// terminal's id, if any. While its queue isn't read (being read, or Error), only the issues with an open triage
	// terminal, untitled (openIssues). Not work left, and Auto never starts any of it.
	Triage []ListedIssue `json:"triage"`
	// Human and Waiting are its human and its waiting issues, oldest first: every open issue with the label, but one with
	// both only in Waiting. While its queue isn't read, only the issues with an open explain
	// terminal, in the list that was opened from, untitled (openIssues). Not work left, and no job starts on any of them.
	Human   []ListedIssue `json:"human"`
	Waiting []ListedIssue `json:"waiting"`
	// PullRequests are its open pull requests, newest first, read with its queue but on their own: PullRequestsError is
	// why they couldn't be read, which leaves the queue alone, as the queue's Error leaves them. While they aren't
	// read (being read, or that error), only those with an open review terminal, by number and branch. Not work left, and
	// Auto never starts any of it.
	PullRequests      []OpenPullRequest `json:"pullRequests"`
	PullRequestsError string            `json:"pullRequestsError,omitempty"`
	// Auto, its sessions at once, the slots its jobs hold now, and why Auto is paused (auto.go).
	Auto      bool    `json:"auto"`
	SlotsHeld int     `json:"slotsHeld"`
	Pauses    []Pause `json:"pauses"`
	// Machines are the machines its jobs could start on, the Mac first, each with why it can't take one now and
	// Auto's pick marked: Start by hand offers them (scheduler.Machines).
	Machines []scheduler.Machine `json:"machines"`
	// WaitingForWorker is what its card says while the Mac is off for Auto and its jobs wait for a worker, with why for
	// each of the kinds that are on, or that nothing can start with none (scheduler.WaitingForWorker). Empty otherwise.
	WaitingForWorker string `json:"waitingForWorker,omitempty"`
	// Estimate is its finish estimate (auto.go): with Auto on, its Auto rate and work left; with Auto off, its typical
	// job length over its running jobs, as while Auto is paused and jobs run, or while those have all the work left.
	Estimate *RepoEstimate `json:"estimate,omitempty"`
	// ToolChecks is what its workers have of the commands its jobs need there, for its settings; nil with no workers.
	ToolChecks *workers.ToolChecks `json:"toolChecks,omitempty"`
	// AppMissing is the note its worker setting shows when the config has a cloud worker and the Code Factory GitHub
	// App isn't installed on it: its jobs stay off cloud workers. nil otherwise, and while signed out.
	AppMissing *AppMissing `json:"appMissing,omitempty"`
}

// AppMissing says the Code Factory GitHub App isn't installed on a repo, with the address that installs it.
type AppMissing struct {
	InstallURL string `json:"installUrl,omitempty"`
}

// QueueItem is one item of a repo's queue, and the job Auto waits on before it starts the item again
// (scheduler.WaitsOn): its last job ended with no pull request, and none of its issues has changed since. Empty when
// Auto doesn't wait on it.
type QueueItem struct {
	tracker.Item   `tstype:",extends"`
	WaitsForChange string `json:"waitsForChange,omitempty"`
	// Settling: it is a spec whose newest open ticket was created under 5 minutes ago (tracker.Item.Settling), so more
	// may be on the way. Auto leaves it alone until then; Start by hand doesn't wait.
	Settling bool `json:"settling,omitempty"`
}

// ListedIssue is one issue of a repo's triage queue, or one of its human or waiting issues, and the id of the issue's
// terminal while one is open, with whether that terminal waits on you.
type ListedIssue struct {
	Number   int    `json:"number"`
	Title    string `json:"title"`
	Terminal string `json:"terminal,omitempty"`
	NeedsYou bool   `json:"needsYou,omitempty"`
	// Mine: the login gh is signed in as on the Mac opened it or is assigned to it.
	Mine bool `json:"mine,omitempty"`
	// CreatedAt is when it was opened, which orders the issues of several repos; left out while its queue isn't read.
	CreatedAt time.Time `json:"createdAt,omitzero"`
}

// OpenPullRequest is one of a repo's open pull requests, the id of the running job that has it, if any, and the id of its
// review terminal while one is open, with whether that terminal waits on you.
type OpenPullRequest struct {
	tracker.PullRequest `tstype:",extends"`
	Job                 string `json:"job,omitempty"`
	Terminal            string `json:"terminal,omitempty"`
	NeedsYou            bool   `json:"needsYou,omitempty"`
}

// Job is a job as the page sees it: the state file's, without its hook token or tmux ids.
type Job struct {
	ID        string `json:"id"`
	Repo      string `json:"repo"`
	Kind      string `json:"kind" tstype:"'spec' | 'issues'"`
	Numbers   []int  `json:"numbers"`
	Name      string `json:"name"`
	Title     string `json:"title"` // its spec's or first issue's title, or Name for a job recorded without one
	Account   string `json:"account"`
	Worker    string `json:"worker,omitempty"` // the worker its session runs on; empty: the Mac
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	Worktree  string `json:"worktree,omitempty"`
	Branch    string `json:"branch,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Started   string `json:"started"`
	Waiting   string `json:"waiting,omitempty"`  // in needs you: what waits on you
	WaitKind  string `json:"waitKind,omitempty"` // in needs you: what kind of wait (state.Job's WaitKind)
	Since     string `json:"since,omitempty"`    // when its status last changed
	PR        int    `json:"pr,omitempty"`       // its pull request
	PRURL     string `json:"prUrl,omitempty"`
	PRDraft   bool   `json:"prDraft,omitempty"` // it was a draft when the open pull requests were last read
	// Note is, after the merge, whether its worktree was removed or kept, and on a job ended with nothing to build, why.
	Note string `json:"note,omitempty"`
	// Notice is what to know about the commit its branch started at (a fetch that failed, local commits left out),
	// and about its Node (its repo's .nvmrc asks for one that isn't installed). Information only: not in Needs you.
	Notice string `json:"notice,omitempty"`
	// What its status means (state.Status), so the page needn't know the statuses: a failed job (failed, or a stuck
	// merge); a running session (its terminal and Stop); in Needs you; the Merge click applies.
	Failed     bool `json:"failed"`
	Live       bool `json:"live"`
	WaitsOnYou bool `json:"waitsOnYou"`
	CanMerge   bool `json:"canMerge"`
	// CanResume: Resume applies: it failed or was stopped, and had a session (state.Job.CanResume).
	CanResume bool `json:"canResume"`
	// NothingToBuild: it waits for you because its session says there is nothing to build: End job applies in place of
	// Stop and, when Built has issues, Close, which closes them.
	NothingToBuild bool  `json:"nothingToBuild,omitempty"`
	Built          []int `json:"built,omitempty"`
	// Resources is its session's process tree's resource use; none without a live process (resources.go).
	Resources *resources.Use `json:"resources,omitempty"`
	// Unreachable is since when its worker can't be reached: the job is kept, and caught up with once the
	// worker is back. Not in Needs you.
	Unreachable string `json:"unreachable,omitempty"`
	// NotResponding: its screen can't be read, so its status may be old; none while it can, and while Unreachable.
	NotResponding *NotResponding `json:"notResponding,omitempty"`
}

// NotResponding marks a job or terminal whose screen can't be read now. It isn't a status, and isn't saved.
type NotResponding struct {
	// LastRead is when its screen was last read; none when it wasn't since code-factory started.
	LastRead string `json:"lastRead,omitempty"`
}

// RepoConfig is a repo's config as the page edits it (Auto is in RepoState, from the state file).
type RepoConfig struct {
	Name string `json:"name"`
	// Folder is the folder the operator gave; "" when the repo uses its own clone.
	Folder string `json:"folder"`
	// CloneFolder is where its own clone is on the Mac, or would be: there may be none yet.
	CloneFolder      string        `json:"cloneFolder"`
	Account          string        `json:"account"`
	SessionsAtOnce   int           `json:"sessionsAtOnce"`
	IssuesPerGroup   int           `json:"issuesPerGroup"`
	OnlyAssignedToMe bool          `json:"onlyAssignedToMe"`
	Labels           config.Labels `json:"labels"`
	SkipLabels       []string      `json:"skipLabels"`
	Merge            string        `json:"merge" tstype:"'ask' | 'auto'"`
	// AutoRunsOn is Where jobs run: the kinds of machine Auto starts its jobs on, in the order it tries them, at least one
	// (ADR 0007). A kind that isn't in it is off.
	AutoRunsOn []config.MachineKind `json:"autoRunsOn" tstype:"('mac' | 'my-workers' | 'cloud-workers')[]"`
	// NeverUseWorkers keeps its jobs and terminals off workers, those started by hand too; AutoRunsOn is then the Mac alone.
	NeverUseWorkers bool `json:"neverUseWorkers"`
	// WorkerTools are the commands a worker needs for its jobs; none is [].
	WorkerTools []string `json:"workerTools"`
	// WorkerToolInstalls are the operator's own install commands for some of them, by the command's name; none is {}. A
	// remote device sees them and can't change them.
	WorkerToolInstalls map[string]string `json:"workerToolInstalls"`
	// Model is the model its sessions start with; "" follows State.DefaultModel.
	Model string `json:"model" tstype:"'' | 'opus' | 'sonnet'"`
}

// Account is an account as the page shows it: never its email or organization.
type Account struct {
	Name        string        `json:"name"` // "" is the default account
	ConfigDir   string        `json:"configDir,omitempty"`
	Checked     bool          `json:"checked"` // false until its first check
	Error       string        `json:"error,omitempty"`
	LoggedIn    bool          `json:"loggedIn"`
	Plan        string        `json:"plan,omitempty"`
	LoginEndsAt string        `json:"loginEndsAt,omitempty"`
	Usage       []UsageWindow `json:"usage"`
	NoCap       bool          `json:"noCap"`    // no rate_limits from the status line yet: nothing caps Auto
	UsageCap    int           `json:"usageCap"` // the percentage of either window at which Auto pauses
	Capped      string        `json:"capped,omitempty"`
	LoginEnded  string        `json:"loginEnded,omitempty"` // why it can't start jobs for want of a login: Auto pauses
	SignIn      string        `json:"signIn,omitempty"`     // why the console offers Sign in for it (SignInNeeded)
	// Setup is why it can't start jobs for want of claude's first-run setup, with the command that finishes it
	// (SetupNeeded): Auto pauses.
	Setup string `json:"setup,omitempty"`
}

// UsageWindow is one usage window: five_hour or seven_day.
type UsageWindow struct {
	Window         string  `json:"window"`
	UsedPercentage float64 `json:"usedPercentage"`
	ResetsAt       string  `json:"resetsAt"`
}

// RepoEdit is POST /api/repo: the repo named Name, with the fields given changed. A field left out stays as it is.
// Every edit goes through config.UpdateRepo, which checks it and saves the config file; it applies to jobs started
// after it. Auto has its own switch (POST /api/auto), kept in the state file.
type RepoEdit struct {
	Name   string  `json:"name"`
	Folder *string `json:"folder,omitempty"` // a checkout of the same repo
	// OwnClone true has the repo use its own clone in place of a folder: it goes with no Folder. A Folder alone is the way
	// back. Neither makes a clone or deletes anything, and what runs stays where it started.
	OwnClone         *bool                 `json:"ownClone,omitempty"`
	Account          *string               `json:"account,omitempty"` // "" is the default account
	SessionsAtOnce   *int                  `json:"sessionsAtOnce,omitempty"`
	IssuesPerGroup   *int                  `json:"issuesPerGroup,omitempty"`
	OnlyAssignedToMe *bool                 `json:"onlyAssignedToMe,omitempty"`
	Labels           *config.Labels        `json:"labels,omitempty"` // an empty name is its default
	SkipLabels       *[]string             `json:"skipLabels,omitempty"`
	Merge            *string               `json:"merge,omitempty" tstype:"'ask' | 'auto'"`
	AutoRunsOn       *[]config.MachineKind `json:"autoRunsOn,omitempty" tstype:"('mac' | 'my-workers' | 'cloud-workers')[]"`
	// NeverUseWorkers can't be on with an AutoRunsOn that has workers: an edit that would leave both is refused.
	NeverUseWorkers *bool `json:"neverUseWorkers,omitempty"`
	// WorkerTools are the commands a worker needs for its jobs: each a command's name; empty asks for nothing.
	WorkerTools *[]string `json:"workerTools,omitempty"`
	// WorkerToolInstalls are all the repo's install commands, by the name of the command each installs, which is on the
	// list: they replace those saved, and a blank one is none. A command taken off the list loses its own without this. Only
	// the Mac's console sends it: a remote device's edit that has it at all is refused whole (ADR 0009).
	WorkerToolInstalls *map[string]string `json:"workerToolInstalls,omitempty"`
	Model              *string            `json:"model,omitempty" tstype:"'' | 'opus' | 'sonnet'"` // "" follows the default model
}

// RepoAdd is the Add repo dialog: POST /api/repos. It has the repo's Name or its Folder, one of the two. A new repo
// starts with Auto off and Merge set to Ask, and the default label names.
type RepoAdd struct {
	// Name is the repo on GitHub: owner/name, a link to it, or its HTTPS or SSH clone address. It is saved under the name
	// GitHub gives it, with no folder, so it uses its own clone.
	Name string `json:"name,omitempty"`
	// Folder is a checkout of the repo on the Mac, whose owner/name is its GitHub remote's.
	// Only the Mac's console sends it: a remote device's request that has it at all is refused whole (ADR 0009).
	Folder           *string `json:"folder,omitempty"`
	SessionsAtOnce   int     `json:"sessionsAtOnce"` // 0 is 1
	IssuesPerGroup   int     `json:"issuesPerGroup"` // 0 is config.DefaultIssuesPerGroup
	Account          string  `json:"account"`        // "" is the default account
	OnlyAssignedToMe bool    `json:"onlyAssignedToMe"`
}

// folder is the folder given, "" for none.
func (a RepoAdd) folder() string {
	if a.Folder == nil {
		return ""
	}
	return *a.Folder
}

// GitHubRepo is a repo gh's sign-in on the Mac can push to, as GET /api/github-repos lists them for Add repo: its
// owner/name on GitHub, and whether the config already has it.
type GitHubRepo struct {
	Name  string `json:"name"`
	Added bool   `json:"added"`
}

// ConfigStatus is whether code-factory has a config: Status is loaded, missing or invalid; an invalid one has the
// file's Path and the Error loading it gave.
type ConfigStatus struct {
	Status string `json:"status" tstype:"'loaded' | 'missing' | 'invalid'"`
	Error  string `json:"error,omitempty"`
	Path   string `json:"path,omitempty"`
}

// Setup is Finish setup: POST /api/setup, the setup wizard's named accounts (none when the step is skipped)
// and its first repo, as the Add repo dialog has it.
type Setup struct {
	Accounts []config.Account `json:"accounts"`
	Repo     RepoAdd          `json:"repo"`
	// StartFresh is the setup screen's confirmed Start fresh: Finish replaces a config file that failed to load. The
	// console sends it only then: a pointer, so the console's type has it optional.
	StartFresh *bool `json:"startFresh"`
	// OpenAtLogin is the wizard's Open Code Factory at login box, sent only when the wizard offers it (OpenAtLogin).
	OpenAtLogin *bool `json:"openAtLogin"`
	// SessionsAtOnce (0: no cap) and ImplementersAtOnce (0: the default) are the Mac's own numbers; one left out is
	// the default.
	SessionsAtOnce     *int `json:"sessionsAtOnce"`
	ImplementersAtOnce *int `json:"implementersAtOnce"`
}

// MacSuggestion is the sessions and implementers at once suggested for the Mac, and what that is based on ("8 CPUs and
// 16 GB of memory"); empty when its CPUs or memory can't be read. The setup wizard fills its last step in with it.
type MacSuggestion struct {
	Suggested     *workers.Numbers `json:"suggested,omitempty"`
	SuggestedFrom string           `json:"suggestedFrom,omitempty"`
}

// Pause is one reason a repo's Auto starts nothing for now, as the page shows it.
type Pause struct {
	Kind   string `json:"kind"` // scheduler.PauseFailedJobs, PauseUsageCap, PauseLogin or PauseSetup
	Reason string `json:"reason"`
	Since  string `json:"since"`
}

// RepoEstimate is a repo's finish estimate (internal/estimate), as the page shows it: with Auto on, from its Auto rate
// and work left; with Auto off (AutoOff), from its typical job length and its running jobs, as with PausedRunning and
// RunningOnly.
type RepoEstimate struct {
	AutoOff       bool     `json:"autoOff,omitempty"`                                                                      // Auto is off: JobLength, not Rate, and WorkLeft only the live jobs' issues
	Rate          *float64 `json:"rate,omitempty"`                                                                         // Auto on: issues merged per hour of busy time; none before a merge
	JobLength     *int64   `json:"jobLength,omitempty"`                                                                    // Auto off: the typical job length in seconds; none before a merge
	WorkLeft      int      `json:"workLeft"`                                                                               // the queue's unskipped issues and those of jobs not merged yet (Auto off: only the latter)
	Held          int      `json:"held"`                                                                                   // held issues: shown as +N held, not in the estimate
	PausedRunning bool     `json:"pausedRunning,omitempty"`                                                                // Auto is on but paused, and Finish is only its running jobs'
	RunningOnly   bool     `json:"runningOnly,omitempty"`                                                                  // Auto is on, not paused, its running jobs have all the work left, and Finish is theirs, not the rate's
	Finish        string   `json:"finish,omitempty"`                                                                       // the finish estimate; none when Why says why not
	Why           string   `json:"why,omitempty" tstype:"'not-yet' | 'paused' | 'queue-empty' | 'no-history' | 'no-jobs'"` // not-yet, paused (with no finish of running jobs) or queue-empty; with Auto off no-history or no-jobs
}

// GlobalEstimate is the estimate over the repos with Auto on and those with Auto off that have a typical job length.
type GlobalEstimate struct {
	Rate          *float64 `json:"rate,omitempty"`                                                                         // the sum of the rates of the Auto-on repos with work left; none when none has one
	Finish        string   `json:"finish,omitempty"`                                                                       // the latest of the repos' finishes
	NotEstimated  int      `json:"notEstimated"`                                                                           // repos with Auto on, not paused, and no rate or finish yet
	NoRate        int      `json:"noRate"`                                                                                 // repos with Auto on, not paused, and no rate yet, whose running jobs have all the work left: in Finish, counted apart
	PausedRunning int      `json:"pausedRunning"`                                                                          // paused repos with Auto on and running jobs: in Finish for those only, counted apart
	Paused        int      `json:"paused"`                                                                                 // repos with Auto on and work left that pauses hold, with no finish: not in Finish
	AutoOff       int      `json:"autoOff"`                                                                                // repos with Auto off and a typical job length: in Finish, counted apart
	Why           string   `json:"why,omitempty" tstype:"'not-yet' | 'paused' | 'queue-empty' | 'no-history' | 'no-jobs'"` // not-yet, paused (the global Pause, or every machine held back), queue-empty or no-jobs
}

// Guide is GET /api/guide.
type Guide struct {
	Accounts []GuideAccount `json:"accounts"`
	Repos    []GuideRepo    `json:"repos"`
}

// GuideAccount is one account in the checklist: the default one (no name, ~/.claude) first, then the named ones.
type GuideAccount struct {
	Name      string `json:"name"`
	ConfigDir string `json:"configDir,omitempty"` // a named account's config folder
	Installed bool   `json:"installed"`           // mattpocock-skills is installed in it
}

// GuideRepo is one repo in the checklist.
type GuideRepo struct {
	Name string `json:"name"`
	// Folder is its folder on the Mac; OwnClone: Code Factory's own clone, which may not be made yet.
	Folder   string `json:"folder"`
	OwnClone bool   `json:"ownClone,omitempty"`
	// SetUp: its checkout on the Mac, or its default branch on GitHub when there is none, has
	// docs/agents/issue-tracker.md and docs/agents/triage-labels.md (/setup-matt-pocock-skills writes them).
	SetUp bool `json:"setUp"`
	// MissingLabels are the missing-label check's (labels.go), with its Create button; Error says why its labels
	// couldn't be read.
	MissingLabels []tracker.MissingLabel `json:"missingLabels"`
	Error         string                 `json:"error,omitempty"`
}

// NeedsYou is one entry of the Needs you list: a job or a Claude terminal waiting on you, and why: a prompt or a question
// in its session, or, for a job, what its session stopped to ask you, a pull request waiting for your Merge click, a stuck
// merge or nothing to build.
type NeedsYou struct {
	// One of the two: the job's id, or the blank terminal's.
	Job      string `json:"job,omitempty"`
	Terminal string `json:"terminal,omitempty"`
	Name     string `json:"name"`
	Repo     string `json:"repo"`
	Why      string `json:"why"`
	Since    string `json:"since,omitempty"`
	// WaitKind is the job's or terminal's (state.Job's WaitKind); Note, when there is one, is what to know before answering.
	WaitKind string `json:"waitKind,omitempty"`
	Note     string `json:"note,omitempty"`
}

// Window is a tmux window as the page lists it.
type Window struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Dead bool   `json:"dead"`
	// Worker is the worker the window is on; none for the Mac.
	Worker string `json:"worker,omitempty"`
}

// BlankTerminal is a blank terminal as the page lists it: not a job (state.Terminal, without its tmux ids).
type BlankTerminal struct {
	ID   string `json:"id"`
	Repo string `json:"repo"`
	Kind string `json:"kind" tstype:"'shell' | 'claude'"`
	Name string `json:"name"`
	// Title is that of the issue or pull request it is for, as its repo's queue was last read; Name when it is for none, or
	// for one whose title isn't known.
	Title   string `json:"title"`
	Created string `json:"created"`
	// Issue is the issue a triage terminal (its session started with /triage <issue>) or an explain terminal (it started by
	// explaining the issue) is for; 0: a plain one.
	Issue int `json:"issue,omitempty"`
	// PullRequest is the pull request a review terminal is for (its session started by reviewing it); 0: none.
	PullRequest int `json:"pullRequest,omitempty"`
	// Merged is whether that pull request has merged, and CanMerge whether the Merge click applies now: it is open, from a
	// branch in the repo itself, and the session is idle.
	Merged   bool `json:"merged,omitempty"`
	CanMerge bool `json:"canMerge,omitempty"`
	// Worker is the worker it runs on, by its alias; none for this machine. Unreachable is since when that worker
	// can't be reached: the terminal is kept, not dropped.
	Worker      string `json:"worker,omitempty"`
	Unreachable string `json:"unreachable,omitempty"`
	// NotResponding: a Claude terminal's screen can't be read, so what it waits on may be old; none while it can, and
	// while Unreachable.
	NotResponding *NotResponding `json:"notResponding,omitempty"`
	// Notice is what to know about the commit a Claude terminal's branch started at (a fetch that failed, local commits
	// left out), then why a triage terminal's issue wasn't assigned to you, in a repo set to only assigned to me.
	// Information only: not in Needs you.
	Notice string `json:"notice,omitempty"`
	// Waiting is what a Claude terminal waits on you for, WaitKind what kind of wait and WaitSince since when; none
	// while it doesn't wait.
	Waiting   string `json:"waiting,omitempty"`
	WaitKind  string `json:"waitKind,omitempty"`
	WaitSince string `json:"waitSince,omitempty"`
	// Resources is its pane's process tree's resource use; none without a live process (resources.go).
	Resources *resources.Use `json:"resources,omitempty"`
}

// VersionInfo is the update check as the page sees it (GET /api/version, and the state's update): the running
// version, the latest release the last check found and its page, whether it's newer, whether this install can
// upgrade from the page (a cask install, on this machine's console), the command to upgrade by hand, and where an
// upgrade stands.
type VersionInfo struct {
	Current   string         `json:"current"`
	Latest    string         `json:"latest,omitempty"`
	URL       string         `json:"url,omitempty"`
	Newer     bool           `json:"newer"`
	Updatable bool           `json:"updatable"`
	Command   string         `json:"command"`
	Upgrade   update.Upgrade `json:"upgrade"`
}

// RemoteStatus is remote access as the page shows it: the banner's level on every device, and whether this device
// is a remote one (no remote link here) and may open the live terminal.
type RemoteStatus struct {
	Level    string `json:"level"`    // the level that is on, such as LAN; "" when remote access is off
	Remote   bool   `json:"remote"`   // this page came through the remote listener
	Terminal bool   `json:"terminal"` // the live terminal works on this device
	// Internet is whether a public level listens (the Internet level, or the Relay level: publichost.go), on this
	// machine's console only: it offers the passkeys.
	Internet bool `json:"internet"`
	// Push is whether this device may turn on push notifications: it came through the Internet level or the Relay
	// level (ADR 0008, ADR 0012).
	Push bool `json:"push"`
	// CloudAvailable is whether Code Factory Cloud has an address (config.Relay.CloudAvailable): without one the page
	// doesn't mention it, or the Relay level.
	CloudAvailable bool `json:"cloudAvailable"`
	// CloudAccountPage is, on a remote device while the Mac holds a Code Factory Cloud token, the account's page there:
	// all its Cloud tab has. The token isn't checked, so one revoked there still counts until its next use. The Mac's console reads GET /api/cloud instead, which a remote device can't.
	CloudAccountPage string `json:"cloudAccountPage,omitempty"`
}

// RemoteSettings are what the console's Remote access section edits.
type RemoteSettings struct {
	Level         string `json:"level"`      // config.LevelOff, LevelLAN, LevelInternet, LevelLANInternet, LevelRelay or LevelLANRelay
	Hostname      string `json:"hostname"`   // the Internet hostname, alone
	Port          int    `json:"port"`       // the Internet port, the public one; 0 is 443
	ListenPort    int    `json:"listenPort"` // the port this machine listens on; 0 is Port
	CertFile      string `json:"certFile"`   // both or neither: neither is Let's Encrypt, or behind a tunnel one Code Factory makes
	KeyFile       string `json:"keyFile"`
	AllowTerminal bool   `json:"allowTerminal"`
	// TrustForwardedFor: the Internet level listens on loopback only and takes the client address from
	// X-Forwarded-For, for a tunnel on this machine.
	TrustForwardedFor bool `json:"trustForwardedFor"`
}

// RemoteChange is a change to remote access worked out from the settings asked for: the whole remote block it writes,
// and what to tell whoever confirms it.
type RemoteChange struct {
	ID   string         `json:"id"`
	From RemoteSettings `json:"from"`
	To   RemoteSettings `json:"to"`
	// Remote is the whole remote block confirming writes, and Base the one the change was worked out from:
	// confirming checks it is still the one held. The pending change's file has them; the console's answers zero
	// them, so its type leaves them out.
	Remote config.Remote `json:"remote" tstype:"-"`
	Base   config.Remote `json:"base" tstype:"-"`
	// FirstSetup: `code-factory remote setup`'s first Internet hostname, which also turns on LAN + Internet. A change from
	// the console has the level chosen there.
	FirstSetup bool `json:"-"`
	// Display is a change to the display token, the settings staying as they are: DisplayCreate or DisplayReplace; ""
	// for a change of the settings.
	Display string `json:"display,omitempty" tstype:"'create' | 'replace'"`
	// PasskeyWarning says how many passkeys stop signing in ("" when none do): the hostname or the port changes.
	PasskeyWarning string    `json:"passkeyWarning,omitempty"`
	Expires        time.Time `json:"expires,omitzero"`
}

// RemoteAccess is GET /api/remote-access: the settings, whether this device may edit them (this machine's
// console only), the change waiting for confirmation, how many passkeys the Internet hostname has, how many approved
// ones the public level's hostname has (none offers Add a passkey), whether a public level listens (the Internet
// level or the Relay level), why a level didn't start, and an address one that started left out. A remote device gets the read-only view alone (remoteView).
type RemoteAccess struct {
	Settings RemoteSettings `json:"settings"`
	// OwnCert says the Internet level serves its own certificate files, whose paths a remote device isn't given.
	OwnCert          bool   `json:"ownCert"`
	CanEdit          bool   `json:"canEdit"`
	Pending          any    `json:"pending" tstype:"RemoteChange | PendingElsewhere | null"` // *RemoteChange on this machine, *PendingElsewhere on a remote device
	Passkeys         int    `json:"passkeys"`
	ApprovedPasskeys int    `json:"approvedPasskeys"`
	Internet         bool   `json:"internet"`
	Error            string `json:"error,omitempty"`
	// Notice says an address a level that started left out (::1 without IPv6), or that the tunnel must be restarted for a
	// new CA (Listener.Notice).
	Notice string `json:"notice,omitempty"`
	// TunnelIngress is the entry for cloudflared's ingress list, for the Internet level behind a tunnel with the
	// certificate Code Factory makes, with {hostname} and {port} (the port on the Mac) for the console to fill in. It
	// names a path, so only this machine's console gets it.
	TunnelIngress string `json:"tunnelIngress,omitempty"`
	// DisplayTokenMade is when the display token was made, none while there isn't one. The token itself is never here:
	// only the display link's page has it (display.go).
	DisplayTokenMade time.Time `json:"displayTokenMade,omitzero"`
	// OldDisplays are the workers whose wall display still has a display link from before this one, which can be sent the
	// new one: the Mac's console only.
	OldDisplays []string `json:"oldDisplays,omitempty"`
	// NightHours are when the wall displays may be dimmed, none while they are off: the Mac's console only.
	NightHours *config.NightHours `json:"nightHours,omitempty"`
	// DisplayTheme is whether the wall displays are light, dark, or each as its device is: the Mac's console only.
	DisplayTheme string `json:"displayTheme,omitempty" tstype:"'device' | 'light' | 'dark'"`
	// Relay is the Relay level's status: its State is "" while the level is off.
	Relay RelayStatus `json:"relay"`
	// RelayQR is the QR code, as SVG, of the relay link (https://<Relay.Hostname>), while the Relay level has a relay
	// hostname; "" otherwise.
	RelayQR string `json:"relayQr,omitempty"`
}

// NightHoursEdit is POST /api/night-hours: night hours on or off. On with neither time sets the default hours.
type NightHoursEdit struct {
	On   bool   `json:"on"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// DisplayThemeEdit is POST /api/display-theme: the theme of every wall display.
type DisplayThemeEdit struct {
	Theme string `json:"theme" tstype:"'device' | 'light' | 'dark'"`
}

// The Relay level's states (RelayStatus.State).
const (
	RelayConnected    = "connected"    // the relay tunnel is open: devices reach the console at the relay hostname
	RelayReconnecting = "reconnecting" // the tunnel dropped or didn't open, and the Mac tries again; Error says why
	RelayDown         = "down"         // Code Factory Cloud refuses it (Code says why) until the account is put right
)

// RelayStatus is the Relay level's one status, which the console's Remote access settings, the menu bar and
// `code-factory remote status` all show: connected; reconnecting, with the last error; or down, with Code Factory
// Cloud's reason. State is "" while the Relay level is off.
type RelayStatus struct {
	State string `json:"state" tstype:"\"\" | \"connected\" | \"reconnecting\" | \"down\""`
	// Error is the last error while reconnecting, and the reason, a sentence to show, while down.
	Error string `json:"error,omitempty"`
	// Code is Code Factory Cloud's code for the reason it is down: signed_out, no_relay, subscription_lapsed or
	// hostname_off.
	Code string `json:"code,omitempty"`
	// Hostname is the relay hostname it serves, once it has served one.
	Hostname string `json:"hostname,omitempty"`
}

// PendingElsewhere is the pending change as a remote device sees it: that one waits, and until when, never what it
// changes.
type PendingElsewhere struct {
	Expires time.Time `json:"expires,omitzero"`
}

// WorkerMachine is a worker's resource use, as last sampled: its machine's figures (none when they couldn't be
// read) and when.
type WorkerMachine struct {
	Worker  string             `json:"worker"`
	Machine *resources.Machine `json:"machine,omitempty"`
	Sampled string             `json:"sampled"`
}

// WorkerHealth is a worker as every device sees it: its kind, for its icon, and whether it can take jobs, from its last
// readiness check, in DisplayWorker's four words.
type WorkerHealth struct {
	Worker string `json:"worker"`
	Kind   string `json:"kind" tstype:"'cloud' | 'own'"` // a cloud worker, or the operator's own (workerKind)
	Health string `json:"health" tstype:"'ok' | 'problem' | 'checking' | 'setting-up'"`
	// UsageCents is a cloud worker's usage this month, in US cents, as last read from Code Factory Cloud: left out while it
	// isn't known, which isn't the same as 0, and for the operator's own workers.
	UsageCents *int64 `json:"usageCents,omitempty"`
}

// Workers is GET /api/workers: Settings' Workers section, the workers and the Mac's own caps, whether this device may
// edit them, and the ssh hosts offered to add.
type Workers struct {
	CanEdit                   bool         `json:"canEdit"`               // this machine's console
	MachineSessionsAtOnce     int          `json:"machineSessionsAtOnce"` // 0: no cap
	MachineImplementersAtOnce int          `json:"machineImplementersAtOnce"`
	Mac                       MacView      `json:"mac"`
	Workers                   []WorkerView `json:"workers"`
	Aliases                   []string     `json:"aliases"` // the Hosts in ~/.ssh/config, offered to add (this machine only)
	// Cloud is what the Code Factory Cloud account allows for cloud workers: the Mac's console only, and only
	// while it is signed in. Add cloud worker is offered with it.
	Cloud *CloudWorkers `json:"cloud,omitempty"`
	// Repos are every repo with where its jobs run, which a setup's Repos step edits (POST /api/repo): it covers every worker.
	Repos []WorkerRepo `json:"repos"`
}

// WorkerRepo is a repo in a worker's setup.
type WorkerRepo struct {
	Name       string               `json:"name"`
	AutoRunsOn []config.MachineKind `json:"autoRunsOn" tstype:"('mac' | 'my-workers' | 'cloud-workers')[]"` // as RepoConfig's
}

// MacView is the Mac's own line in the list of machines: its OS and CPU, named as a worker's readiness check names
// them, its live jobs, and the numbers suggested for it (the Mac's console only).
type MacView struct {
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	CPUs          int      `json:"cpus"`
	Jobs          []string `json:"jobs"`
	MacSuggestion `tstype:",extends"`
}

// CloudWorkers is whether the Code Factory Cloud account includes cloud workers, and how many it may have at once;
// Error says why the account couldn't be read.
type CloudWorkers struct {
	Included bool   `json:"included"`
	Limit    int    `json:"limit"`
	Error    string `json:"error,omitempty"`
}

// WorkerView is a worker as Settings shows it.
type WorkerView struct {
	Alias              string             `json:"alias"`
	SessionsAtOnce     int                `json:"sessionsAtOnce"`
	ImplementersAtOnce int                `json:"implementersAtOnce"`
	Readiness          *workers.Readiness `json:"readiness,omitempty"` // none until its first check ends
	Jobs               []string           `json:"jobs"`                // its live jobs: while it has any, it can't be removed
	// Cloud says it is a cloud worker, which Code Factory Cloud runs; Remove deletes it there.
	Cloud bool `json:"cloud,omitempty"`
	// State is, after Add cloud worker, creating while Code Factory Cloud makes it and checking while its readiness
	// check runs; failed (Error says why) when it wasn't made. "" once its readiness is in.
	State string `json:"state,omitempty" tstype:"'creating' | 'checking' | 'failed'"`
	Error string `json:"error,omitempty"`
	// Unavailable says why a cloud worker takes no job now: this Mac signed out of Code Factory Cloud, the
	// account not including cloud workers, or its spend cap reached. "" when it can.
	Unavailable string `json:"unavailable,omitempty"`
	// UsageCents is a cloud worker's usage this month, as WorkerHealth's.
	UsageCents *int64 `json:"usageCents,omitempty"`
	// SettingUp says its setup isn't finished, so it takes no jobs; CanFinish that it is ready, so Finish is offered.
	SettingUp bool `json:"settingUp,omitempty"`
	CanFinish bool `json:"canFinish,omitempty"`
	// AfterJobs is the change of its implementers at once that the jobs run there suggest, to accept (POST /api/worker) or
	// dismiss: the Mac's console only, and never for a cloud worker.
	AfterJobs *workers.JobSuggestion `json:"afterJobs,omitempty"`
	// WallDisplay says a wall display is on its screen: set-up, unfinished when no setup has gone through, or old-link
	// once the display link was replaced or revoked. The Mac's console only; "" when there is none.
	WallDisplay string `json:"wallDisplay,omitempty" tstype:"'set-up' | 'unfinished' | 'old-link'"`
	// Setup are its setup checklist's steps in order, for a worker being set up and for one to repair.
	Setup []workers.SetupStep `json:"setup"`
}

// WorkerConnect is POST /api/worker/connect's answer, for a machine added by its address. The request without a host key
// reads it: confirm, with HostKey to send back once the operator has confirmed its Fingerprint. With it, the machine is
// connected to and becomes a worker: connected, with its readiness check. Any other outcome adds nothing, and Text says
// why.
type WorkerConnect struct {
	// Outcome is alias when the name is a Host in the operator's ~/.ssh/config, which can be added as it is, and otherwise
	// as workers.ConnectProblem has it.
	Outcome string `json:"outcome" tstype:"'confirm' | 'connected' | 'alias' | 'no-answer' | 'key-refused' | 'host-key-changed' | 'unsupported' | 'failed'"`
	Text    string `json:"text,omitempty"`
	HostKey string `json:"hostKey,omitempty"`
	// KeyType is the host key's type as ssh-keygen names it, such as ED25519.
	KeyType     string `json:"keyType,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	// Commands are what the operator runs in a terminal on the Mac, in order, to put their key on the machine: key-refused.
	Commands []string           `json:"commands,omitempty"`
	Check    *workers.Readiness `json:"check,omitempty"`
}

// Passkey is a passkey as the console lists it: never its credential.
type Passkey struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Address  string       `json:"address"`
	Hostname string       `json:"hostname"`
	Added    time.Time    `json:"added"`
	LastUsed time.Time    `json:"lastUsed,omitzero"`
	Approved bool         `json:"approved"`
	Current  bool         `json:"current"` // made for the Internet hostname set now: else it no longer signs in
	Push     []PushDevice `json:"push"`    // its devices that get push notifications (ADR 0008)
}

// PushDevice is a device that gets push notifications, as the console lists it under its passkey: its short name and
// when it turned them on, never its subscription's endpoint or keys. Both are empty for a subscription made before
// they were kept.
type PushDevice struct {
	Device string    `json:"device,omitempty"`
	Added  time.Time `json:"added,omitzero"`
}

// RepoAdded is the answer to Add repo (POST /api/repos) and Finish setup (POST /api/setup): the repo as its config
// has it, and why Open at login couldn't be set, when Finish setup asked for it and that failed (setup still finished).
type RepoAdded struct {
	Repo             RepoConfig `json:"repo"`
	OpenAtLoginError string     `json:"openAtLoginError,omitempty"`
}

// AccountEdit is POST /api/account: the account named Name, with a new name, a new config folder or a new
// usage cap. A field left out stays as it is.
type AccountEdit struct {
	Name      string  `json:"name"`
	NewName   string  `json:"newName,omitempty"`
	ConfigDir *string `json:"configDir,omitempty"`
	UsageCap  *int    `json:"usageCap,omitempty"`
}

// Passkeys is GET /api/passkeys: the Internet hostname set now, and every passkey, pending ones too.
type Passkeys struct {
	Hostname string    `json:"hostname"`
	Passkeys []Passkey `json:"passkeys"`
}

// Enrollment is an enrollment link (POST /api/passkeys/enroll): single-use, until Expires, with its QR code as SVG.
type Enrollment struct {
	Link    string    `json:"link"`
	QR      string    `json:"qr"`
	Expires time.Time `json:"expires"`
}

// PushStatus is GET /api/push: the public key a browser subscribes with, and whether this browser's notifications
// are on.
type PushStatus struct {
	PublicKey string `json:"publicKey"`
	On        bool   `json:"on"`
}

// PushSubscription is POST /api/push/subscribe: a browser's push subscription, as PushSubscription.toJSON gives it.
type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// CloudStatus is the Mac's Cloud tab in Settings (GET /api/cloud; cloud.go): whether this Mac is
// signed in, to which account, and a sign-in under way. Never sent to a remote device, which gets the account page's
// address alone (RemoteStatus.CloudAccountPage).
type CloudStatus struct {
	SignedIn bool `json:"signedIn"`
	// Account is the account signed in to, when Code Factory Cloud answered; Error says why it didn't.
	Account *CloudAccount `json:"account,omitempty"`
	Error   string        `json:"error,omitempty"`
	// AccountPage is the account's page on Code Factory Cloud: subscribe, change the plan or cancel there.
	AccountPage string `json:"accountPage"`
	// MacName is, signed out, what the account will list this Mac as: the name the pending sign-in sent, else the one a
	// sign-in would send. Left out when there is none, and once signed in.
	MacName string `json:"macName,omitempty"`
	// SignIn is the last sign-in started from the console, until it signs in.
	SignIn *CloudSignIn `json:"signIn,omitempty"`
}

// CloudAccount is a Code Factory Cloud account: its GitHub login and ID, and whether it includes the relay, with its
// relay hostname when it does.
type CloudAccount struct {
	Login         string `json:"login"`
	ID            int64  `json:"id"`
	Relay         bool   `json:"relay"`
	RelayHostname string `json:"relayHostname,omitempty"`
	// Workers is whether it includes cloud workers, and WorkerLimit how many it may have at once.
	Workers     bool `json:"workers,omitempty"`
	WorkerLimit int  `json:"workerLimit,omitempty"`
	// SpendCapCents is the monthly spend cap on cloud workers, UsageCents what they used this month, both in US cents;
	// SpendCapReached says no new job starts on them. The cap is changed on the account page.
	SpendCapCents   int64 `json:"spendCapCents,omitempty"`
	UsageCents      int64 `json:"usageCents,omitempty"`
	SpendCapReached bool  `json:"spendCapReached,omitempty"`
	// App is the Code Factory GitHub App: whether it is installed, on which repos, and its install address.
	App *CloudApp `json:"app,omitempty"`
}

// CloudApp is the Code Factory GitHub App as the account says: cloud workers' jobs reach GitHub only through it, so
// a repo runs on them only where it is installed.
type CloudApp struct {
	Installed  bool     `json:"installed"`
	Repos      []string `json:"repos"`
	InstallURL string   `json:"installUrl,omitempty"`
}

// CloudSignIn is a device-flow sign-in started from the console: pending while the operator enters UserCode at
// VerificationURI on GitHub; denied, expired or failed (with Error) when it ended without signing in.
type CloudSignIn struct {
	State           string `json:"state"`
	UserCode        string `json:"userCode,omitempty"`
	VerificationURI string `json:"verificationUri,omitempty"`
	Error           string `json:"error,omitempty"`
}

// Display is GET /api/display: everything the wall display shows, and nothing it doesn't (display.go). Each list holds
// only the rows there is room for, its count all there are. While NeedsYou has an entry it takes the place of Running,
// Failed and UpNext, so those are empty then and only their counts go out. It never carries a session's text, an id, a
// folder, a branch, an account's plan or email, an error or a token.
type Display struct {
	// AnsweredAt is the Mac's own time, with its zone, so a display whose clock or zone is off still says when.
	AnsweredAt string `json:"answeredAt"`
	// Dimmed is whether to be dimmed now, the same for every display (nighthours.go).
	Dimmed bool `json:"dimmed"`
	// Theme is whether to be light, dark, or as the device is, the same for every display (displaytheme.go).
	Theme string `json:"theme" tstype:"'device' | 'light' | 'dark'"`
	// Page names the built display page this Code Factory serves: a display left open loads itself again when it
	// changes, after an update.
	Page          string        `json:"page"`
	NeedsYou      []DisplayWait `json:"needsYou"` // the longest waiting first
	NeedsYouCount int           `json:"needsYouCount"`
	Running       []DisplayJob  `json:"running"` // the running jobs that don't wait on you
	RunningCount  int           `json:"runningCount"`
	// Finish is the finish estimate over all repos, the console's own (GlobalEstimate), with the Mac's zone. Left out when
	// there is none.
	Finish      string           `json:"finish,omitempty"`
	Failed      []DisplayFailure `json:"failed"` // the failed jobs not in Needs you and not dismissed, the newest first
	FailedCount int              `json:"failedCount"`
	// UpNext is the next item of each repo that has one, those with Auto on first.
	UpNext      []DisplayNext `json:"upNext"`
	UpNextCount int           `json:"upNextCount"`
	// AutoPaused: the global Pause, or every machine being held back, holds Auto in every repo.
	AutoPaused   bool             `json:"autoPaused"`
	Accounts     []DisplayAccount `json:"accounts"`
	AccountCount int              `json:"accountCount"`
	Workers      []DisplayWorker  `json:"workers"`
	WorkerCount  int              `json:"workerCount"`
	Mac          *DisplayFigures  `json:"mac,omitempty"`   // the Mac's own figures; none where they can't be read
	Graph        *DisplayGraph    `json:"graph,omitempty"` // only for a display on a worker's own screen
}

// DisplayFigures is a machine's CPU and memory used now, in percent of all it has. CPU is left out until it is known.
type DisplayFigures struct {
	CPU    *int   `json:"cpu,omitempty"`
	Memory int    `json:"memory"`
	Level  string `json:"level,omitempty" tstype:"'warn' | 'critical'"` // as resources.Machine's
}

// DisplayGraph is the last half hour of the worker the asking display is on: a point for each 30 seconds, the oldest
// first and the last one now, each the average in percent, null where there were no figures.
type DisplayGraph struct {
	Worker string `json:"worker"`
	CPU    []*int `json:"cpu" tstype:"(number | null)[]"`
	Memory []*int `json:"memory" tstype:"(number | null)[]"`
}

// DisplayWait is one entry of Needs you on the wall display.
type DisplayWait struct {
	Repo        string `json:"repo"`
	Numbers     []int  `json:"numbers"` // its spec or issues; empty for a terminal opened for none
	PullRequest int    `json:"pullRequest,omitempty"`
	Title       string `json:"title"`
	// Wait is what kind of wait it is: the display has its own words for each, never the session's.
	Wait    string `json:"wait" tstype:"'permission' | 'question' | 'input' | 'screen' | 'trust' | 'setup' | 'merge' | 'merge-stuck' | 'stalled' | 'nothing-to-build' | 'other'"`
	Seconds int64  `json:"seconds"` // how long it has waited
}

// DisplayJob is a running job on the wall display.
type DisplayJob struct {
	Repo        string `json:"repo"`
	Numbers     []int  `json:"numbers"`
	Title       string `json:"title"`
	Worker      string `json:"worker,omitempty"`                              // the worker it runs on; none for the Mac
	WorkerKind  string `json:"workerKind,omitempty" tstype:"'cloud' | 'own'"` // as WorkerHealth's; none for the Mac, or a worker no longer in the config
	Status      string `json:"status"`                                        // state.Status, which the display words as the console does
	Seconds     int64  `json:"seconds"`                                       // since it started
	Unreachable bool   `json:"unreachable,omitempty"`
}

// DisplayFailure is a failed job on the wall display: never why.
type DisplayFailure struct {
	Repo  string `json:"repo"`
	Title string `json:"title"`
}

// DisplayNext is a repo's next queue item, on the wall display and in the console's Overview.
type DisplayNext struct {
	Repo    string `json:"repo"`
	Numbers []int  `json:"numbers"`
	Title   string `json:"title"`
	Auto    string `json:"auto" tstype:"'on' | 'off' | 'paused'"`
}

// DisplayAccount is an account on the wall display: its name ("" the default account) and what is left of each usage
// window, in percent; no windows while its usage isn't known.
type DisplayAccount struct {
	Name string        `json:"name"`
	Left []DisplayLeft `json:"left"`
}

// DisplayLeft is what is left of one usage window: five_hour or seven_day.
type DisplayLeft struct {
	Window  string `json:"window"`
	Percent int    `json:"percent"`
}

// DisplayWorker is a worker on the wall display: ok when it can take a job, asleep or not, checking until its first
// readiness check ends, and setting-up until its setup is finished. A worker with no current figures has none.
type DisplayWorker struct {
	Name    string          `json:"name"`
	Kind    string          `json:"kind" tstype:"'cloud' | 'own'"` // as WorkerHealth's
	Health  string          `json:"health" tstype:"'ok' | 'problem' | 'checking' | 'setting-up'"`
	Figures *DisplayFigures `json:"figures,omitempty"`
	// UsageCents is a cloud worker's usage this month, as WorkerHealth's.
	UsageCents *int64 `json:"usageCents,omitempty"`
}

// DisplayLinksSent is POST /api/display-link/send's answer: the workers whose wall display has the new link, and those it
// couldn't be sent to.
type DisplayLinksSent struct {
	Sent   []string          `json:"sent"`
	Failed []DisplayLinkFail `json:"failed"`
}

// DisplayLinkFail is a worker the display link couldn't be sent to, and why.
type DisplayLinkFail struct {
	Worker string `json:"worker"`
	Error  string `json:"error"`
}
