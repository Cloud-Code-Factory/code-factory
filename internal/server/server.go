// Package server is code-factory's HTTP API and the page it serves: on the Mac's loopback address, and, while the
// config file turns remote access on, on a second listener behind its own guard (remote.go).
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/addrproof"
	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/estimate"
	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/github"
	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/picker"
	"github.com/Cloud-Code-Factory/code-factory/internal/push"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/scheduler"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/update"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// Server answers the page's API calls and serves the page. Every request passes the Guard first.
type Server struct {
	cfg   *config.Config
	page  fs.FS // the built page: index.html and assets/
	guard *Guard
	mux   *http.ServeMux
	// rules are who may call each route remotely, by its pattern (routes.go).
	rules map[string]rule
	// zipped are the built assets sent gzipped so far (compress.go).
	zipped zippedFiles
	// Jobs starts and keeps jobs, and Terms serves their terminals. Without them (the guard's tests) the server
	// shows queues only.
	Jobs  *jobs.Manager
	Terms *term.Terminals
	// Sched is Auto and the pauses (auto.go); nil: no Auto.
	Sched *scheduler.Scheduler
	// Accounts is each account's plan, login and usage (config.go); nil: none shown.
	Accounts *accounts.Watcher
	// Uses knows what is using each machine: whatever runs on one asks it first (uses.go). nil: nothing is in the way.
	Uses *uses.Uses
	// Logins signs accounts in from the page (login.go); nil: no Sign in.
	Logins *login.Manager
	// GitHubLogins signs workers in to GitHub from the page (githubsignin.go), one at a time each; nil: no Sign in.
	GitHubLogins *login.Manager
	// Installs runs workers' install plans (install.go), one at a time each; nil: none.
	Installs *install.Manager
	// Displays sets up and removes the wall displays on workers' screens (workerdisplay.go), one at a time each; nil: none.
	// RunOnWorker runs a script on a worker (workers.SSH.Run), to look at it for one.
	Displays    *install.Manager
	RunOnWorker func(ctx context.Context, alias, script string) ([]byte, error)
	// displayMu guards displayReads, when each address last read the wall display's summary, and displayLinks, the display
	// link each worker's last setup wrote, by when its token was made.
	displayMu    sync.Mutex
	displayReads map[netip.Addr]time.Time
	displayLinks map[string]string
	// Capacity runs workers' and the Mac's capacity tests (capacity.go), one at a time each; nil: none.
	Capacity *capacity.Manager
	// FirstRuns are the terminals that finish an account's first-run setup on a worker (firstrun.go); nil: none.
	FirstRuns *firstrun.Manager
	// Resources samples resource use on each state read (resources.go); nil: no figures.
	Resources *resources.Sampler
	// WorkerResources samples each ready worker's resource use, over its connection, in the background
	// (WatchWorkerUse); a state read serves the last sample (resources.go). nil: no worker figures.
	WorkerResources *resources.Remotes
	samplesMu       sync.Mutex
	samples         map[string]workerSample   // each worker's last sample, by alias
	histories       map[string]*workerHistory // each worker's last half hour and addresses, by alias (displayuse.go)
	// displaySampler samples Resources' figures for the wall displays, made on the first read.
	displaySampler     *resources.Sampler
	displaySamplerOnce sync.Once
	// Chooser shows the folder picker for a repo's Folder or an account's Config folder (choosefolder.go); nil: not
	// on the Mac.
	Chooser  picker.FolderChooser
	choosing sync.Mutex // held while a picker is open
	// Version is code-factory's version, which the page shows.
	Version string
	// Updates is the update check (update.go): its last result goes in the state and GET /api/version. nil: none.
	Updates *update.Checker
	// Upgrader is the Update button's brew upgrade and restart, offered while Updatable (a cask install). nil: none.
	Upgrader  *update.Updater
	Updatable bool
	// OnLoad runs once a config is first loaded by Finish setup or Reload (setup.go): the restart check and the
	// background work that waited for it. nil: nothing to start.
	OnLoad func()
	// RemoteLevel is the level of remote access listening now, such as LAN ("" or nil: off), which the Remote chip shows;
	// RemoteLinks are the remote links (the LAN one with the remote token), that only the Mac's console shows
	// (remotelink.go).
	RemoteLevel func() string
	RemoteLinks func() ([]RemoteLink, error)
	// InternetHost is the public level's address (publichost.go: where passkeys sign in, the Internet level's or the
	// relay hostname) as a browser writes it while it listens, "" when none does: RemoteListener.PublicHost. Passkeys are its passkeys
	// (passkeys.go, ADR 0005). nil: none.
	InternetHost func() string
	Passkeys     *passkey.Store
	// PushKeys are push notifications' VAPID keys (pushnotify.go, ADR 0008): the page gets the public one only. nil:
	// no push notifications.
	PushKeys *push.Keys
	// RemoteAccess is the console's Remote access settings (remotesettings.go): it applies a narrowing change and
	// keeps any other waiting for the Mac to confirm. nil: no settings.
	RemoteAccess *RemoteSwitch
	// OpenAtLogin is the setup wizard's Open at login (setup.go): nil outside Code Factory.app, where the wizard
	// doesn't offer it. Never offered to a remote device, and Finish setup is the only route that sets it.
	OpenAtLogin *OpenAtLogin
	// Workers runs the workers' readiness checks and keeps their last results (workers.go); nil: none run.
	// SSHAliases are the Hosts in ~/.ssh/config, offered when adding a worker; nil: none.
	Workers    WorkerChecker
	SSHAliases func() []string
	// CloudDir is code-factory's folder, which holds the Code Factory Cloud token (cloud.go); "": no Code Factory
	// Cloud section.
	CloudDir string
	// MacName is what this Mac is called (cloud.MacName): sent with a sign-in to Code Factory Cloud, and shown before
	// and during it on the Mac's console. nil: no name is sent or shown.
	MacName func(context.Context) string
	// quitting is set while the remote listener closes because code-factory quits (levelServer.Close).
	quitting    atomic.Bool
	cloudMu     sync.Mutex
	cloudSignIn cloudSignIns
	// WriteSSHConfig writes code-factory's own ssh config file again, with the Host entries of the config's cloud workers
	// and of those added by their address: after one is added or removed. nil: no file (neither can be added).
	WriteSSHConfig func() error
	// CloudSSHWhy is why this Mac can't reach any cloud worker over SSH now, "" when nothing says so
	// (workers.CloudCerts.Why); again asks Code Factory Cloud once more after a refusal. nil: nothing does.
	CloudSSHWhy func(ctx context.Context, again bool) string
	// CloseWorker ends the shared SSH connection to a worker, if one is open (workers.SSH.Close).
	CloseWorker func(ctx context.Context, alias string)
	// Connect makes the first connection to a machine added by its address (connect.go); nil: none can be.
	Connect *workers.Connector
	// unwritten counts the adds under way of each worker whose Host entry isn't in the ssh config yet, held until it is
	// (HoldsWorker), under cloudMu.
	unwritten map[string]int
	// sshConfigMu is held while the ssh config is written (writeSSHConfig).
	sshConfigMu sync.Mutex
	// cloudWorkers are the cloud workers being made or checked after Add cloud worker, by alias (cloudworkers.go).
	cloudWorkers map[string]cloudWorkerState
	// cloudAvail is the account's last word on whether cloud workers take jobs (cloudspend.go), under cloudMu.
	cloudAvail *cloud.Availability
	// usage is each cloud worker's usage this month as last read (cloudspend.go), under cloudMu.
	usage *cloud.Usage
	// app is the Code Factory GitHub App as the account last said (githubapp.go).
	app appCache

	statusMu sync.Mutex
	status   ConfigStatus
}

