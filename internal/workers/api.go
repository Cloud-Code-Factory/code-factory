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
	GitHubLogin string    `json:"githubLogin,omitempty"`
	OS          string    `json:"os,omitempty"`   // darwin or linux
	Arch        string    `json:"arch,omitempty"` // amd64 or arm64
	CPUs        int       `json:"cpus,omitempty"`
	Checked     time.Time `json:"checked"`
	// Home is the worker's home folder, as the check found it; not shown.
	Home string `json:"-"`
	// LastStatus is, while Asleep, what its last check found; "" when none ran.
	LastStatus Status `json:"lastStatus,omitempty" tstype:"'ready' | 'not-ready' | 'unreachable'"`
	// Tools are the repos' tools a worker needs (RepoTools) that the check looked for, each with whether the worker has
	// it.
	Tools map[string]bool `json:"tools,omitempty"`
	// past are accounts found there earlier that no repo on workers uses now: a job started before the change may still
	// run on one.
	past []AccountCheck
	// found is what the check read, which forAccounts makes the rest of; nil when it read nothing.
	found *findings
	// localNetwork: its SSH host is on the local network, and this machine connects to it itself, through no proxy.
	localNetwork bool
	// noGhSignIn: a cloud worker's check, which asks for no gh sign-in.
	noGhSignIn bool
	// sshConfig: the ssh config file the alias of a cloud worker, or of one added by its address, is in, which its
	// sign-in and setup commands name with -F; "" for a worker whose alias is in ~/.ssh/config.
	sshConfig string
}

// Problem is one thing on a worker that needs the operator, as its kind and the parts the kind has; the page writes the
// sentence.
type Problem struct {
	Kind ProblemKind `json:"kind" tstype:"'check-failed' | 'os' | 'cpu' | 'tool' | 'node' | 'github-sign-in' | 'github-push' | 'keychain' | 'sign-in' | 'first-run' | 'other-login' | 'repo-tools' | 'encryption'"`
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
	// sign-in, first-run, github-push or repo-tools.
	Repos    []string `json:"repos,omitempty"`
	Tools    []string `json:"tools,omitempty"`    // the commands that aren't there
	Need     string   `json:"need,omitempty"`     // the least version of node that will do
	Found    string   `json:"found,omitempty"`    // what is there instead: an OS, a CPU or node's version
	Broken   bool     `json:"broken,omitempty"`   // node is there and doesn't run
	Outdated []string `json:"outdated,omitempty"` // what is outdated on the SSH connection: "key exchange (<its name>)"
	Error    string   `json:"error,omitempty"`    // why the check failed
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
	// ByHand is how to install on the machine what the tools step lacks: the Mac's console only.
	ByHand []HandInstall `json:"byHand,omitempty"`
	// Accounts are, on the accounts step, each account of the repos that may run on workers.
	Accounts []SetupAccount `json:"accounts,omitempty"`
}

// HandInstall is how the operator installs some of what a worker lacks.
type HandInstall struct {
	Tools []string `json:"tools"`
	// Command is what to run on the worker; "" for a repo's tool, which Code Factory doesn't know.
	Command string `json:"command,omitempty"`
	// Guide is the publisher's own install guide, for a machine the command doesn't suit.
	Guide string `json:"guide,omitempty"`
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
