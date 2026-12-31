package workers

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/workers.ts is generated from
// this file (make gen; ADR 0011).

import "time"

// Readiness is what a worker's readiness check found.
type Readiness struct {
	Status  Status   `json:"status" tstype:"'ready' | 'not-ready' | 'unreachable' | 'asleep'"`
	Missing []string `json:"missing,omitempty"` // Not ready: each missing item, named
	Error   string   `json:"error,omitempty"`   // Unreachable: what ssh said
	Notes   []string `json:"notes,omitempty"`   // advice that isn't a failure, such as a Fly Sprite that can't hold itself awake, or LocalNetworkNote
	// Sprite says the worker's SSH host is a Fly Sprite, which sleeps while it has no jobs.
	Sprite bool `json:"sprite,omitempty"`
	// Warnings are problems that don't keep the worker from taking jobs, such as an account signed in there as
	// another login than here.
	Warnings []string `json:"warnings,omitempty"`
	// Problems is what needs the operator, each once, those that stop jobs first: each of Missing and Warnings, which the
	// CLI prints, as a kind and its parts.
	Problems []Problem `json:"problems,omitempty"`
	// Accounts is each account of the repos that may run on workers, as found on the worker; none when claude isn't there.
	Accounts []AccountCheck `json:"accounts,omitempty"`
	// GitHubLogin is the GitHub login gh is signed in as there: the Mac's console only. "" when it isn't signed in to
	// github.com, and on a cloud worker, whose jobs reach GitHub through a grant.
	GitHubLogin string `json:"githubLogin,omitempty"`
	OS          string `json:"os,omitempty"`   // darwin or linux
	Arch        string `json:"arch,omitempty"` // amd64 or arm64
	CPUs        int    `json:"cpus,omitempty"`
	// Memory is its total memory in bytes, or its container's own limit where that is lower; 0 when it couldn't be read.
	Memory  int64     `json:"memory,omitempty"`
	Checked time.Time `json:"checked"`
	// Home is the worker's home folder, as the check found it; not shown.
	Home string `json:"-"`
	// LastStatus is, while Asleep, what its last check found; "" when none ran.
	LastStatus Status `json:"lastStatus,omitempty" tstype:"'ready' | 'not-ready' | 'unreachable'"`
	// Tools are the repos' tools a worker needs (RepoTools) that the check looked for, each with whether the worker has
	// it.
	Tools map[string]bool `json:"tools,omitempty"`
	// Common are Go and the common commands Code Factory knows (commonTools), looked for on every worker, each with whether
	// it has it. They only inform a repo's settings (ToolChecks): one missing that no repo lists is no problem.
	Common map[string]bool `json:"-"`
	// PackageManager is the one there that Code Factory knows: apt, dnf or brew; "" none.
	PackageManager string `json:"-"`
	// past are accounts found there earlier that no repo on workers uses now: a job started before the change may still
	// run on one.
	past []AccountCheck
	// found is what the check read, which forAccounts makes the rest of; nil when it read nothing.
	found *findings
	// localNetwork: its SSH host is on the local network, and this machine connects to it itself, through no proxy.
	localNetwork bool
	// noCurl: it has no curl, which an install downloads with. noLibatomic: it is an arm64 Linux without the library Node's
	// build for it needs. musl: it is a Linux without glibc, such as Alpine, which nodejs.org's builds don't run on.
	// noBash: it is one of those and has no bash, which Claude Code's installer runs in.
	noCurl, noLibatomic, musl, noBash bool
	// system is how packages can be installed on it; but for root, read only when one is missing.
	system system
	// goNeed is the Go its repos need; nil when none lists go.
	goNeed *InstallGo
	// installs are the operator's own install commands for its repos' tools, by tool.
	installs map[string]ownInstall
	// docker is what was found of Docker; only when a repo needs it.
	docker dockerFound
	// noGhSignIn: a cloud worker's check, which asks for no gh sign-in.
	noGhSignIn bool
	// sshConfig: the ssh config file the alias of a cloud worker, or of one added by its address, is in, which its
	// sign-in and setup commands name with -F; "" for a worker whose alias is in ~/.ssh/config.
	sshConfig string
}