// New is the server for cfg, serving page (the built page's files), behind guard.
func New(cfg *config.Config, page fs.FS, guard *Guard) *Server {
	s := &Server{cfg: cfg, page: page, guard: guard, mux: http.NewServeMux(), rules: map[string]rule{}, status: ConfigStatus{Status: ConfigLoaded}}
	s.handle("GET /api/state", anyDevice, s.state)
	s.handle("POST /api/setup", macOnly, s.finishSetup)
	s.handle("GET /api/setup/default-account", anyDevice, s.setupDefaultAccount)
	s.handle("GET /api/setup/claude-folders", macOnly, s.setupClaudeFolders)
	s.handle("GET /api/setup/machine", macOnly, s.setupMachine)
	s.handle("POST /api/config/reload", anyDevice, s.reloadConfig)
	s.handle("POST /api/start", anyDevice, s.configured(s.start))
	s.handle("GET /api/term", terminalOnly, s.terminal)
	s.handle("GET "+firstRunPath, macOnly, s.configured(s.firstRun))
	s.handle("GET /api/term/access", terminalOnly, s.terminalAccess)
	s.handle("POST /api/terminal", terminalOnly, s.openTerminal)
	// Closing a blank terminal goes with opening one, and Open in Claude's Remote Control link isn't the terminal:
	// both rules were decided together.
	s.handle("POST /api/terminal/close", terminalOnly, s.closeTerminal)
	s.handle("POST /api/image", terminalOnly, s.addImage)
	s.handle("GET /api/remote-control", anyDevice, s.remoteControl)
	s.handle("POST /hook/{id}", macPage, s.hook)
	s.handle("POST /api/refresh", anyDevice, s.configured(s.refresh))
	s.handle("POST /api/skip", anyDevice, s.configured(s.skip))
	s.handle("POST /api/unskip", anyDevice, s.configured(s.unskip))
	s.handle("POST /api/stop", anyDevice, s.stop)
	s.handle("POST /api/resume", anyDevice, s.configured(s.resume))
	s.handle("POST /api/dismiss", anyDevice, s.dismiss)
	s.handle("POST /api/clear-finished", anyDevice, s.clearFinished)
	s.handle("POST /api/auto", anyDevice, s.configured(s.auto))
	s.handle("POST /api/pause", anyDevice, s.configured(s.pause))
	s.handle("POST /api/merge", anyDevice, s.configured(s.merge))
	s.handle("POST /api/close-built", anyDevice, s.configured(s.closeBuilt))
	s.handle("POST /api/end-job", anyDevice, s.configured(s.endJob))
	s.handle("POST /api/send", terminalOnly, s.send)
	s.handle("POST /api/repo", macForFolder, s.configured(s.editRepo))
	s.handle("POST /api/default-model", anyDevice, s.configured(s.setDefaultModel))
	s.handle("POST /api/skip-close-terminal-confirm", anyDevice, s.configured(s.setSkipCloseTerminalConfirm))
	s.handle("POST /api/repos", terminalMacForFolder, s.configured(s.addRepo))
	s.handle("GET /api/github-repos", terminalOnly, s.gitHubRepos)
	s.handle("POST /api/remove-repo", anyDevice, s.configured(s.removeRepo))
	s.handle("POST /api/labels", anyDevice, s.configured(s.createLabel))
	s.handle("POST /api/accounts", macOnly, s.configured(s.addAccount))
	s.handle("POST /api/account", macForFolder, s.configured(s.editAccount))
	s.handle("POST /api/account/remove", anyDevice, s.configured(s.removeAccount))
	s.handle("POST /api/choose-folder", macOnly, s.chooseFolder)
	s.handle("POST /api/login", terminalOnly, s.startLogin)
	s.handle("GET /api/login", terminalOnly, s.loginState)
	s.handle("POST /api/login/code", terminalOnly, s.loginCode)
	s.handle("POST /api/login/cancel", terminalOnly, s.cancelLogin)
	s.handle("GET /api/login/check", anyDevice, s.loginCheck)
	s.handle("GET /api/version", anyDevice, s.version)
	s.handle("POST /api/update", macOnly, s.upgrade)
	s.handle("POST /api/version/check", macOnly, s.checkVersion)
	s.handle("GET /api/guide", anyDevice, s.guide)
	s.handle("POST /api/guide/seen", anyDevice, s.markGuideSeen)
	s.handle("GET /assets/{file}", consoleAsset, s.asset)
	s.handle("GET /remote-link", macPage, s.remoteLinkPage)
	s.handle("GET /display", displayPage, s.displayPage)
	s.handle("GET /api/display", displaySummary, s.displaySummary)
	s.handle("GET /display-link", macPage, s.displayLinkPage)
	s.handle("GET "+addrproof.Path, macPage, s.proveAddress)
	s.handle("GET /enroll", enrollPage, s.enrollPage)
	s.handle("GET /login", signInPage, s.loginPage)
	s.handle("GET /passkey.js", enrollPage, s.passkeyScript)
	s.handle("POST /api/passkey/enroll/begin", enrollCall, s.enrollBegin)
	s.handle("POST /api/passkey/enroll/finish", enrollCall, s.enrollFinish)
	s.handle("POST /api/passkey/login/begin", signInCall, s.loginBegin)
	s.handle("POST /api/passkey/login/finish", signInCall, s.loginFinish)
	s.handle("POST /api/passkey/signout", anyDevice, s.signOut)
	s.handle("GET /api/passkeys", macOnly, s.listPasskeys)
	s.handle("POST /api/passkeys/enroll", macOnly, s.newEnrollment)
	s.handle("POST /api/passkeys/revoke", macOnly, s.revokePasskey)
	s.handle("POST /api/passkeys/signout", macOnly, s.signOutPasskey)
	s.handle("GET /api/remote-access", anyDevice, s.remoteAccess)
	s.handle("POST /api/remote-access", macOnly, s.proposeRemoteAccess)
	s.handle("POST /api/display-token", macOnly, s.proposeDisplayToken)
	s.handle("POST /api/display-token/revoke", macOnly, s.revokeDisplayToken)
	s.handle("POST /api/night-hours", macOnly, s.configured(s.setNightHours))
	s.handle("POST /api/display-theme", macOnly, s.configured(s.setDisplayTheme))
	s.handle("GET /api/workers", anyDevice, s.configured(s.listWorkers))
	s.handle("POST /api/workers", macOnly, s.configured(s.addWorker))
	s.handle("POST /api/worker/connect", macOnly, s.configured(s.connectWorker))
	s.handle("POST /api/workers/cloud", macOnly, s.configured(s.withCloud(s.addCloudWorker)))
	s.handle("POST /api/worker", macOnly, s.configured(s.editWorker))
	s.handle("POST /api/worker/suggestion/dismiss", macOnly, s.configured(s.dismissSuggestion))
	s.handle("POST /api/worker/finish", macOnly, s.configured(s.finishWorker))
	s.handle("POST /api/worker/check", macOnly, s.configured(s.checkWorkerReq))
	s.handle("POST /api/worker/remove", macOnly, s.configured(s.removeWorker))
	s.handle("POST /api/worker/github", macOnly, s.configured(s.startGitHubSignIn))
	s.handle("POST /api/worker/github/token", macOnly, s.configured(s.startGitHubTokenSignIn))
	s.handle("GET /api/worker/github", macOnly, s.configured(s.gitHubSignInState))
	s.handle("POST /api/worker/github/cancel", macOnly, s.configured(s.cancelGitHubSignIn))
	s.handle("POST /api/worker/install", macOnly, s.configured(s.startInstall))
	s.handle("GET /api/worker/install", macOnly, s.configured(s.installState))
	s.handle("POST /api/worker/install/cancel", macOnly, s.configured(s.cancelInstall))
	s.handle("POST /api/worker/display/check", macOnly, s.configured(s.checkDisplay))
	s.handle("POST /api/worker/display", macOnly, s.configured(s.startDisplay))
	s.handle("GET /api/worker/display", macOnly, s.configured(s.displayRun))
	s.handle("GET /api/worker/display/state", macOnly, s.configured(s.displayState))
	s.handle("POST /api/worker/display/cancel", macOnly, s.configured(s.cancelDisplay))
	s.handle("POST /api/display-link/send", macOnly, s.configured(s.sendDisplayLink))
	s.handle("POST /api/worker/capacity", macOnly, s.aboutMachine(s.workerInBody, s.startCapacityTest))
	s.handle("GET /api/worker/capacity", macOnly, s.aboutMachine(s.workerInQuery, s.capacityTestState))
	s.handle("POST /api/worker/capacity/cancel", macOnly, s.aboutMachine(s.workerInBody, s.cancelCapacityTest))
	s.handle("POST /api/worker/capacity/dismiss", macOnly, s.aboutMachine(s.workerInBody, s.dismissCapacityTest))
	s.handle("POST /api/machine/capacity", macOnly, s.aboutMachine(s.theMac, s.startCapacityTest))
	s.handle("GET /api/machine/capacity", macOnly, s.aboutMachine(s.theMac, s.capacityTestState))
	s.handle("POST /api/machine/capacity/cancel", macOnly, s.aboutMachine(s.theMac, s.cancelCapacityTest))
	s.handle("POST /api/machine/capacity/dismiss", macOnly, s.aboutMachine(s.theMac, s.dismissCapacityTest))
	s.handle("POST /api/machine", macOnly, s.configured(s.setMachineSessions))
	s.handle("GET /manifest.webmanifest", installFile, s.manifest)
	s.handle("GET /icons/{file}", installFile, s.icon)
	s.handle("GET /sw.js", serviceWorker, s.serviceWorker)
	s.handle("GET /api/push", anyDevice, s.pushStatus)
	s.handle("POST /api/push/subscribe", anyDevice, s.pushSubscribe)
	s.handle("POST /api/push/unsubscribe", anyDevice, s.pushUnsubscribe)
	s.handle("GET /api/cloud", macOnly, s.withCloud(s.getCloud))
	s.handle("POST /api/cloud/sign-in", macOnly, s.withCloud(s.startCloudSignIn))
	s.handle("POST /api/cloud/sign-out", macOnly, s.withCloud(s.cloudSignOut))
	s.handle("GET /{$}", consolePage, s.index)
	return s
}

