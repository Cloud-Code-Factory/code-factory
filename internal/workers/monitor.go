package workers

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// Monitor runs the readiness check for each worker, on add, on Test and periodically (Watch), and keeps each one's
// last result for the console. A worker's checks may overlap: the last is the one that started last, whichever ends last.
type Monitor struct {
	SSH SSH
	// Accounts are the accounts a worker needs (AccountsOf), whose claude sign-in is checked there. Last reads the last
	// check by those needed now, so a repo's settings show there at once.
	Accounts func() []Account
	// Running are the accounts the worker's live jobs run on (RunningOn), needed by a repo or not: each check reads them
	// too, since whose usage a job writes there follows its login. nil: none.
	Running func(alias string) []Account
	// Tools are the repos' tools a worker needs (ToolsOf), looked for on each worker; nil: none.
	Tools func() []RepoTools
	// Reach is where each worker's checks note whether it got through, and where Last reads a worker that dropped off
	// since its last check (the jobs' own commands to it note that too); nil: none.
	Reach *Reach
	// Holds are the renewals of Sprites' refused keep-awake tokens: while one is failing, the worker has SpriteNote. nil: none.
	Holds *HoldRenewals
	// Busy says whether anything uses the worker (uses.Uses.Awake): a Fly Sprite that nothing uses is Asleep. nil: every
	// worker is used, so none sleeps.
	Busy func(alias string) bool
	// LocalNetworkHint has an unreachable worker on the local network noted as one macOS may be keeping this process
	// from (LocalNetworkNote): the app on a Mac sets it. The CLI doesn't, as its ssh runs from a terminal, with that
	// app's permission.
	LocalNetworkHint bool
	// Now is the clock the last read of each worker's algorithms is aged by; nil: time.Now.
	Now func() time.Time

	mu     sync.Mutex
	last   map[string]Readiness
	seen   map[string]map[string]accountFound // each account ever found on each worker, by its folder there, as last read
	with   map[string][]Account               // the accounts, and this machine's logins for them, each worker's last check ran with
	tools  map[string][]RepoTools             // the repos' tools each worker's last check looked for
	sprite map[string]bool                    // whether each worker's SSH host is a Fly Sprite, as last looked up
	rested map[string]time.Time               // when each asleep worker's shared connection was last closed (Rest)
	algos  map[string]algorithmsRead          // each worker's last read of what its connection negotiates
	reads  int                                // how many of those reads have started, which numbers them
	checks int                                // how many readiness checks have started, which numbers them
	kept   map[string]int                     // the number (checks) of the check each worker's last is from
	forgot map[string]int                     // how often each alias was forgotten: what began before the last time keeps nothing
}

// algorithmsRead is the last read of what a worker's connection negotiates.
type algorithmsRead struct {
	tried    time.Time // when the last one started, whether or not it could be read
	read     int       // the number (Monitor.reads) of the one problem is from: the clock may be set back between two
	outdated bool      // whether problem is one; false when nothing is outdated, or none could be read
	problem  Problem
}

// algorithmsEvery is how often Check reads a worker's algorithms again.
const algorithmsEvery = 24 * time.Hour

func (m *Monitor) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now().Round(0) // the wall clock: the monotonic one stops while a Mac sleeps
}

// Check runs the readiness check on the worker now and keeps its result, unless one that started later was kept
// meanwhile. About once a day per worker it also reads what its SSH connection negotiates, to warn of outdated
// algorithms; between reads the last one's warning stays.
func (m *Monitor) Check(ctx context.Context, alias string) Readiness {
	return m.check(ctx, alias, false)
}

// Test is Check, on add and on Test: it always reads the connection's algorithms, so the warning of a worker fixed
// since goes at once. A Sprite it finds able to hold itself awake has its refused token replaced without a wait too
// (HoldRenewals.Retry).
func (m *Monitor) Test(ctx context.Context, alias string) Readiness { return m.check(ctx, alias, true) }