// ToolChecks is what the last checks of the workers a repo may use found of the commands its jobs may need there.
type ToolChecks struct {
	// Have are the commands every one of them has, of the repo's list and the common ones Code Factory knows.
	Have []string `json:"have"`
	// Tools are the commands on the repo's list and those looked for on any of the workers, by name. One that isn't here was
	// looked for on none.
	Tools map[string]ToolCheck `json:"tools"`
}

// ToolCheck is a command on the workers a repo may use. With no list, every one of them has it, or Code Factory has its
// own way to install it there or another repo's install command for it.
type ToolCheck struct {
	// NeedsCommand are the workers that lack it and where Code Factory has no way of its own to install it, nor another
	// repo's install command: it needs one in this repo's settings.
	NeedsCommand []string `json:"needsCommand,omitempty"`
	// NotChecked are the workers whose last check has no answer for it.
	NotChecked []string `json:"notChecked,omitempty"`
	// Differ are the other repos that give different install commands for it, where a worker lacks it: none runs there, not
	// even Code Factory's own, until they give the same.
	Differ []string `json:"differ,omitempty"`
}

// Problem is one thing on a worker that needs the operator, as its kind and the parts the kind has; the page writes the
// sentence.
type Problem struct {
	Kind ProblemKind `json:"kind" tstype:"'check-failed' | 'os' | 'cpu' | 'tool' | 'node' | 'github-sign-in' | 'github-push' | 'keychain' | 'sign-in' | 'first-run' | 'other-login' | 'repo-tools' | 'repo-go' | 'repo-docker' | 'encryption' | 'reads'"`
	// Blocks says the worker takes no jobs because of it; without, it is a warning.
	Blocks bool   `json:"blocks"`
	Text   string `json:"text"` // as the CLI prints it: the item of Missing or of Warnings
	// Account is the account a sign-in, first-run or other-login is about; "" the default account.
	Account string `json:"account,omitempty"`
	// Login and MacLogin are the account's logins on the worker and on the Mac, only the parts that differ: the Mac's
	// console only.
	Login    *Login `json:"login,omitempty"`
	MacLogin *Login `json:"macLogin,omitempty"`
	// Repos are the repos whose jobs don't run on the worker because of it, for a problem that isn't the machine's own: a
	// sign-in, first-run, github-push, repo-tools or repo-docker. For a repo-go, those whose go.mod asks for a newer Go: it holds none back.
	Repos  []string `json:"repos,omitempty"`
	Tools  []string `json:"tools,omitempty"`  // the commands that aren't there
	Need   string   `json:"need,omitempty"`   // the least version of node, or of Go, that will do
	Found  string   `json:"found,omitempty"`  // what is there instead: an OS, a CPU, or node's or Go's version
	Broken bool     `json:"broken,omitempty"` // node is there and doesn't run
	// Docker is, for a repo-docker, why docker can't be used there.
	Docker   DockerState `json:"docker,omitempty" tstype:"'missing' | 'stopped' | 'denied' | 'silent'"`
	Outdated []string    `json:"outdated,omitempty"` // what is outdated on the SSH connection: "key exchange (<its name>)"
	Error    string      `json:"error,omitempty"`    // why the check failed, or, for the Mac's console only, the reads
}