// queueView is a repo's queue items as the page shows them, each with what Auto waits on for it, and whether it waits
// for its tickets to settle.
func (s *Server) queueView(repo string, items []tracker.Item) []QueueItem {
	out := make([]QueueItem, len(items))
	for i, it := range items {
		out[i] = QueueItem{Item: it, Settling: it.Settling(time.Now())}
		if s.Sched != nil {
			out[i].WaitsForChange = s.Sched.WaitsOn(repo, it)
		}
	}
	return out
}

func jobView(j state.Job) Job {
	v := Job{ID: j.ID, Repo: j.Repo, Kind: j.Kind, Numbers: j.Numbers, Name: j.Name, Title: jobTitle(j), Account: j.Account, Worker: j.Worker,
		Status: string(j.Status), Error: j.Error, Worktree: j.Worktree, Branch: j.Branch, SessionID: j.SessionID,
		Started: j.Started.Format("2006-01-02T15:04:05Z"), Waiting: j.Waiting, WaitKind: j.WaitKind, PR: j.PR, PRURL: j.PRURL, Note: j.Note, Notice: strings.TrimSpace(j.Notice + " " + j.NodeNotice),
		Failed: j.Status.CountsAsFailed(), Live: j.Status.Live(), WaitsOnYou: j.Status.WaitsOnYou(), CanMerge: j.Status.CanMerge(), CanResume: j.CanResume()}
	if j.Status == state.NothingToBuild {
		v.NothingToBuild, v.Built = true, j.Built
	}
	if !j.Since.IsZero() {
		v.Since = j.Since.Format("2006-01-02T15:04:05Z")
	}
	return v
}

