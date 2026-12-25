package workers

import (
	"fmt"
	"slices"
	"strings"
)

// A worker's setup checklist: which steps it has, and the state of each. Nothing of it is saved. It is worked out each
// time from the last readiness check and the config, so it resumes where it stopped and repairs a worker the same way.

// StepName names a step of the checklist.
type StepName string

const (
	StepConnect  StepName = "connect"
	StepRepos    StepName = "repos"
	StepTools    StepName = "tools"
	StepGitHub   StepName = "github"
	StepAccounts StepName = "accounts"
	StepCapacity StepName = "capacity"
)

// StepState is how far a step is.
type StepState string

const (
	StepDone     StepState = "done"
	StepNeedsYou StepState = "needs-you"
	StepWaiting  StepState = "waiting" // for an earlier step (SetupStep.WaitsFor), or for the machine to be made or checked
)

// SetupAccountStep is what an account needs next on a worker.
type SetupAccountStep string

const (
	AccountWaiting  SetupAccountStep = "waiting" // it can't be told yet
	AccountSignIn   SetupAccountStep = "sign-in"
	AccountFirstRun SetupAccountStep = "first-run"
	AccountReady    SetupAccountStep = "ready"
)

// Setup is what a worker's checklist is worked out from.
type Setup struct {
	Last     *Readiness // its last readiness check, as the device asking may see it; nil when none ran
	Cloud    bool       // a cloud worker, whose jobs reach GitHub through a grant: it has no GitHub step
	Making   bool       // a cloud worker being made, or in its first check
	Failed   bool       // a cloud worker that couldn't be made
	Accounts []Account  // the accounts of the repos that may run on workers (AccountsOf)
	Remote   bool       // for a remote device, which is given no commands
}

// stepOf is the step that fixes each kind of problem. One it doesn't name, a new one, is the connect step's.
var stepOf = map[ProblemKind]StepName{
	ProblemTool: StepTools, ProblemNode: StepTools, ProblemRepoTools: StepTools,
	ProblemGitHubSignIn: StepGitHub, ProblemGitHubPush: StepGitHub,
	ProblemKeychain: StepAccounts, ProblemSignIn: StepAccounts, ProblemFirstRun: StepAccounts, ProblemOtherLogin: StepAccounts,
}

// status is what the last check found: an asleep Sprite's is its last one's, "" when none ran.
func (s Setup) status() Status {
	switch {
	case s.Last == nil:
		return ""
	case s.Last.Status == Asleep:
		return s.Last.LastStatus
	}
	return s.Last.Status
}

// Ready says whether the worker's setup may be finished: its last check found it ready.
func (s Setup) Ready() bool { return !s.Making && !s.Failed && s.status() == Ready }

// Steps are the checklist's steps, in order.
func (s Setup) Steps() []SetupStep {
	connect := s.connect()
	steps := []SetupStep{connect, s.repos()}
	for _, name := range []StepName{StepTools, StepGitHub, StepAccounts, StepCapacity} {
		if name == StepGitHub && s.Cloud {
			continue
		}
		var step SetupStep
		switch name {
		case StepTools:
			step = s.tools()
		case StepGitHub:
			step = s.gitHub()
		case StepAccounts:
			step = s.accounts()
		case StepCapacity:
			step = SetupStep{Step: StepCapacity, State: StepDone} // its two numbers always have a value
		}
		if connect.State != StepDone {
			step.State, step.WaitsFor, step.Blocks = StepWaiting, StepConnect, false
		}
		steps = append(steps, step)
	}
	return steps
}

// step is the step with its problems, which decide its state: it is done without any that needs the operator.
func (s Setup) step(name StepName) SetupStep {
	step := SetupStep{Step: name, State: StepDone}
	if s.Last == nil {
		return step
	}
	for _, p := range s.Last.Problems {
		of, ok := stepOf[p.Kind]
		if !ok {
			of = StepConnect
		}
		if of != name {
			continue
		}
		step.Problems = append(step.Problems, p)
		if p.Kind != ProblemEncryption { // advice: it keeps no job off the worker
			step.State = StepNeedsYou
		}
		step.Blocks = step.Blocks || p.Blocks
	}
	return step
}

func (step SetupStep) waitingFor(earlier StepName) SetupStep {
	step.State, step.WaitsFor, step.Blocks = StepWaiting, earlier, false
	return step
}

func (s Setup) connect() SetupStep {
	step := s.step(StepConnect)
	if s.Last != nil {
		step.Notes = slices.DeleteFunc(slices.Clone(s.Last.Notes), func(n string) bool { return n == NoReposNote }) // the repos step says it
	}
	switch status := s.status(); {
	case s.Failed, status == Unreachable:
		step.State, step.Blocks = StepNeedsYou, true
	case s.Making, s.Last == nil:
		return step.waitingFor("")
	case status == "":
		step.State = StepNeedsYou // asleep and never checked: only Check again does that
	}
	return step
}