// SetupStep is a step of a worker's setup checklist, decided from its last readiness check (Setup): the page only shows
// it.
type SetupStep struct {
	Step  StepName  `json:"step" tstype:"'connect' | 'repos' | 'tools' | 'github' | 'accounts' | 'capacity'"`
	State StepState `json:"state" tstype:"'done' | 'needs-you' | 'waiting'"`
	// WaitsFor is the earlier step it waits for; "" while waiting is for the machine itself, to be made or checked.
	WaitsFor StepName `json:"waitsFor,omitempty" tstype:"'connect' | 'repos' | 'tools'"`
	// Blocks says that, needing the operator, it keeps the worker from being ready.
	Blocks bool `json:"blocks,omitempty"`
	// Problems are those of the readiness check this step fixes: each is in one step.
	Problems []Problem `json:"problems,omitempty"`
	// Notes are the check's, on the connect step.
	Notes []string `json:"notes,omitempty"`
	// Plan is what installs what the tools step lacks: the Mac's console only.
	Plan *InstallPlan `json:"plan,omitempty"`
	// DockerPlan is Plan with Docker in it too, for an operator who chooses to have Code Factory install it: it is never
	// part of Plan. nil where a repo doesn't need it, or it is the operator's to set up.
	DockerPlan *InstallPlan `json:"dockerPlan,omitempty"`
	// Accounts are, on the accounts step, each account of the repos that may run on workers.
	Accounts []SetupAccount `json:"accounts,omitempty"`
	// Suggested is, on the capacity step, the two numbers suggested from the machine's CPUs and memory (Suggest); nil until
	// a check has read them.
	Suggested *Numbers `json:"suggested,omitempty"`
}

// Numbers are a machine's sessions at once and implementers at once.
type Numbers struct {
	Sessions     int `json:"sessions"`
	Implementers int `json:"implementers"`
}

// JobSuggestion is a change of a worker's implementers at once that the jobs run there suggest (AfterJobs).
type JobSuggestion struct {
	Implementers int `json:"implementers"` // one more than it has, or one fewer
	// Peak is the most of its memory in use while jobs ran there at its numbers, in percent; 0 when it couldn't be read.
	Peak int `json:"peak"`
	// MemoryPaused says it was memory-paused while they ran.
	MemoryPaused bool `json:"memoryPaused,omitempty"`
}

// InstallPlan is what installs what a worker's last check found missing: ordered commands, made by the server. The page
// shows them, and has them run by the plan's ID.
type InstallPlan struct {
	// ID names the plan by what is in it; "" when every command is left to the operator.
	ID       string           `json:"id,omitempty"`
	Commands []InstallCommand `json:"commands"`
	// Root says the worker's user is root, so every command runs as root, with no sudo.
	Root bool `json:"root,omitempty"`
	// Go is the version of Go it installs, and why that one; nil when it installs none.
	Go *InstallGo `json:"go,omitempty"`
	// NeedsCurl says that what is downloaded (Node, Claude Code, Go, and gh or Docker from their own repositories) is left
	// out until the operator has installed curl.
	NeedsCurl bool `json:"needsCurl,omitempty"`
}

// InstallGo is the version of Go the repos that may run on workers need: the highest their go.mod files ask for.
type InstallGo struct {
	Version string   `json:"version"`
	Repos   []string `json:"repos,omitempty"`  // those whose go.mod asks for it; none when none could be read
	Unread  []string `json:"unread,omitempty"` // those that need Go, with no version that could be read in a go.mod
}

// InstallCommand is one command of an install plan.
type InstallCommand struct {
	Tools []string `json:"tools"`           // what it is for
	Repos []string `json:"repos,omitempty"` // those that need it, for repos' tools
	// Own are the repos whose settings give the command, which is then the operator's own; none for one of Code Factory's.
	Own []string `json:"own,omitempty"`
	// Differ are the repos whose settings give different commands for the tool: none is run, and there is no Command.
	Differ []string `json:"differ,omitempty"`
	// Command is what to run on the worker; "" for a repo's tool that Code Factory doesn't know and nobody gave a command
	// for, or that repos give different ones for, and for packages on a machine whose package manager it doesn't know: they
	// are left to the operator.
	Command string `json:"command,omitempty"`
	Sudo    bool   `json:"sudo,omitempty"` // it, or part of it, runs as root through sudo
	// ByOperator says Code Factory doesn't run it: the operator does, on the worker.
	ByOperator bool `json:"byOperator,omitempty"`
	// Guide is the publisher's own install guide, for a machine the command doesn't suit.
	Guide string `json:"guide,omitempty"`
	// DisplayToken says it reads the display token on its standard input, which is the only place that ever is: never in
	// the command, the plan or what is shown of either.
	DisplayToken bool `json:"displayToken,omitempty"`
}