// addOpenPull fills in v's pull request as its repo's open ones were last read: while none is recorded on j, the open one
// j has (jobs.HasPull), so it shows before the turn that opened it ends; and whether it is a draft. Only the answer has
// it: j itself gets its pull request from the merge flow alone, and keeps that one whatever the read says.
func (s *Server) addOpenPull(v *Job, j state.Job) {
	q, _, _ := s.Jobs.LastQueue(j.Repo)
	i := slices.IndexFunc(q.Pulls, func(pr tracker.PullRequest) bool {
		if j.PR != 0 {
			return pr.Number == j.PR
		}
		return jobs.HasPull(j, pr.Number, pr.Branch, pr.Fork)
	})
	if i < 0 {
		return
	}
	pr := q.Pulls[i]
	if j.PR == 0 {
		v.PR, v.PRURL = pr.Number, fmt.Sprintf("https://github.com/%s/pull/%d", j.Repo, pr.Number)
	}
	v.PRDraft = pr.Draft
}

// state is the whole of what the page shows, GET /api/state, gzipped where accepted: see State on what that asks of
// its fields.
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	cs := s.ConfigStatus()
	answeredAt := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	if cs.Status != ConfigLoaded {
		writeJSONGzip(w, r, State{AnsweredAt: answeredAt, Config: cs, Repos: []RepoState{}, Jobs: []Job{}, Terminals: []BlankTerminal{}, UnknownWindows: []Window{},
			NeedsYou: []NeedsYou{}, UpNext: []DisplayNext{}, Accounts: []Account{}, DefaultModel: s.cfg.GlobalModel(), Version: s.Version, CanChooseFolder: s.canChooseFolder(r), Remote: s.remoteStatus(r), GuideSeen: s.guideSeen(), Machine: s.machineUse(r.Context()),
			OpenAtLogin: s.offersOpenAtLogin(r), Update: s.versionInfo(r)})
		return
	}
	repos := s.cfg.ReposByName()
	st := State{AnsweredAt: answeredAt, Config: cs, Repos: make([]RepoState, len(repos)), Jobs: []Job{}, Terminals: []BlankTerminal{}, UnknownWindows: []Window{},
		UpNext: []DisplayNext{}, Version: s.Version, Update: s.versionInfo(r), Remote: s.remoteStatus(r)}
	var all []state.Job
	var terms []state.Terminal
	if s.Jobs != nil {
		all = s.Jobs.Store.Jobs()
		st.Paused = s.Jobs.Store.Paused()
		st.AutoHeld = s.Jobs.Store.MachinesHeld()
		if s.Sched != nil {
			st.MemoryPausedOn = s.Sched.MemoryPausedOn()
		}
		st.MacTesting = s.Uses.Testing(capacity.Mac)
		st.MacSlow = s.Jobs.MacSlow()
		st.QueuesReadAt = s.queuesReadAt()
		for _, j := range all {
			if !j.Dismissed {
				v := jobView(j)
				s.addOpenPull(&v, j)
				if since, down := s.Jobs.Away(window.OfJob(j)); down {
					v.Unreachable = since.UTC().Format("2006-01-02T15:04:05Z")
				}
				v.NotResponding = s.notResponding(window.OfJob(j))
				st.Jobs = append(st.Jobs, v)
			}
		}
		terms = s.Jobs.LastTerminals() // first: an ended one's window goes, and isn't an unknown one
		for _, t := range terms {
			v := s.terminalView(t)
			v.CanMerge = s.Jobs.CanMergeTerminal(t)
			if since, down := s.Jobs.Away(window.OfTerminal(t)); down {
				v.Unreachable = since.UTC().Format("2006-01-02T15:04:05Z")
			}
			v.NotResponding = s.notResponding(window.OfTerminal(t))
			st.Terminals = append(st.Terminals, v)
		}
		st.UnknownWindows = s.unknownWindows()
		s.resourceUse(r.Context(), &st, all, terms)
	}
	st.NeedsYou = needsYou(st.Jobs, st.Terminals)
	st.Accounts = s.accountsView()
	usage := s.usageCents()
	for _, wk := range s.cfg.WorkerList() {
		st.WorkerHealth = append(st.WorkerHealth, WorkerHealth{Worker: wk.Alias, Kind: workerKind(wk), Health: s.workerHealth(wk), UsageCents: usage[wk.Alias]})
	}
	toolsOn := s.toolsOnWorkers()
	st.DefaultModel = s.cfg.GlobalModel()
	st.SkipCloseTerminalConfirm = s.cfg.SkipsCloseTerminalConfirm()
	st.CanChooseFolder = s.canChooseFolder(r)
	st.GuideSeen = s.guideSeen()
	now := time.Now().UTC()
	// Every machine being held back holds every repo back as the global Pause does: under either, a repo with Auto on finishes with its running jobs.
	pausedAll := st.Paused || st.AutoHeld
	ests := make([]estimate.Repo, len(repos))
	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Go(func() {
			rs := RepoState{RepoConfig: repoConfigView(repo), Queue: []QueueItem{}, Held: []tracker.Held{}, Skipped: s.skipped(repo.Name),
				MissingLabels: []tracker.MissingLabel{}, Triage: []ListedIssue{}, Human: []ListedIssue{}, Waiting: []ListedIssue{}, PullRequests: []OpenPullRequest{}}
			s.autoView(&rs, repo, all)
			s.appView(&rs, repo)
			rs.ToolChecks = toolChecks(toolsOn, repo, rs.AppMissing != nil)
			rs.Cloning = s.Jobs != nil && s.Jobs.Cloning(repo)
			q, read, err := s.peekQueue(r.Context(), repo)
			known := read && q.Known(err)
			// The limit is on every repo, also one whose own last read worked. Once the wait is over, the pass that follows it
			// reads again those not read since.
			refusedRead := github.IsRateLimit(err)
			until, limited := github.RateLimited()
			if limited = limited && (refusedRead || known); limited {
				rs.LimitedUntil = timeView(until)
			}
			if known && (limited || refusedRead) {
				rs.QueueReadAt = timeView(q.ReadAt)
			}
			switch {
			case !read, refusedRead && !known && !limited:
				rs.QueueReading = true
				openIssues(&rs, terms)
			case !known:
				if !limited {
					rs.Error = err.Error()
				}
				openIssues(&rs, terms)
			default:
				rs.Queue = append(rs.Queue, s.queueView(repo.Name, q.Items)...)
				rs.Held = append(rs.Held, q.Held...)
				rs.MissingLabels = append(rs.MissingLabels, q.MissingLabels...)
				rs.Triage = listedView(repo.Name, q.Triage, terms)
				rs.Human = listedView(repo.Name, q.Human, terms)
				rs.Waiting = listedView(repo.Name, q.Waiting, terms)
			}
			if s.Sched != nil {
				rs.WaitingForWorker = s.Sched.WaitingForWorker(repo, rs.Machines, q)
			}
			// On their own: a queue that couldn't be read still has them (tracker.Read).
			switch {
			case q.PullsErr != nil:
				rs.PullRequestsError = q.PullsErr.Error()
				if github.IsRateLimit(q.PullsErr) {
					rs.PullRequestsError = github.Limiting
				}
				rs.PullRequests = openReviews(repo.Name, terms)
			case !read, refusedRead && !known:
				rs.PullRequests = openReviews(repo.Name, terms)
			default:
				rs.PullRequests = pullsView(repo.Name, q.Pulls, all, terms)
			}
			if s.Jobs != nil {
				ests[i] = s.repoEstimate(&rs, repo.Name, all, q, known, pausedAll, now)
			}
			st.Repos[i] = rs
		})
	}
	wg.Wait()
	if s.Jobs != nil {
		st.Estimate = globalEstimate(ests, pausedAll)
		st.UpNext = append(st.UpNext, s.upNext(pausedAll, now)...)
	}
	writeJSONGzip(w, r, st)
}

