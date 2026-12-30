package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const workersUsage = `usage: code-factory workers <command> [-dir <folder>]
  list                         the workers, each checked now, and the Mac's own caps
  add <alias> [-sessions N] [-implementers N]
                               add a worker by its Host in ~/.ssh/config and check it; the numbers left out are
                               suggested from its CPUs and memory
  test <alias>                 run a worker's readiness check
  set <alias> [-sessions N] [-implementers N]
                               change a worker's sessions at once or implementers at once
  remove <alias>               remove a worker (refused while it has live jobs or open terminals)
  machine [-sessions N] [-implementers N]
                               the Mac's own sessions at once across every repo (0: no cap) or implementers
                               at once

Implementers at once (1 to 10; 0 is the default, 5) is how many implementer subagents a job on that machine runs
together.`

// workersCommand is `code-factory workers <command>`: what this machine's console does in Settings' Workers, from the
// shell (ADR 0007). Its changes go in the config file, which a running code-factory takes in within seconds. It
// returns the exit code.
func workersCommand(args []string, defaultDir string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, workersUsage)
		return 2
	}
	cmd, rest := args[0], args[1:]
	takesAlias := cmd == "add" || cmd == "test" || cmd == "set" || cmd == "remove"
	var alias string
	if takesAlias && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		alias, rest = rest[0], rest[1:]
	}
	fs := flag.NewFlagSet("workers "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", defaultDir, "Code Factory's folder")
	cfgPath := fs.String("config", "", "config file (default <dir>/config.json)")
	sessions := fs.Int("sessions", -1, "sessions at once")
	implementers := fs.Int("implementers", -1, "implementers at once")
	sshBin := fs.String("ssh", "", "the ssh binary (default ssh on PATH)")
	sshInclude := fs.String("ssh-config", "", "the ssh config file Code Factory's own ssh config includes, as the app's -ssh-config (default ~/.ssh/config)")
	workerPath := fs.String("worker-path", "", "what goes in front of a worker's PATH for the check (default where tmux, gh and claude usually are)")
	if err := fs.Parse(rest); err != nil || fs.NArg() != 0 || (takesAlias && alias == "") {
		fmt.Fprintln(stderr, workersUsage)
		return 2
	}
	if *cfgPath == "" {
		*cfgPath = filepath.Join(*dir, "config.json")
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "code-factory: reading the config: %v\n", err)
		return 1
	}
	ctx := context.Background()
	// This machine's login for each account, asked once, so the check can tell a worker signed in as another.
	local := sync.OnceValue(func() []accounts.Status {
		return (&accounts.Watcher{Cfg: cfg, Dir: *dir, Env: os.Environ()}).Check(ctx)
	})
	// Workers are reached with code-factory's own ssh config file, written here as the app writes it at its
	// start, from the same -ssh-config: whatever an earlier run left in it, the CLI reaches workers as the app does.
	sshConfig, err := workers.WriteWorkersSSHConfig(cfg, *dir, *sshInclude, *sshBin)
	if err != nil {
		fmt.Fprintf(stderr, "code-factory: writing its ssh config: %v\n", err)
		return 1
	}
	addressed := func(alias string) bool { w, ok := cfg.Worker(alias); return ok && w.Address != nil }
	ssh := workers.SSH{Bin: *sshBin, Addressed: addressed, Config: sshConfig, Path: *workerPath, ControlDir: filepath.Join(*dir, "ssh"),
		Tokens: keepAwakeTokens(cfg, *dir), Cloud: func(alias string) bool { _, ok := cloudWorker(cfg, alias); return ok },
		Held: func(alias string) bool { w, ok := cfg.Worker(alias); return ok && w.Cloud != nil && w.Cloud.Creating }}
	defer cloudCerts(cfg, *dir, &ssh, func() error {
		_, err := workers.WriteWorkersSSHConfig(cfg, *dir, *sshInclude, *sshBin)
		return err
	}).Wait()
	monitor := &workers.Monitor{SSH: ssh,
		Accounts: func() []workers.Account { return withLogins(workers.AccountsOf(cfg), local()) },
		Tools:    repoTools(cfg)}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "code-factory: workers %s: %v\n", cmd, err)
		return 1
	}
	switch cmd {
	case "list":
		list := cfg.WorkerList()
		results := make([]workers.Readiness, len(list))
		var wg sync.WaitGroup
		for i, w := range list {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// Not through the monitor: the list shows no warnings, so its connections' algorithms aren't read.
				results[i] = monitor.SSH.Check(ctx, w.Alias, monitor.Accounts(), monitor.Tools()...)
			}()
		}
		wg.Wait()
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ALIAS\tSESSIONS AT ONCE\tIMPLEMENTERS AT ONCE\tREADINESS")
		for i, w := range list {
			readiness := readinessLine(w.Alias, results[i])
			if w.SettingUp {
				readiness = "Being set up, so it takes no jobs until Finish in Settings › Workers. " + readiness
			}
			fmt.Fprintf(tw, "%s\t%d\t%d\t%s\n", w.Alias, w.SessionsAtOnce, w.Implementers(), readiness)
		}
		_ = tw.Flush()
		machine := "no cap"
		if n := cfg.MachineSessionsAtOnce(); n > 0 {
			machine = fmt.Sprint(n)
		}
		fmt.Fprintf(stdout, "The Mac's sessions at once: %s\n", machine)
		fmt.Fprintf(stdout, "The Mac's implementers at once: %d\n", cfg.MachineImplementersAtOnce())
		return 0
	case "add":
		// Below 0 is refused, as set and machine refuse it.
		if *implementers < -1 || *sessions < -1 {
			fmt.Fprintln(stderr, workersUsage)
			return 2
		}
		if err := config.CheckWorkerAlias(alias); err != nil {
			return fail(err)
		}
		if _, ok := cfg.Worker(alias); ok {
			return fail(fmt.Errorf("there is already a worker %s", alias))
		}
		r := monitor.Test(ctx, alias)
		w := config.Worker{Alias: alias, SessionsAtOnce: *sessions, ImplementersAtOnce: *implementers}
		suggested := r.Suggested()
		// Not read, as when it is unreachable: the least, until the running code-factory's first check that reads it.
		w.SuggestNumbers = suggested == nil && *sessions < 0 && *implementers < 0
		fill(&w, cmp.Or(suggested, &workers.Numbers{Sessions: 1, Implementers: 1}))
		if err := cfg.AddWorker(w); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "code-factory: added worker %s, %d sessions at once, %d implementers at once. %s\n", alias, w.SessionsAtOnce,
			w.Implementers(), readinessLine(alias, r))
		switch {
		case w.SuggestNumbers:
			fmt.Fprintln(stdout, "Its numbers are the smallest until a check has read its CPUs and memory, which suggest them.")
		case suggested == nil && (*sessions < 0 || *implementers < 0):
			fmt.Fprintln(stdout, "Its CPUs and memory couldn't be read, so the number left out is the smallest: change it with workers set.")
		case suggested != nil && (*sessions < 0 || *implementers < 0):
			fmt.Fprintf(stdout, "Suggested from its %s.\n", r.SuggestedFrom())
		}
		printNotes(stdout, r)
		return 0
	case "test":
		r := monitor.Test(ctx, alias)
		fmt.Fprintf(stdout, "%s: %s\n", alias, readinessLine(alias, r))
		printNotes(stdout, r)
		if r.Status != workers.Ready {
			return 1
		}
		return 0
	case "set":
		// Each flag left out keeps the worker's value; at least one is given, and sessions at once is at least 1.
		if *sessions == 0 || *sessions < -1 || *implementers < -1 || *sessions < 0 && *implementers < 0 {
			fmt.Fprintln(stderr, workersUsage)
			return 2
		}
		w, ok := cfg.Worker(alias)
		if !ok {
			return fail(fmt.Errorf("no worker %s in the config", alias))
		}
		if *sessions > 0 {
			w.SessionsAtOnce = *sessions
		}
		if *implementers >= 0 {
			w.ImplementersAtOnce = *implementers
		}
		if err := cfg.SetWorker(w); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "code-factory: worker %s runs %d sessions at once, %d implementers at once.\n", alias,
			w.SessionsAtOnce, w.Implementers())
		return 0
	case "remove":
		if w, ok := cfg.Worker(alias); ok && w.Cloud != nil {
			// Removing it here would leave it at Code Factory Cloud, billed.
			return fail(fmt.Errorf("%s is a cloud worker: remove it in the console's Settings › Workers, which deletes it at Code Factory Cloud", alias))
		}
		inUse := func(alias string) []string {
			store, err := state.Open(filepath.Join(*dir, "state.json"))
			if err != nil {
				// Its jobs and terminals can't be told: refuse rather than remove a worker that may still run some.
				return []string{"(unknown: the state file can't be read: " + err.Error() + ")"}
			}
			return window.InUse(store.Jobs(), store.Terminals(), alias)
		}
		byAddress := addressed(alias)
		had, _ := cfg.Worker(alias)
		if err := cfg.RemoveWorker(alias, inUse); err != nil {
			return fail(err)
		}
		if byAddress {
			monitor.SSH.Close(ctx, alias) // while its entry is there, which says where its connection is
			if _, err := workers.WriteWorkersSSHConfig(cfg, *dir, *sshInclude, *sshBin); err != nil {
				return fail(fmt.Errorf("%s is removed, but not its entry in Code Factory's ssh config: %w", alias, err))
			}
		}
		fmt.Fprintf(stdout, "code-factory: removed worker %s.\n", alias)
		if had.WallDisplay != nil {
			fmt.Fprintf(stdout, "code-factory: %s\n", workers.DisplayLeft(alias))
		}
		return 0
	case "machine":
		// Each flag left out keeps this machine's value; at least one is given.
		if *sessions < -1 || *implementers < -1 || *sessions < 0 && *implementers < 0 {
			fmt.Fprintln(stderr, workersUsage)
			return 2
		}
		var impl *int
		if *implementers >= 0 {
			impl = implementers
		}
		var sess *int
		changedSessions := *sessions >= 0
		if changedSessions {
			sess = sessions
		}
		if err := cfg.SetMachine(sess, impl); err != nil {
			return fail(err)
		}
		if impl != nil {
			fmt.Fprintf(stdout, "code-factory: a job on the Mac runs %d implementers at once.\n", cfg.MachineImplementersAtOnce())
		}
		if !changedSessions {
			return 0
		}
		if *sessions == 0 {
			fmt.Fprintln(stdout, "code-factory: the Mac has no sessions at once of its own.")
		} else {
			fmt.Fprintf(stdout, "code-factory: the Mac runs %d sessions at once across every repo.\n", *sessions)
		}
		return 0
	}
	fmt.Fprintln(stderr, workersUsage)
	return 2
}