func (s Setup) repos() SetupStep {
	step := SetupStep{Step: StepRepos, State: StepDone}
	if len(s.Accounts) == 0 {
		step.State = StepNeedsYou
	}
	return step
}

func (s Setup) tools() SetupStep {
	step := s.step(StepTools)
	if !s.Remote && s.Last != nil && s.Last.OS != "" {
		step.ByHand = byHand(s.Last.OS, s.Last.Arch, step.Problems)
	}
	return step
}

func (s Setup) gitHub() SetupStep {
	if s.lacks("gh") {
		return s.step(StepGitHub).waitingFor(StepTools)
	}
	return s.step(StepGitHub)
}

func (s Setup) accounts() SetupStep {
	step := s.step(StepAccounts)
	noClaude := s.lacks("claude")
	for _, a := range s.Accounts {
		row := SetupAccount{Name: a.Name, Repos: append([]string{}, a.Repos...), State: s.accountState(a.Name, step.Problems)}
		if row.State == AccountWaiting && step.State == StepDone {
			step.State = StepWaiting // for the check that looks at it
		}
		step.Accounts = append(step.Accounts, row)
	}
	switch {
	case len(s.Accounts) == 0:
		return step.waitingFor(StepRepos)
	case noClaude:
		return step.waitingFor(StepTools)
	}
	return step
}

func (s Setup) accountState(name string, problems []Problem) SetupAccountStep {
	if s.Last == nil {
		return AccountWaiting
	}
	i := slices.IndexFunc(s.Last.Accounts, func(c AccountCheck) bool { return c.Name == name })
	if i < 0 || s.Last.Accounts[i].Unchecked {
		return AccountWaiting
	}
	state := AccountReady
	for _, p := range problems {
		switch {
		case p.Kind == ProblemKeychain && !s.Last.Accounts[i].SignedIn:
			return AccountWaiting // its sign-in can't be read
		case p.Account != name:
		case p.Kind == ProblemSignIn, p.Kind == ProblemOtherLogin:
			return AccountSignIn
		case p.Kind == ProblemFirstRun:
			state = AccountFirstRun
		}
	}
	return state
}

// lacks says whether the last check found the command, one every worker needs, missing.
func (s Setup) lacks(tool string) bool {
	return s.Last != nil && slices.ContainsFunc(s.Last.Problems, func(p Problem) bool {
		return p.Kind == ProblemTool && slices.Contains(p.Tools, tool)
	})
}

// byHand is how to install what the tools step's problems name on a machine with this OS and CPU. The site's Workers page
// has the same commands.
func byHand(goos, arch string, problems []Problem) []HandInstall {
	var system, others []string
	var out []HandInstall
	claude := false
	for _, p := range problems {
		for _, t := range p.Tools {
			switch {
			case p.Kind == ProblemRepoTools:
				if !slices.Contains(others, t) {
					others = append(others, t)
				}
			case t == "claude":
				claude = true
			default:
				system = append(system, t)
			}
		}
	}
	node := slices.IndexFunc(problems, func(p Problem) bool { return p.Kind == ProblemNode })
	if goos == "darwin" {
		if node >= 0 {
			system = append(system, "node")
		}
		if len(system) > 0 {
			out = append(out, HandInstall{Tools: system, Command: "brew install " + strings.Join(system, " "), Guide: "https://brew.sh"})
		}
	} else {
		if node >= 0 && arch == "arm64" {
			system = append(system, "libatomic1") // Node's arm64 build needs it
		}
		if len(system) > 0 {
			h := HandInstall{Tools: system, Command: "sudo apt install " + strings.Join(system, " ")}
			if slices.Contains(system, "gh") {
				h.Guide = "https://github.com/cli/cli#installation" // not every distro has a gh package
			}
			out = append(out, h)
		}
		if node >= 0 && (!problems[node].Broken || arch != "arm64") {
			v, cpu := problems[node].Need, map[string]string{"amd64": "x64"}[arch]
			if cpu == "" {
				cpu = arch
			}
			out = append(out, HandInstall{Tools: []string{"node"}, Guide: "https://nodejs.org/en/download", Command: fmt.Sprintf(
				"mkdir -p ~/.local && curl -fsSL https://nodejs.org/dist/v%s/node-v%s-linux-%s.tar.xz | tar -xJ -C ~/.local --strip-components=1", v, v, cpu)})
		}
	}
	if claude {
		out = append(out, HandInstall{Tools: []string{"claude"}, Command: "curl -fsSL https://claude.ai/install.sh | bash"})
	}
	if len(others) > 0 {
		out = append(out, HandInstall{Tools: others})
	}
	return out
}