// notResponding is the mark of a job or terminal whose window is w and whose screen can't be read now; nil: none.
func (s *Server) notResponding(w window.Window) *NotResponding {
	last, is := s.Jobs.NotResponding(w)
	if !is {
		return nil
	}
	mark := &NotResponding{}
	if !last.IsZero() {
		mark.LastRead = last.UTC().Format("2006-01-02T15:04:05Z")
	}
	return mark
}

// listedView is a repo's triage queue, or its human or waiting issues, as the page shows them: each issue with its open
// terminal, if any.
func listedView(repo string, issues []tracker.ListedIssue, terms []state.Terminal) []ListedIssue {
	out := make([]ListedIssue, len(issues))
	for i, is := range issues {
		out[i] = ListedIssue{Number: is.Number, Title: is.Title, Mine: is.Mine, CreatedAt: is.CreatedAt}
		if j := slices.IndexFunc(terms, func(t state.Terminal) bool { return t.Repo == repo && t.Issue == is.Number }); j >= 0 {
			out[i].Terminal, out[i].NeedsYou = terms[j].ID, terms[j].WaitKind != ""
		}
	}
	return out
}

// openIssues fills rs's triage, human and waiting lists while its queue isn't read (being read, or its read failed): only
// the issues whose triage or explain terminal is open, each in the list that was opened from, by the issue number the
// terminal keeps, with no title, so Open its terminal stays offered.
func openIssues(rs *RepoState, terms []state.Terminal) {
	for _, t := range terms {
		if t.Repo != rs.Name || t.Issue == 0 {
			continue
		}
		list := &rs.Triage
		switch t.Explain {
		case config.AsideHuman:
			list = &rs.Human
		case config.AsideWaiting:
			list = &rs.Waiting
		}
		*list = append(*list, ListedIssue{Number: t.Issue, Terminal: t.ID, NeedsYou: t.WaitKind != ""})
	}
	for _, list := range [][]ListedIssue{rs.Triage, rs.Human, rs.Waiting} {
		slices.SortFunc(list, func(a, b ListedIssue) int { return a.Number - b.Number })
	}
}

