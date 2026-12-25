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
	// Accounts is each account the repos use, as found on the worker; none when claude isn't there.
	Accounts []AccountCheck `json:"accounts,omitempty"`
	OS       string         `json:"os,omitempty"`   // darwin or linux
	Arch     string         `json:"arch,omitempty"` // amd64 or arm64
	CPUs     int            `json:"cpus,omitempty"`
	Checked  time.Time      `json:"checked"`
	// Home is the worker's home folder, as the check found it; not shown.
	Home string `json:"-"`
	// LastStatus is, while Asleep, what its last check found; "" when none ran.
	LastStatus Status `json:"lastStatus,omitempty" tstype:"'ready' | 'not-ready' | 'unreachable'"`
	// Tools are the repos' tools a worker needs (RepoTools) that the check looked for, each with whether the worker has
	// it.
	Tools map[string]bool `json:"tools,omitempty"`
	// localNetwork: its SSH host is on the local network, and this machine connects to it itself, through no proxy.
	localNetwork bool
	// noGhSignIn: a cloud worker's check, which asks for no gh sign-in.
	noGhSignIn bool
	// sshConfig: the ssh config file a cloud worker's alias is in, which its sign-in and setup commands name
	// with -F; "" for a self-run worker, whose alias is in ~/.ssh/config.
	sshConfig string
}

// AccountCheck is what a worker's readiness check found for one account.
type AccountCheck struct {
	Name     string `json:"name"`     // "" the default account
	Dir      string `json:"dir"`      // its config folder on the worker: ~/.claude for the default account
	SignedIn bool   `json:"signedIn"` // signed in to claude.ai there
	Login    string `json:"login,omitempty"`
	// Differs is the Mac's login for the account, when the worker's is a different one.
	Differs string `json:"differs,omitempty"`
	// SignIn is the command, run on the Mac, that signs the account in on the worker; while it is signed out, or
	// signed in to another login than here.
	SignIn string `json:"signIn,omitempty"`
	// Setup is the command, run on the Mac, that opens claude in a terminal on the worker to finish its
	// first-run setup there; while the account is signed in but hasn't finished it.
	Setup string `json:"setup,omitempty"`
}