// InstallChoice is what the operator chose of the plans a worker may have.
type InstallChoice string

const (
	InstallTools    InstallChoice = ""       // the tools it lacks, with Docker left to the operator
	InstallDocker   InstallChoice = "docker" // Docker too
	DisplaySetUp    InstallChoice = "set-up" // set up a wall display, or repair the one there
	DisplayRemove   InstallChoice = "remove" // remove the wall display
	DisplaySendLink InstallChoice = "link"   // write the display link again, once it was replaced
)

// InstallPhase is where an install stands.
type InstallPhase string

const (
	InstallStarting InstallPhase = "starting" // the worker is checked again, to see that the plan still fits it
	InstallRunning  InstallPhase = "running"
	InstallChecking InstallPhase = "checking" // its commands have ended: the worker is checked again
	InstallDone     InstallPhase = "done"
	InstallFailed   InstallPhase = "failed" // a command failed, or it was canceled; Error says which
)

// Install is a worker's install, running or the last one that ran.
type Install struct {
	Plan string `json:"plan,omitempty"` // its plan's ID
	// Choice is what the operator chose, which the plan was made for.
	Choice InstallChoice `json:"choice,omitempty" tstype:"'docker' | 'set-up' | 'remove' | 'link'"`
	Phase  InstallPhase  `json:"phase" tstype:"'' | 'starting' | 'running' | 'checking' | 'done' | 'failed'"`
	Runs   []InstallRun  `json:"runs"` // the commands it runs, in order
	Error  string        `json:"error,omitempty"`
	// Missing are the tools the check after it still found missing, or too old.
	Missing []string `json:"missing,omitempty"`
}

// InstallRunState is how far one command of an install is.
type InstallRunState string

const (
	RunWaiting InstallRunState = "waiting"
	RunRunning InstallRunState = "running"
	RunDone    InstallRunState = "done"
	RunFailed  InstallRunState = "failed" // it failed, or was stopped
)

// InstallRun is one command of an install and what it said.
type InstallRun struct {
	Tools   []string        `json:"tools"` // what it is part of installing (InstallCommand)
	Command string          `json:"command"`
	State   InstallRunState `json:"state" tstype:"'waiting' | 'running' | 'done' | 'failed'"`
	Output  string          `json:"output,omitempty"` // the end of it, as plain text
	// DisplayToken says it reads the display token (InstallCommand): done, the worker has the display link.
	DisplayToken bool `json:"displayToken,omitempty"`
}

// SetupAccount is an account's row in the accounts step: what it needs next there.
type SetupAccount struct {
	Name  string           `json:"name"` // "" the default account
	Repos []string         `json:"repos"`
	State SetupAccountStep `json:"state" tstype:"'waiting' | 'sign-in' | 'first-run' | 'ready'"`
}

// Login is a claude.ai login, or the part of one that differs from another.
type Login struct {
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
}

// AccountCheck is what a worker's readiness check found for one account.
type AccountCheck struct {
	Name     string `json:"name"`     // "" the default account
	Dir      string `json:"dir"`      // its config folder on the worker: ~/.claude for the default account
	SignedIn bool   `json:"signedIn"` // signed in to claude.ai there
	// Unchecked says no check has looked at the account there yet: a repo's settings changed since the last one.
	Unchecked bool   `json:"unchecked,omitempty"`
	Login     string `json:"login,omitempty"`
	// Differs is the Mac's login for the account, when the worker's is a different one.
	Differs string `json:"differs,omitempty"`
	// SignIn is the command, run on the Mac, that signs the account in on the worker; while it is signed out, or
	// signed in to another login than here.
	SignIn string `json:"signIn,omitempty"`
	// Setup is the command, run on the Mac, that opens claude in a terminal on the worker to finish its
	// first-run setup there; while the account is signed in but hasn't finished it.
	Setup string `json:"setup,omitempty"`
}

// CapacityPhase is where a capacity test stands.
type CapacityPhase string