// pullsView is a repo's open pull requests as the page shows them, each with the running job that has it and its
// open review terminal, if any.
func pullsView(repo string, prs []tracker.PullRequest, all []state.Job, terms []state.Terminal) []OpenPullRequest {
	out := make([]OpenPullRequest, len(prs))
	for i, pr := range prs {
		out[i] = OpenPullRequest{PullRequest: pr}
		if j := slices.IndexFunc(all, func(j state.Job) bool { return j.Repo == repo && jobs.HasPull(j, pr.Number, pr.Branch, pr.Fork) }); j >= 0 {
			out[i].Job = all[j].ID
		}
		if j := slices.IndexFunc(terms, func(t state.Terminal) bool { return t.Repo == repo && t.PullRequest == pr.Number }); j >= 0 {
			out[i].Terminal, out[i].NeedsYou = terms[j].ID, terms[j].WaitKind != ""
		}
	}
	return out
}

// openReviews is the open pull requests while repo's aren't read (being read, or their read failed): only those whose
// review terminal is open, newest first, by the number each terminal keeps, as openIssues does for the issues; one known to have merged isn't open.
func openReviews(repo string, terms []state.Terminal) []OpenPullRequest {
	out := []OpenPullRequest{}
	for _, t := range terms {
		if t.Repo == repo && t.PullRequest > 0 && !t.Merged {
			pr := tracker.PullRequest{Number: t.PullRequest, Branch: t.Branch, Fork: t.Fork}
			if t.Fork || t.Apart {
				pr.Branch = "" // the terminal's own, not the pull request's
			}
			out = append(out, OpenPullRequest{PullRequest: pr, Terminal: t.ID, NeedsYou: t.WaitKind != ""})
		}
	}
	slices.SortFunc(out, func(a, b OpenPullRequest) int { return b.Number - a.Number })
	return out
}

// queue is repo's queue as last read (the refresh reads it from GitHub); a server without jobs reads it each time.
func (s *Server) queue(ctx context.Context, repo config.Repo) (tracker.Queue, error) {
	if s.Jobs == nil {
		return tracker.Read(ctx, repo, nil)
	}
	return s.Jobs.Queue(ctx, repo)
}

// peekQueue is repo's queue as last read, without waiting on GitHub for a repo never read: read is false then, and
// its first read goes on in the background (state never waits on GitHub). A server without jobs reads it each time.
func (s *Server) peekQueue(ctx context.Context, repo config.Repo) (q tracker.Queue, read bool, err error) {
	if s.Jobs == nil {
		q, err = tracker.Read(ctx, repo, nil)
		return q, true, err
	}
	return s.Jobs.PeekQueue(ctx, repo)
}