// fill gives w the numbers left out (below 0): with both, the suggested pair, and with one, as many as keep the implementers
// working at once within the pair's, but no more implementers than the default.
func fill(w *config.Worker, suggested *workers.Numbers) {
	total := suggested.Sessions * suggested.Implementers
	switch {
	case w.SessionsAtOnce < 0 && w.ImplementersAtOnce < 0:
		w.SessionsAtOnce, w.ImplementersAtOnce = suggested.Sessions, suggested.Implementers
	case w.SessionsAtOnce < 0:
		w.SessionsAtOnce = max(1, total/w.Implementers())
	case w.ImplementersAtOnce < 0:
		w.ImplementersAtOnce = min(max(1, total/max(1, w.SessionsAtOnce)), config.DefaultImplementersAtOnce)
	}
}

// readinessLine is a readiness check as the CLI prints it: Ready, Not ready with each missing item, Unreachable
// with what ssh said, or Asleep. Ready and Not ready have the accounts that hold back only their own repos there, and
// Ready says when no repo may run on workers. A missing sign-in has the command that signs the account in on the worker
// alias.
func readinessLine(alias string, r workers.Readiness) string {
	switch r.Status {
	case workers.Ready:
		line := fmt.Sprintf("Ready (%s/%s, %d CPUs)", r.OS, r.Arch, r.CPUs)
		if held := r.HeldBackWithSignIn(alias); len(held) > 0 {
			line += ", but missing " + strings.Join(held, ", ")
		}
		for _, p := range r.Problems {
			if p.Kind == workers.ProblemGitHubPush {
				line += ", but " + p.Text
			}
		}
		if slices.Contains(r.Notes, workers.NoReposNote) {
			line += ", but no repo may run on workers"
		}
		return line
	case workers.NotReady:
		line := "Not ready: missing " + strings.Join(r.MissingWithSignIn(alias), ", ")
		if held := r.HeldBackWithSignIn(alias); len(held) > 0 {
			line += "; also missing " + strings.Join(held, ", ")
		}
		return line
	case workers.Asleep:
		return "Asleep: a Fly Sprite with no jobs, checked when one starts"
	}
	return "Unreachable: " + r.Error
}