const (
	CapacityStarting CapacityPhase = "starting" // the worker is held from jobs and checked
	CapacityRunning  CapacityPhase = "running"
	CapacityEnding   CapacityPhase = "ending" // what it left on the worker is being removed
	CapacityDone     CapacityPhase = "done"
)

// CapacityStop is why a capacity test ended.
type CapacityStop string

const (
	StopMost     CapacityStop = "most"     // the most copies it tries passed
	StopMemory   CapacityStop = "memory"   // too little memory was available
	StopPressure CapacityStop = "pressure" // the worker came under memory pressure
	StopFailed   CapacityStop = "failed"   // a copy failed: Output is what it printed
	StopSlow     CapacityStop = "slow"     // the copies took too long beside one alone
	StopTime     CapacityStop = "time"     // the test's own time was up
	StopCanceled CapacityStop = "canceled"
	StopError    CapacityStop = "error" // it couldn't be run, or go on: Error says why
)

// CapacityTest is a worker's capacity test, running or the last one that ran.
type CapacityTest struct {
	Phase CapacityPhase `json:"phase" tstype:"'' | 'starting' | 'running' | 'ending' | 'done'"`
	// Rounds are the numbers of copies it ran, from 1 up. The last may be running, or be the one it stopped at.
	Rounds []CapacityRound `json:"rounds"`
	// NotStarted is the number of copies it stopped before starting, as the memory available, or its pressure, had no room
	// for them. They are no round.
	NotStarted int          `json:"notStarted,omitempty"`
	Stopped    CapacityStop `json:"stopped,omitempty" tstype:"'most' | 'memory' | 'pressure' | 'failed' | 'slow' | 'time' | 'canceled' | 'error'"`
	Error      string       `json:"error,omitempty"`
	ExitCode   int          `json:"exitCode,omitempty"` // the failed copy's
	Output     string       `json:"output,omitempty"`   // the end of what the failed copy printed, as plain text
	// Suggested are the two numbers it suggests: the last number of copies that passed, split between them. nil when none
	// did, or it was canceled or couldn't go on.
	Suggested *Numbers `json:"suggested,omitempty"`
	// Left is the folder on the worker that couldn't be removed yet: Code Factory tries again.
	Left string `json:"left,omitempty"`
}

// CapacityRound is one number of copies run at once: how long the slowest took, and the most of the machine's memory in
// use meanwhile, by everything on it.
type CapacityRound struct {
	Copies      int     `json:"copies"`
	Seconds     float64 `json:"seconds"` // so far, while it runs
	MemoryUsed  int64   `json:"memoryUsed,omitempty"`
	MemoryTotal int64   `json:"memoryTotal,omitempty"`
	Passed      bool    `json:"passed,omitempty"`
}

// DisplayCheck is what a look at a worker found, for a wall display on its screen.
type DisplayCheck struct {
	Missing  []DisplayProblem `json:"missing"`  // each holds setup back
	Warnings []DisplayProblem `json:"warnings"` // these don't
	// Address is the wall display's address, without its token, that the worker reaches the Mac by; "" when none answers.
	Address string `json:"address,omitempty"`
	// Plan sets the wall display up, or repairs the one there; nil while anything is missing.
	Plan *InstallPlan `json:"plan,omitempty"`
}

// DisplayProblem is one thing a wall display needs that isn't there, and the step that fixes it.
type DisplayProblem struct {
	Kind string `json:"kind" tstype:"'lan' | 'token' | 'os' | 'desktop' | 'session' | 'autologin' | 'chromium' | 'curl' | 'screen' | 'reach' | 'blanking'"`
	Text string `json:"text"`
	Fix  string `json:"fix"`
}

// DisplayState is how a worker's wall display is now.
type DisplayState struct {
	// Browser is open, waiting while the Mac hasn't answered the worker yet, or closed.
	Browser string `json:"browser" tstype:"'open' | 'waiting' | 'closed'"`
	// LastRead is when that machine last read the wall display's summary; none since code-factory started.
	LastRead time.Time `json:"lastRead,omitzero"`
}