// refreshQueue reads repo's queue from GitHub again after a change made here (a skip, a repo's settings).
func (s *Server) refreshQueue(ctx context.Context, repo config.Repo) {
	if s.Jobs != nil {
		_, _ = s.Jobs.RefreshQueue(ctx, repo)
	}
}

// startAccount names the account a start ran on, for its log line: the job's, or the one asked for, or the repo's;
// "default" for the default account (a name the config keeps for it).
func (s *Server) startAccount(repo string, asked *string, j state.Job) string {
	name := j.Account
	switch {
	case j.ID != "":
	case asked != nil:
		name = *asked
	default:
		if r, ok := s.cfg.Repo(repo); ok {
			name = r.Account
		}
	}
	if name == "" {
		return "default"
	}
	return name
}

// start claims a queue item and starts its job. A refusal before anything reached GitHub, a machine that can't take the
// job among them, is 409; a job that failed (the sign-in check among the reasons) is recorded as failed and answered 409 or 502 with it.
func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	var req struct {
		itemRequest
		// Account picks the account for this job alone ("" is the default account); left out, the repo's.
		Account *string `json:"account,omitempty"`
		// Worker runs the job's session on the worker with this alias (ADR 0007); left out, on the Mac. The
		// repo must be allowed on workers (Where jobs run), and the machine must have a free slot of its own.
		Worker string `json:"worker,omitempty"`
		// Anyway starts a spec with no tickets yet, held out of the queue, whole, as an issue job of its own.
		Anyway bool `json:"anyway,omitempty"`
	}
	if !decode(w, r, &req) || !s.needJobs(w) {
		return
	}
	kind, numbers := req.item()
	// The start goes on if the page goes away: the fetch before its worktree may take a while, and a start cut short
	// there would be a failed job.
	startItem := s.Jobs.StartItemOn
	if req.Anyway {
		startItem = s.Jobs.StartAnyway
	}
	j, err := startItem(context.WithoutCancel(r.Context()), req.Repo, kind, numbers, req.Account, req.Worker)
	args := []any{"repo", req.Repo, "kind", kind, "numbers", fmt.Sprint(numbers), "account", s.startAccount(req.Repo, req.Account, j)}
	if j.ID != "" {
		args = append(args, "job", j.Name)
	}
	if req.Worker != "" {
		args = append(args, "worker", req.Worker)
	}
	logAction("start", err, args...)
	var refused jobs.Refused
	var failed jobs.Failed
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"job": jobView(j)})
	case errors.As(err, &refused):
		refuse(w, err, refused.Msg)
	case errors.As(err, &failed):
		code := http.StatusBadGateway
		if errors.Is(err, jobs.SignInRefused) {
			code = http.StatusConflict
		}
		writeJSON(w, code, map[string]any{"error": err.Error(), "job": jobView(failed.Job)})
	default:
		httpError(w, http.StatusInternalServerError, err.Error())
	}
}

// terminal is the browser terminal on a working job's session: GET /api/term?job=<id>&cols=&rows=, a WebSocket. With
// window=<tmux id> instead, it's on a window in code-factory's tmux session that no job owns: viewed and typed into
// through its own view session, never killed or moved. With terminal=<id>, it's on a blank terminal (terminals.go).
// What is known to be gone closes the socket as a session that ended does (term.Gone); what couldn't be looked up is
// refused, and the page tries again.
func (s *Server) terminal(w http.ResponseWriter, r *http.Request) {
	if s.Jobs == nil || s.Terms == nil {
		httpError(w, http.StatusNotFound, "no terminals here")
		return
	}
	adm := terminalAdmission(r)
	if id := r.URL.Query().Get("terminal"); id != "" {
		t, ok := s.Jobs.Terminal(r.Context(), id)
		if !ok {
			term.Gone(w, r, "no running blank terminal with that id")
			return
		}
		s.Terms.ServeOn(w, r, s.Jobs.TmuxOf(t.Worker), t.Pane, adm)
		return
	}
	if id := r.URL.Query().Get("window"); id != "" {
		worker := r.URL.Query().Get("worker") // none: the Mac's
		ws, err := s.Jobs.Unknown(r.Context())
		if err != nil {
			httpError(w, http.StatusServiceUnavailable, "tmux couldn't be read")
			return
		}
		i := slices.IndexFunc(ws, func(x jobs.UnknownWindow) bool { return x.ID == id && x.Worker == worker })
		if i < 0 {
			s.noWindow(w, r, id, worker)
			return
		}
		if worker != "" {
			s.Terms.ServeOn(w, r, s.Jobs.TmuxOf(worker), ws[i].Pane, adm)
			return
		}
		s.Terms.Serve(w, r, ws[i].Pane, adm)
		return
	}
	j, ok := s.Jobs.Store.Job(r.URL.Query().Get("job"))
	if !ok || j.Status.Finished() {
		term.Gone(w, r, "no running job with that id")
		return
	}
	if !j.Status.Live() || j.Pane == "" { // still starting
		httpError(w, http.StatusNotFound, "that job has no window yet")
		return
	}
	s.Terms.ServeOn(w, r, s.Jobs.TmuxOf(j.Worker), j.Pane, adm)
}

