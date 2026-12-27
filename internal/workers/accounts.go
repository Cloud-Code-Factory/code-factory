package workers

// What a worker's accounts mean for its readiness (ADR 0018): it needs only the accounts of the repos that may run on
// workers, and one that isn't usable there holds back only its own repos' jobs.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// NoReposNote is a worker's note while no repo may run on workers, so it needs no account.
const NoReposNote = "No repo may run on workers, so nothing runs here yet: turn Never use workers off in a repo's settings."

// findings is what a readiness check read on a worker, whichever accounts are needed there. It isn't changed once the
// check has ended.
type findings struct {
	alias          string
	problems       []Problem // the machine's own, and the repos' tools
	notes          []string
	claude         bool   // claude is there
	claudePath     string // where, "" for PATH
	keychainLocked bool
	accounts       map[string]accountFound // by config folder there (Account.Dir)
	cantPush       map[string]bool         // the repos the GitHub sign-in can't push to
}

// accountFound is what was read of one account, with the account as it was asked for.
type accountFound struct {
	Account
	signedIn  bool
	login     Identity
	onboarded bool
}

// usable says whether a session can run on the account there.
func (f accountFound) usable() bool { return f.signedIn && f.onboarded }

// forAccounts is the readiness when accounts are those the worker needs, from what its check found: its problems, its
// accounts, its notes and its status. It asks the worker nothing, so an asleep Sprite's follows the repos' settings too.
func (r Readiness) forAccounts(accounts []Account) Readiness {
	f := r.found
	if f == nil {
		return r
	}
	r.Problems, r.Missing, r.Warnings, r.Accounts, r.past = nil, nil, nil, nil, nil
	r.Notes = slices.Clone(f.notes)
	if len(accounts) == 0 {
		r.Notes = append(r.Notes, NoReposNote)
	}
	for _, p := range f.problems {
		r.add(p)
	}
	if f.claude {
		r.addAccounts(accounts)
	}
	r.addPush(accounts)
	r.blockingFirst()
	r.Status = Ready
	if len(r.Missing) > 0 {
		r.Status = NotReady
	}
	return r
}

// addAccounts adds each of accounts as found, and what is wrong with it. An account no check has looked at is neither
// usable nor a problem: a start checks it.
func (r *Readiness) addAccounts(accounts []Account) {
	f := r.found
	var unusable []Problem
	none, locked := true, false // whether no account is, or may be, usable; whether the Keychain hides a sign-in
	for _, a := range accounts {
		got, ok := f.accounts[a.Dir]
		if !ok {
			none = false
			r.Accounts = append(r.Accounts, AccountCheck{Name: a.Name, Dir: a.ShownDir(), Unchecked: true})
			continue
		}
		got.Account = a
		c, there, here := r.check(got)
		none = none && !got.usable()
		switch {
		case !got.signedIn && f.keychainLocked:
			// claude keeps its sign-in in the login Keychain on macOS: locked, it reads as signed out, so no account is
			// offered a sign-in that unlocking the Keychain makes needless. It is the machine's problem, not the account's.
			locked = true
		case !got.signedIn:
			unusable = append(unusable, Problem{Kind: ProblemSignIn, Account: a.Name, Repos: a.Repos, Text: missingSignIn(c, f.alias, a.Repos, "")})
		case !got.onboarded:
			// Signed in, but claude's first-run setup isn't finished: every interactive session there opens on the
			// welcome screen, and a job's prompt never runs.
			unusable = append(unusable, Problem{Kind: ProblemFirstRun, Account: a.Name, Repos: a.Repos, Text: missingSetup(c, f.alias, a.Repos, "")})
		}
		if c.Differs != "" {
			r.add(Problem{Kind: ProblemOtherLogin, Account: a.Name, Login: &there, MacLogin: &here,
				Text: differentLogin(a.Name, f.alias, c.Login, c.Differs)})
		}
		r.Accounts = append(r.Accounts, c)
	}
	if locked {
		for i := range r.Accounts {
			r.Accounts[i].SignIn = ""
		}
		r.add(Problem{Kind: ProblemKeychain, Blocks: true, Text: "Keychain locked"})
	}
	slices.SortStableFunc(unusable, func(a, b Problem) int { // the sign-ins first
		return strings.Compare(string(b.Kind), string(a.Kind))
	})
	for _, p := range unusable {
		p.Blocks = none
		r.add(p)
	}
	for _, got := range f.accounts {
		if !slices.ContainsFunc(accounts, func(a Account) bool { return a.Name == got.Name }) {
			c, _, _ := r.check(got)
			r.past = append(r.past, c)
		}
	}
}

// check is the account as found, with the commands that fix it, and the parts of its login there and of the Mac's that
// differ.
func (r *Readiness) check(got accountFound) (c AccountCheck, there, here Login) {
	f, a := r.found, got.Account
	c = AccountCheck{Name: a.Name, Dir: a.ShownDir(), SignedIn: got.signedIn}
	signIn := claudeCommand(r.sshConfig, f.alias, f.claudePath, a.Dir, " auth login")
	if !got.signedIn {
		c.SignIn = signIn
		return c, there, here
	}
	if !got.onboarded {
		c.Setup = claudeCommand(r.sshConfig, f.alias, f.claudePath, a.Dir, "")
	}
	c.Login = got.login.String()
	if there, here = got.login.differing(a.Local); there != (Login{}) {
		c.Differs, c.SignIn = a.Local.String(), signIn
	}
	return c, there, here
}