// printNotes prints a check's notes and warnings, but those readinessLine has: the accounts that hold back
// their repos, and on a Ready worker the repos its GitHub sign-in can't push to.
func printNotes(w io.Writer, r workers.Readiness) {
	for _, n := range r.Notes {
		fmt.Fprintln(w, "Note: "+n)
	}
	for _, p := range r.Problems {
		if inLine := r.Status == workers.Ready && p.Kind == workers.ProblemGitHubPush; !p.Blocks && !p.HoldsBackRepos() && !inLine {
			fmt.Fprintln(w, "Warning: "+p.Text)
		}
	}
}

// watchWorkers takes in the workers the CLI writes to the config file (every reload), checks a worker that has no
// check yet at once, and one whose last check ran with other accounts or logins here than now (as before this
// machine's logins were first read), and checks every worker every recheck, until ctx ends. A worker added with neither number, whose machine wasn't read yet, gets those suggested for it. A worker the CLI removed is
// forgotten, even when one was added again under its alias before the next reload: that may be another machine, and
// starts with nothing of the old one's; removed (nil: nothing) then ends what still runs there, while the other workers
// are looked after: it is waited for only once ctx ends. A worker held (server.HoldsWorker) is left alone until it no
// longer is; nil holds none.
func watchWorkers(ctx context.Context, cfg *config.Config, m *workers.Monitor, held func(alias string) bool, removed func(alias string), reload, recheck time.Duration) {
	var mu sync.Mutex
	checking := map[string]bool{}
	check := func(alias, added string) {
		mu.Lock()
		if checking[alias] {
			mu.Unlock()
			return
		}
		checking[alias] = true
		mu.Unlock()
		go func() {
			defer func() { mu.Lock(); delete(checking, alias); mu.Unlock() }()
			if err := workers.SetSuggested(cfg, alias, added, m.Check(ctx, alias)); err != nil {
				slog.Error("saving the numbers suggested for a worker", "worker", alias, "error", err.Error())
			}
		}()
	}
	last := time.Time{}
	type entry struct {
		added   string // config.Worker.Added
		forgets int    // Monitor.Forgets then: a removal here, unlike the CLI's, has forgotten it already
	}
	known := map[string]entry{}
	var ending sync.WaitGroup
	defer ending.Wait()
	for {
		_, _ = cfg.ReloadWorkers()
		for alias, was := range known {
			if w, ok := cfg.Worker(alias); !ok || w.Added != was.added {
				if m.ForgetIf(alias, was.forgets) && removed != nil {
					ending.Go(func() { removed(alias) })
				}
				delete(known, alias)
			}
		}
		all := time.Since(last) >= recheck
		if all {
			last = time.Now()
		}
		for _, w := range cfg.WorkerList() {
			// Counted before the entry is read, so a removal in between isn't taken as already seen.
			forgets := m.Forgets(w.Alias)
			now, ok := cfg.Worker(w.Alias)
			if !ok {
				continue // removed just now
			}
			known[w.Alias] = entry{now.Added, forgets}
			if held != nil && held(w.Alias) {
				continue
			}
			// An asleep Fly Sprite isn't checked: its shared connection is closed instead, so it can suspend.
			if m.Rest(ctx, w.Alias) {
				continue
			}
			// An unreachable worker is checked again as soon as its backoff allows (Reach), so it shows Ready again
			// once it is back.
			if r, ok := m.Last(w.Alias); all || !ok || m.Stale(w.Alias) || r.Status == workers.Unreachable && m.Reach.Due(w.Alias) {
				check(w.Alias, now.Added)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(reload):
		}
	}
}

// home is the user's home folder ("" when it can't be read).
func home() string {
	h, _ := os.UserHomeDir()
	return h
}

// withLogins are out, accounts as a worker has them, each with the Mac's login for it from statuses, so a worker's check
// can warn of another login there.
func withLogins(out []workers.Account, statuses []accounts.Status) []workers.Account {
	for i, a := range out {
		for _, st := range statuses {
			if st.Name == a.Name && st.LoggedIn {
				out[i].Local = workers.Identity{Email: st.Email, OrgID: st.OrgID, OrgName: st.OrgName}
			}
		}
	}
	return out
}

// repoTools are the repos' tools a worker needs, as cfg has them at each call. A go.mod read on GitHub, for a repo with no
// checkout on this Mac, is kept for a while.
func repoTools(cfg *config.Config) func() []workers.RepoTools {
	var files tracker.Files
	return func() []workers.RepoTools {
		return workers.ToolsOf(cfg, func(repo string) []byte { return files.Get(repo, "go.mod") })
	}
}