// noWindow answers a terminal's request for window id on worker ("": the Mac), which isn't among the windows no job
// owns. That alone doesn't say it is gone: a job may own it, and a worker's windows are those last read there, none
// before the first read. So its machine is asked.
func (s *Server) noWindow(w http.ResponseWriter, r *http.Request, id, worker string) {
	const why = "no window with that id that no job owns"
	if worker != "" {
		if _, ok := s.cfg.Worker(worker); !ok {
			term.Gone(w, r, why)
			return
		}
	}
	tm := s.Jobs.TmuxOf(worker)
	ws, err := tm.Windows(r.Context(), sessions.TmuxSession)
	switch {
	case tm.Unreachable(err):
		term.Unreachable(w, r, err)
	case err != nil:
		httpError(w, http.StatusServiceUnavailable, "tmux couldn't be read")
	case slices.ContainsFunc(ws, func(x tmux.Window) bool { return x.ID == id }):
		httpError(w, http.StatusNotFound, why)
	default:
		term.Gone(w, r, why)
	}
}

// terminalAccess is GET /api/term/access, which answers whoever may open a terminal. A browser can't read the status a
// WebSocket is refused with, so after a lost connection the page asks here whether this device's access ended: the
// guards refuse this route as they refuse /api/term.
func (s *Server) terminalAccess(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{})
}

// decode reads a JSON body (at most 64 KiB, no unknown fields) into v, or answers 400 or 415 and is false.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.TrimSpace(ct) != "application/json" {
		httpError(w, http.StatusUnsupportedMediaType, "send JSON")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		httpError(w, http.StatusBadRequest, "bad request: "+err.Error())
		return false
	}
	return true
}

// needJobs answers 503 and is false when this server runs no jobs (the guard's tests build one without).
func (s *Server) needJobs(w http.ResponseWriter) bool {
	if s.Jobs == nil {
		httpError(w, http.StatusServiceUnavailable, "this server runs no jobs")
		return false
	}
	return true
}

// jobAnswer answers a jobs.Manager call on one job: the job (200); 404 for an unknown job; 409 for a refusal, with
// nothing touched; otherwise 502 with the error and the job as it stands (tmux or GitHub failed part way).
func jobAnswer(w http.ResponseWriter, j state.Job, err error) {
	var notFound jobs.NotFound
	var refused jobs.Refused
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"job": jobView(j)})
	case errors.As(err, &notFound):
		httpError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &refused):
		httpError(w, http.StatusConflict, refused.Msg)
	default:
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "job": jobView(j)})
	}
}

// ServeHTTP puts the security headers on every response, refusals included, then lets the Guard decide whether the
// request reaches the routes.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w)
	if code, reason := s.guard.Admit(r); code != 0 {
		httpError(w, code, reason)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// notBuilt stands in for the page when this binary was built without it.
const notBuilt = `<!doctype html>
<html><head><meta charset="utf-8"><title>Code Factory</title></head>
<body><p>This copy of Code Factory has no page built into it. Build the page with <code>make build</code>, then
start Code Factory again.</p></body></html>
`

// index serves the page, GET / exactly.
func (s *Server) index(w http.ResponseWriter, _ *http.Request) { s.servePage(w, "index.html") }

// servePage serves the built page file, or notBuilt, with replace (old, new pairs) replaced in it.
func (s *Server) servePage(w http.ResponseWriter, file string, replace ...string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	body, err := fs.ReadFile(s.page, file)
	if err != nil {
		body = []byte(notBuilt)
	}
	body = []byte(strings.NewReplacer(replace...).Replace(string(body)))
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

// assetName is the shape of a file name under /assets/: a letter or digit, then up to 127 letters, digits, dots,
// underscores or hyphens. It keeps paths such as .. and hidden files out.
var assetName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// asset serves one of the built page's files, GET /assets/{file}, its JS and CSS gzipped where accepted. Their names are
// content-hashed, so a browser may keep one for good.
func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !assetName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	body, err := fs.ReadFile(s.page, path.Join("assets", name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if path.Ext(name) == ".woff2" {
		ct = "font/woff2" // Go knows it only where the system's own list has it
	}
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	if ext := path.Ext(name); (ext == ".js" || ext == ".css") && negotiateGzip(w, r) {
		body = s.zipped.get(name, body)
	}
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

// contentSecurityPolicy lets only the page's own files load and run, and no other site frame it: issue titles and
// session screens are text other people wrote. Favicons are data: URIs; the manifest makes the console installable.
// The service worker's message in place of a console it can't load carries a policy of its own (web/public/sw.js).
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; font-src 'self'; connect-src 'self'; manifest-src 'self'; worker-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// setSecurityHeaders sets the headers every response carries, on both listeners. Cache-Control defaults to
// no-store; the asset handler overrides it.
func setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cache-Control", "no-store")
}

// httpError answers code with {"error": msg}, the shape of every refusal the page reads.
func httpError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// refuse answers 409 with msg, why a click was refused with err. When GitHub limits requests the answer has until when too, as
// a time, for the page to say it in the viewer's own.
func refuse(w http.ResponseWriter, err error, msg string) {
	limit, ok := errors.AsType[github.RateLimit](err)
	if !ok {
		httpError(w, http.StatusConflict, msg)
		return
	}
	writeJSON(w, http.StatusConflict, map[string]string{"error": msg, "limitedUntil": timeView(limit.Until)})
}

// writeJSON answers code with v as JSON. Once the status is out an encoding error can't be reported, so it is
// dropped.
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