// Account is what the check found of the account name ("" the default account), one no repo on workers uses any more
// included; false when no check has looked at it.
func (r Readiness) Account(name string) (AccountCheck, bool) {
	for _, c := range slices.Concat(r.Accounts, r.past) {
		if c.Name == name && !c.Unchecked {
			return c, true
		}
	}
	return AccountCheck{}, false
}

// MachineMissing are the items of Missing that are the machine's own and stop every repo's jobs: all but the accounts',
// each of which holds back only its own repos' (HoldsBack).
func (r Readiness) MachineMissing() []string {
	return slices.DeleteFunc(slices.Clone(r.Missing), func(item string) bool {
		return slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.ofAccount() && p.Text == item })
	})
}

// Starting is what is about to start on a worker, which decides what of its repo the worker must be ready for.
type Starting int

const (
	StartsShell  Starting = iota // a shell: nothing of the repo's
	StartsClaude                 // a Claude terminal: the repo's account
	StartsJob                    // a job: the repo's account and its tools
)

// HoldsBack is why the worker, whatever else runs there, can't take what is starting for repo, or "" when nothing the
// check found holds it back. It is the one place that decides this for a repo: placement and the gate before every
// start ask it. What the check didn't look for holds nothing back: the start's own check does.
func (r Readiness) HoldsBack(repo config.Repo, what Starting) string {
	return r.HeldBack(repo, what).String()
}

// HeldBack is HoldsBack as a Clause, the zero one when nothing holds it back.
func (r Readiness) HeldBack(repo config.Repo, what Starting) Clause {
	if what == StartsShell {
		return Clause{}
	}
	for _, p := range r.Problems {
		if !p.ofAccount() || p.Account != repo.Account {
			continue
		}
		dir := ""
		if c, ok := r.Account(p.Account); ok {
			dir = " (" + c.Dir + " there)"
		}
		if p.Kind == ProblemSignIn {
			return It("needs a claude sign-in for " + accountLabel(p.Account) + dir + ", which this repo uses: use Sign in beside it in Settings › Workers")
		}
		return Says("claude's first-run setup isn't finished for " + accountLabel(p.Account) + dir +
			", which this repo uses: finish it there, then press Check again in Settings › Workers")
	}
	if what == StartsJob && slices.ContainsFunc(r.Problems, func(p Problem) bool {
		return p.Kind == ProblemGitHubPush && slices.Contains(p.Repos, repo.Name)
	}) {
		return Its("GitHub sign-in can't push to this repo: use Sign in beside it in Settings › Workers, as a login or with a token that can")
	}
	if lacks := r.Lacks(repo.WorkerTools); what == StartsJob && len(lacks) > 0 {
		if i := slices.Index(lacks, "docker"); i >= 0 && r.docker.state != "" && r.docker.state != DockerMissing {
			lacks[i] = "a docker it can use (" + dockerWhy[r.docker.state] + ")"
		}
		return It("lacks " + strings.Join(lacks, ", ") + ", which this repo needs (its \"Commands its jobs need on a worker\" setting): the Tools step of its setup checklist, in Settings › Workers, installs " +
			map[bool]string{true: "it", false: "them"}[len(lacks) == 1] + " or says what you have to install")
	}
	return Clause{}
}

// missingSignIn is the item for account c, signed out on the worker alias: it names the account, its folder there and the
// repos it holds back, and command, which signs it in, when given: only the CLI prints that. The console writes its own
// sentence from the problem's parts (web/src/WorkerProblems.tsx).
func missingSignIn(c AccountCheck, alias string, repos []string, command string) string {
	if command != "" {
		command = "; sign in there with: " + command
	}
	return fmt.Sprintf("claude sign-in for %s (%s on %s%s)%s", accountLabel(c.Name), c.Dir, alias, command, holdingBack(repos))
}

// missingSetup is the item for account c, signed in on the worker alias with claude's first-run setup not finished
// there, as missingSignIn.
func missingSetup(c AccountCheck, alias string, repos []string, command string) string {
	if command != "" {
		command = "; finish it there with: " + command + ", then /exit"
	}
	return fmt.Sprintf("claude setup not finished for %s (%s on %s%s)%s", accountLabel(c.Name), c.Dir, alias, command, holdingBack(repos))
}

func holdingBack(repos []string) string {
	if len(repos) == 0 {
		return ""
	}
	return ", which holds back " + strings.Join(repos, " and ")
}

// MissingWithSignIn is Missing as the CLI prints it for the worker alias: each account's missing sign-in with the
// command that signs it in there, since the CLI has no Sign in button, and each unfinished setup with the command
// that finishes it.
func (r Readiness) MissingWithSignIn(alias string) []string {
	return r.withCommands(alias, func(p Problem) bool { return p.Blocks })
}

// HeldBackWithSignIn are the accounts that hold back only their own repos, as MissingWithSignIn has them: the worker
// takes the other accounts' jobs.
func (r Readiness) HeldBackWithSignIn(alias string) []string {
	return r.withCommands(alias, Problem.HoldsBackRepos)
}

// HoldsBackRepos says whether p is an account that isn't usable on a worker that takes other accounts' jobs.
func (p Problem) HoldsBackRepos() bool { return p.ofAccount() && !p.Blocks }

func (r Readiness) withCommands(alias string, which func(Problem) bool) []string {
	var out []string
	for _, p := range r.Problems {
		if !which(p) {
			continue
		}
		item := p.Text
		if c, ok := r.Account(p.Account); ok {
			switch p.Kind {
			case ProblemSignIn:
				item = missingSignIn(c, alias, p.Repos, c.SignIn)
			case ProblemFirstRun:
				item = missingSetup(c, alias, p.Repos, c.Setup)
			}
		}
		out = append(out, item)
	}
	return out
}