func (m *Monitor) check(ctx context.Context, alias string, fresh bool) Readiness {
	m.mu.Lock()
	forgot := m.forgot[alias]
	m.checks++ // before the accounts and tools to check are read, so a later number never goes with older ones
	n := m.checks
	m.mu.Unlock()
	r := m.checkReady(ctx, alias, forgot, n)
	if r.Status != Unreachable {
		m.readAlgorithms(ctx, alias, fresh, forgot)
	}
	// A check that failed on the worker (found nil) has no note either, and says nothing of whether it can hold itself awake.
	if fresh && r.Sprite && r.found != nil && r.Status != Unreachable && !slices.Contains(r.Notes, SpriteNote) {
		m.Holds.Retry(alias)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.withLocalNetwork(alias, m.withHold(alias, m.withReads(alias, m.withAlgorithms(alias, r))))
}

// readAlgorithms reads what the connection to the worker, just checked, negotiates, and keeps the warning it gives:
// when fresh, always, else only when the last try is a day old or there was none, and never on an asleep worker (its
// last job may have ended during the check). One that can't be read changes nothing, and waits a day like any other.
// One for a worker forgotten since its check began (forgot: Monitor.forgot then) keeps nothing.
func (m *Monitor) readAlgorithms(ctx context.Context, alias string, fresh bool, forgot int) {
	if !fresh && m.asleep(alias) {
		return
	}
	start := m.now()
	m.mu.Lock()
	if m.forgot[alias] != forgot {
		m.mu.Unlock()
		return
	}
	if m.algos == nil {
		m.algos = map[string]algorithmsRead{}
	}
	e := m.algos[alias]
	// A last try ahead of the clock, which was set back since, says nothing of its age: read again.
	if age := start.Sub(e.tried); !fresh && !e.tried.IsZero() && age >= 0 && age < algorithmsEvery {
		m.mu.Unlock()
		return
	}
	m.reads++
	n := m.reads
	e.tried = start
	m.algos[alias] = e
	m.mu.Unlock()

	a, ok := m.SSH.algorithms(ctx, alias)

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.forgot[alias] != forgot {
		return
	}
	e = m.algos[alias]
	switch {
	case ok && n > e.read: // not over a later one's, which ended first
		e.read = n
		e.problem, e.outdated = a.problem(alias)
	case !ok && ctx.Err() != nil:
		e.tried = time.Time{} // given up here (the page that asked went away), not failed: the next check reads it
	}
	m.algos[alias] = e
}

// withAlgorithms is r with the warning of the worker's last algorithms read, unless it can't be reached. m.mu is held.
func (m *Monitor) withAlgorithms(alias string, r Readiness) Readiness {
	if e := m.algos[alias]; e.outdated && r.Status != Unreachable {
		r.Warnings, r.Problems = slices.Clone(r.Warnings), slices.Clone(r.Problems) // the monitor's own stay as they are
		r.add(e.problem)
	}
	return r
}

// withReads is r with a warning while reads of what the worker's jobs do keep failing (Reach.ReadsFailing), unless it
// can't be reached.
func (m *Monitor) withReads(alias string, r Readiness) Readiness {
	if msg, failing := m.Reach.ReadsFailing(alias); failing && r.Status != Unreachable {
		r.Warnings, r.Problems = slices.Clone(r.Warnings), slices.Clone(r.Problems) // the monitor's own stay as they are
		r.add(Problem{Kind: ProblemReads, Error: msg,
			Text: "what the jobs on " + alias + " do can't be read, so one may end or need you with nothing here to say so"})
	}
	return r
}

// withHold is r with SpriteNote while the Sprite's refused keep-awake token can't be replaced (HoldRenewals.Failing),
// which its check can't tell when its token source seems able to give one, unless it can't be reached.
func (m *Monitor) withHold(alias string, r Readiness) Readiness {
	if r.Sprite && r.Status != Unreachable && m.Holds.Failing(alias) && !slices.Contains(r.Notes, SpriteNote) {
		r.Notes = append(slices.Clone(r.Notes), SpriteNote)
	}
	return r
}

// withLocalNetwork is r with LocalNetworkNote when macOS may be what keeps the worker from being reached. It is worked
// out from r's own error each time and never kept, so it goes with that error. Where the worker is comes from its last
// check, so this starts no ssh.
func (m *Monitor) withLocalNetwork(alias string, r Readiness) Readiness {
	if m.LocalNetworkHint && r.Status == Unreachable && r.localNetwork && strings.Contains(r.Error, noRoute) &&
		!m.SSH.cloud(alias) {
		r.Notes = append(slices.Clone(r.Notes), LocalNetworkNote)
	}
	return r
}

// checkReady runs the readiness check on the worker and keeps its result, without the algorithms' warning and the
// local network note, which Last adds. A worker forgotten since the check began (forgot: Monitor.forgot then) keeps
// nothing of it: one added again under the alias may be another machine. Nor does a check (n: its number) that ends
// after one that started later was kept, whatever either found, or one given up here (the page that asked went away):
// what it says of the worker is only that it was cut short.
func (m *Monitor) checkReady(ctx context.Context, alias string, forgot, n int) Readiness {
	accounts, probed := m.toCheck(alias)
	var tools []RepoTools
	if m.Tools != nil {
		tools = m.Tools()
	}
	r := m.SSH.Check(ctx, alias, probed, tools...).forAccounts(accounts)
	sprite := r.Sprite
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.forgot[alias] != forgot {
		return r
	}
	delete(m.rested, alias) // the check opened its connection: an asleep Sprite's is closed again (Rest)
	if n < m.kept[alias] || errors.Is(ctx.Err(), context.Canceled) {
		return r
	}
	if m.kept == nil {
		m.kept = map[string]int{}
	}
	m.kept[alias] = n
	if r.Status == Unreachable {
		m.Reach.Note(alias, UnreachableError{r.Error})
	} else {
		m.Reach.Note(alias, nil)
	}
	if m.last == nil {
		m.last, m.with, m.tools = map[string]Readiness{}, map[string][]Account{}, map[string][]RepoTools{}
	}
	if r.found != nil && r.found.claude {
		// An account not read now is kept as last found, unless it was read in another folder: its config folder changed.
		read := map[string]bool{}
		for _, a := range r.found.accounts {
			read[a.Name] = true
		}
		for dir, a := range m.seen[alias] {
			if _, ok := r.found.accounts[dir]; !ok && !read[a.Name] {
				r.found.accounts[dir] = a
			}
		}
		if m.seen == nil {
			m.seen = map[string]map[string]accountFound{}
		}
		m.seen[alias] = r.found.accounts
	}
	m.last[alias], m.with[alias], m.tools[alias] = r, probed, tools
	if m.sprite == nil {
		m.sprite = map[string]bool{}
	}
	m.sprite[alias] = sprite
	return r
}

// toCheck are the accounts the worker needs, and those its check reads: them and the ones its live jobs run on.
func (m *Monitor) toCheck(alias string) (needed, probed []Account) {
	if m.Accounts != nil {
		needed = m.Accounts()
	}
	probed = slices.Clone(needed)
	if m.Running != nil {
		for _, a := range m.Running(alias) {
			if !slices.ContainsFunc(probed, func(b Account) bool { return b.Name == a.Name || b.Dir == a.Dir }) {
				probed = append(probed, a)
			}
		}
	}
	return needed, probed
}

// isSprite says whether the worker's SSH host is a Fly Sprite: as its last check found, or else looked up in the ssh
// config here (ssh -G, which reaches no worker), once.
func (m *Monitor) isSprite(alias string) bool {
	m.mu.Lock()
	sprite, ok := m.sprite[alias]
	forgot := m.forgot[alias]
	m.mu.Unlock()
	if ok {
		return sprite
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	host := m.SSH.Hostname(ctx, alias)
	sprite = IsSprite(host)
	if host == "" {
		return false // ssh -G failed or timed out: look again next time rather than keep a wrong answer
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.forgot[alias] != forgot {
		return sprite
	}
	if m.sprite == nil {
		m.sprite = map[string]bool{}
	}
	m.sprite[alias] = sprite
	return sprite
}

// asleep says whether the worker is a Fly Sprite that nothing uses.
func (m *Monitor) asleep(alias string) bool {
	return m.Busy != nil && !m.Busy(alias) && m.isSprite(alias)
}

// restAgain is how often an asleep Sprite's shared connection is closed again, in case a command since (a job's
// cleanup there) opened it.
const restAgain = time.Minute

// Rest says whether the worker is asleep (Last), and closes its shared connection when it falls asleep (its last job
// ended, a check by hand ran) and every restAgain while it sleeps, so the Sprite can reach its idle timeout rather than
// stay connected for ControlPersist.
func (m *Monitor) Rest(ctx context.Context, alias string) bool {
	if r, _ := m.Last(alias); r.Status != Asleep {
		m.mu.Lock()
		delete(m.rested, alias)
		m.mu.Unlock()
		return false
	}
	m.mu.Lock()
	at, ok := m.rested[alias]
	due := !ok || time.Since(at) >= restAgain
	if due {
		if m.rested == nil {
			m.rested = map[string]time.Time{}
		}
		m.rested[alias] = time.Now()
	}
	m.mu.Unlock()
	if due {
		m.SSH.Close(ctx, alias)
	}
	return true
}

// Stale says whether the worker's last check ran with other accounts than now, other logins for them here, or other
// repos' tools a worker needs, or without a repo that may run on workers now, which GitHub wasn't asked about: one that ran before this machine's logins were known couldn't tell a worker
// signed in as another. False when no check ran yet.
func (m *Monitor) Stale(alias string) bool {
	m.mu.Lock()
	with, ok := m.with[alias]
	tools := m.tools[alias]
	m.mu.Unlock()
	if !ok {
		return false
	}
	_, now := m.toCheck(alias)
	var toolsNow []RepoTools
	if m.Tools != nil {
		toolsNow = m.Tools()
	}
	if !m.SSH.cloud(alias) {
		asked := reposOf(with)
		for _, repo := range reposOf(now) {
			if !slices.Contains(asked, repo) {
				return true
			}
		}
	}
	return !slices.EqualFunc(with, now, Account.sameCheck) || !slices.EqualFunc(tools, toolsNow, func(a, b RepoTools) bool {
		return a.Repo == b.Repo && a.Go == b.Go && slices.Equal(a.Tools, b.Tools) && maps.Equal(a.Installs, b.Installs)
	})
}

// Last is the worker's last readiness check, by the accounts needed now; false when none ran yet. A worker that couldn't
// be reached since (Reach) is Unreachable, with what ssh said, and LocalNetworkNote where it applies. A Fly Sprite that nothing uses and that isn't Unreachable is Asleep, with
// what its last check found in LastStatus, and the rest of that check kept; one never checked is Asleep too, so it
// can take a job, whose start checks it.
func (m *Monitor) Last(alias string) (Readiness, bool) {
	m.mu.Lock()
	r, ok := m.last[alias]
	m.mu.Unlock()
	if m.Accounts != nil && ok {
		r = r.forAccounts(m.Accounts())
	}
	if since, msg, down := m.Reach.Down(alias); down && (!ok || r.Status != Unreachable) {
		r.Status, r.Error, r.Missing, r.Warnings, r.Problems, r.Accounts, ok = Unreachable, msg, nil, nil, nil, nil, true
		r.past = nil
		if r.Checked.Before(since) {
			r.Checked = since
		}
	}
	m.mu.Lock()
	r = m.withLocalNetwork(alias, m.withAlgorithms(alias, r))
	m.mu.Unlock()
	if ok {
		r = m.withHold(alias, m.withReads(alias, r))
	}
	if (!ok || r.Status != Unreachable) && m.asleep(alias) {
		r.LastStatus, r.Status, ok = r.Status, Asleep, true
	}
	return r, ok
}

// Forget drops the worker's last check, and what its connection negotiated: it was removed. A check still running
// keeps nothing either.
func (m *Monitor) Forget(alias string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.forget(alias)
}

// Forgets is how often the worker was forgotten, for ForgetIf.
func (m *Monitor) Forgets(alias string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.forgot[alias]
}

// ForgetIf is Forget unless the worker was forgotten since Forgets answered forgets: what is known of the alias, or
// being checked, is then newer than the removal. It says whether it forgot it.
func (m *Monitor) ForgetIf(alias string, forgets int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.forgot[alias] != forgets {
		return false
	}
	m.forget(alias)
	return true
}

// forget is Forget with m.mu held.
func (m *Monitor) forget(alias string) {
	if m.forgot == nil {
		m.forgot = map[string]int{}
	}
	m.forgot[alias]++
	delete(m.last, alias)
	delete(m.kept, alias)
	delete(m.with, alias)
	delete(m.seen, alias)
	delete(m.tools, alias)
	delete(m.sprite, alias)
	delete(m.rested, alias)
	delete(m.algos, alias)
	m.Reach.Forget(alias)
	m.Holds.Forget(alias)
}

// Watch checks every worker aliases names now and then every so often, until ctx ends; an asleep one rests (Rest)
// instead.
func (m *Monitor) Watch(ctx context.Context, aliases func() []string, every time.Duration) {
	for {
		var wg sync.WaitGroup
		for _, a := range aliases() {
			if m.Rest(ctx, a) {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				m.Check(ctx, a)
			}()
		}
		wg.Wait()
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// AccountsOf are the accounts a worker needs: those of cfg's repos that may run on workers, the default account as "",
// each once with its repos, in the repos' order. A config folder under this machine's home is the same folder under the worker's (~/…); any other is the same full path.
func AccountsOf(cfg *config.Config) []Account {
	home, _ := os.UserHomeDir()
	var out []Account
	for _, r := range cfg.RepoList() {
		if !r.MayRunOnWorkers() {
			continue
		}
		if i := slices.IndexFunc(out, func(a Account) bool { return a.Name == r.Account }); i >= 0 {
			out[i].Repos = append(out[i].Repos, r.Name)
			continue
		}
		acc, _ := cfg.Account(r.Account)
		acc.Name = r.Account
		a := AccountFor(acc, home)
		a.Repos = []string{r.Name}
		out = append(out, a)
	}
	return out
}

// RunningOn are the accounts of the live jobs in list on the worker alias, each once, with no repos: a job runs on where
// it started, also once its repo may no longer run on workers. An account removed from cfg is left out.
func RunningOn(cfg *config.Config, list []state.Job, alias string) []Account {
	home, _ := os.UserHomeDir()
	var out []Account
	for _, j := range list {
		if j.Worker != alias || !j.Status.Live() || slices.ContainsFunc(out, func(a Account) bool { return a.Name == j.Account }) {
			continue
		}
		if acc, ok := cfg.Account(j.Account); ok {
			out = append(out, AccountFor(acc, home))
		}
	}
	return out
}

// AccountFor is acc as a worker has it: a config folder under this machine's home (home) is the same folder under the
// worker's (~/…); any other is the same full path.
func AccountFor(acc config.Account, home string) Account {
	a := Account{Name: acc.Name}
	if acc.ConfigDir != "" {
		a.Dir = acc.ConfigDir
		if rel, err := filepath.Rel(home, acc.ConfigDir); home != "" && err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
			a.Dir = "~/" + filepath.ToSlash(rel)
		}
	}
	return a
}

// ToolsOf are the tools a worker needs of cfg's repos that may run on workers and list some, in the repos'
// order, with the operator's own install commands for them, and the version of Go each asks for in its go.mod: the one in its folder on this Mac, or on the default
// branch its own clone last fetched, or, with neither, what onGitHub has of its default branch's (nil: none that can be read).
func ToolsOf(cfg *config.Config, onGitHub func(repo string) []byte) []RepoTools {
	var out []RepoTools
	var read []func()
	for _, r := range cfg.RepoList() {
		if !r.MayRunOnWorkers() || len(r.WorkerTools) == 0 {
			continue
		}
		i := len(out)
		out = append(out, RepoTools{Repo: r.Name, Tools: slices.Clone(r.WorkerTools), Installs: maps.Clone(r.WorkerToolInstalls)})
		if !slices.Contains(r.WorkerTools, "go") {
			continue
		}
		if onMac := r.OnMac(""); onMac && r.OwnClone() {
			mod, _ := r.CloneFile("", "go.mod") // none: no version known
			out[i].Go = parseGoMod(string(mod))
		} else if onMac {
			out[i].Go = goModVersion(r.MacFolder(""))
		} else if onGitHub != nil {
			read = append(read, func() { out[i].Go = parseGoMod(string(onGitHub(r.Name))) })
		}
	}
	var wg sync.WaitGroup // at once: each may wait for GitHub
	for _, f := range read {
		wg.Go(f)
	}
	wg.Wait()
	return out
}
