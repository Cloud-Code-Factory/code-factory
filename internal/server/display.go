package server

import (
	"cmp"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/tracker"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

// The wall display (ADR 0017): a display-only page for an always-on screen on the local network, opened with the display
// token. The token is a file of its own beside the remote token's, there only once the Mac has confirmed making one; it
// admits a device to GET /api/display at the LAN level, and to nothing else (routes.go, RemoteGuard).

// displayTokenFile is the display token's file in code-factory's folder; none until one is made.
const displayTokenFile = "display-token"

// The changes to the display token that widen access, so wait for the Mac to confirm them (RemoteChange.Display).
const (
	DisplayCreate  = "create"
	DisplayReplace = "replace"
)

// ReadDisplayToken is the display token in dir, nil when there is none: unlike the remote token, reading never makes one.
func ReadDisplayToken(dir string) ([]byte, error) {
	path := filepath.Join(dir, displayTokenFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseToken(path, data)
}

// displayTokenMade is when the display token in dir was made; zero when there is none.
func displayTokenMade(dir string) time.Time {
	fi, err := os.Stat(filepath.Join(dir, displayTokenFile))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime().UTC()
}

// isDisplayToken is whether candidate is the display token, compared in constant time. The file is read each time, so a
// revoke takes effect at once.
func (g *RemoteGuard) isDisplayToken(candidate string) (bool, error) {
	token, err := ReadDisplayToken(g.Dir)
	if err != nil || token == nil {
		return false, err
	}
	return subtle.ConstantTimeCompare([]byte(candidate), token) == 1, nil
}

// describeDisplay is Describe for a change to the display token.
func (c RemoteChange) describeDisplay() string {
	what := "Create a display token, which opens the wall display and nothing else."
	if c.Display == DisplayReplace {
		what = "Replace the display token: every wall display stops until it is opened with the new display link."
	}
	return what + "\nA wall display shows what Code Factory is doing, private repos' titles included, to anyone who sees the screen. " +
		"The LAN level sends the token and the titles unencrypted. It can't change anything."
}

// ProposeDisplayToken asks for a display token, or for a new one in place of the one there is: always a pending remote
// change, as it widens access. Refused while the LAN level is off, the only one a wall display works at.
func (s RemoteSwitch) ProposeDisplayToken() (RemoteChange, error) {
	var ch RemoteChange
	err := s.Cfg.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
		if !cur.LAN.Enabled {
			return cur, false, config.Invalid{Msg: "a wall display needs the LAN level: turn on On this network first"}
		}
		if s.Pending == nil {
			return cur, false, errors.New("remote access: no place for a pending change")
		}
		ch = RemoteChange{From: SettingsOf(cur), To: SettingsOf(cur), Remote: cur, Base: cur, Display: s.displayChange()}
		var err error
		ch, err = s.Pending.Put(ch)
		return cur, false, err
	})
	s.applyRead() // refused too: another process may have turned the LAN level off
	if err != nil {
		return RemoteChange{}, err
	}
	slog.Info("remote access: a display token waits for confirmation in the menu bar or the CLI", "id", ch.ID, "change", ch.Display)
	return ch, nil
}

// applyRead has the listener take the remote block EditRemote just read from the file: one another process wrote is held
// from then on, so Sync no longer sees it as changed. A block the listener was given already is left alone: applying it
// again would wait on a level that is down (a port taken, the relay unreachable), which Sync tries again anyway.
func (s RemoteSwitch) applyRead() {
	if s.Listener == nil || s.Listener.given(s.Cfg.RemoteAccess()) {
		return
	}
	if err := s.apply(); err != nil {
		slog.Error("remote access", "error", cloud.LogText(err))
	}
}

// displayChange is what making a display token now would be.
func (s RemoteSwitch) displayChange() string {
	if displayTokenMade(s.dir()).IsZero() {
		return DisplayCreate
	}
	return DisplayReplace
}

// displayStillCurrent refuses a waiting change to the display token once it would do something other than it says: the
// token was revoked, or made, since.
func (s RemoteSwitch) displayStillCurrent(c RemoteChange) error {
	if c.Display != s.displayChange() {
		return ErrRemoteChanged
	}
	return nil
}

// RevokeDisplayToken removes the display token at once, as it narrows access, and drops a waiting change to it: every
// wall display's next request is refused. Without a token it does nothing. It holds the config file's lock, as Confirm
// does, so a confirm under way can't write a token after it; a config file that doesn't load doesn't stop it.
func (s RemoteSwitch) RevokeDisplayToken() error {
	ran := false
	var err error
	if s.Cfg != nil {
		lockErr := s.Cfg.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
			ran = true
			err = s.removeDisplayToken()
			return cur, false, nil
		})
		if ran {
			s.applyRead()
		} else {
			slog.Warn("remote access: revoking the display token without the config file's lock", "error", lockErr.Error())
		}
	}
	if !ran {
		err = s.removeDisplayToken()
	}
	if err != nil {
		return err
	}
	slog.Info("remote access: the display token was revoked")
	return nil
}

// removeDisplayToken drops a waiting change to the display token, then the token's file.
func (s RemoteSwitch) removeDisplayToken() error {
	if ch, ok := s.PendingChange(); ok && ch.Display != "" {
		if err := s.Decline(ch.ID); err != nil && !errors.Is(err, ErrNoPendingChange) {
			return err
		}
	}
	if err := os.Remove(filepath.Join(s.dir(), displayTokenFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// proposeDisplayToken is POST /api/display-token on this machine's console: the pending change, never the token.
func (s *Server) proposeDisplayToken(w http.ResponseWriter, r *http.Request) {
	if s.RemoteAccess == nil {
		httpError(w, http.StatusNotFound, "no remote access here")
		return
	}
	ch, err := s.RemoteAccess.ProposeDisplayToken()
	if err != nil {
		configError(w, err)
		return
	}
	ch.Remote, ch.Base = config.Remote{}, config.Remote{}
	writeJSON(w, http.StatusOK, map[string]any{"pending": ch})
}

// revokeDisplayToken is POST /api/display-token/revoke on this machine's console.
func (s *Server) revokeDisplayToken(w http.ResponseWriter, r *http.Request) {
	if s.RemoteAccess == nil {
		httpError(w, http.StatusNotFound, "no remote access here")
		return
	}
	if err := s.RemoteAccess.RevokeDisplayToken(); err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// DisplayLinks are the display link, with the display token in its fragment: by this machine's LAN address, then by its
// .local name, which stays when the address changes. None while the LAN level doesn't listen or there is no token.
func (l *RemoteListener) DisplayLinks() ([]string, error) {
	l.mu.Lock()
	applied, on := l.applied, l.runningLocked()
	l.mu.Unlock()
	if !on || !applied.LAN.Enabled {
		return nil, nil
	}
	token, err := ReadDisplayToken(l.Dir)
	if err != nil || token == nil {
		return nil, err
	}
	var links []string
	for _, host := range []string{lanLinkHost(), LocalHostName() + ".local"} {
		link := fmt.Sprintf("http://%s/display#token=%s", net.JoinHostPort(host, strconv.Itoa(applied.LAN.Port)), token)
		if !slices.Contains(links, link) {
			links = append(links, link)
		}
	}
	return links, nil
}

// displayLinkPage is GET /display-link on the loopback listener only: the display link and its QR code, on a page of its
// own that the console's scripts can't read, as the remote link's is (remoteLinkPage).
func (s *Server) displayLinkPage(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Dest") != "document" {
		httpError(w, http.StatusForbidden, "open the display link in the browser, from the console's Settings › Wall display")
		return
	}
	var links []string
	if s.RemoteAccess != nil && s.RemoteAccess.Listener != nil {
		var err error
		if links, err = s.RemoteAccess.Listener.DisplayLinks(); err != nil {
			httpError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if len(links) == 0 {
		httpError(w, http.StatusNotFound, "no display link: it needs On this network on, in Settings › Remote access, and a display link made in Settings › Wall display")
		return
	}
	svg, err := qrSVG(links[0], "QR code of the display link")
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	anchor := func(link string) string {
		return fmt.Sprintf(`<p class="link" style="word-break: break-all"><a href="%s">%s</a></p>`, html.EscapeString(link), html.EscapeString(link))
	}
	other := ""
	if len(links) > 1 {
		other = "<p>If the Mac's address changes on your network, use its name instead:</p>\n" + anchor(links[1])
	}
	s.linkPage(w, "Code Factory: display link", "The display link", fmt.Sprintf(`<p>Open this full screen in the browser of a screen on the same network. It shows what Code Factory is doing and can't change anything. Anyone with the link can read it, issue titles included, and it isn't encrypted, so it is for a network you trust.</p>
<div class="qr" style="width: 16rem; background: #fff; padding: 1rem">%s</div>
%s
%s`, svg, anchor(links[0]), other))
}

// displayPageTag is where the built display page has its own name (displayPageName), filled in as it is served.
const displayPageTag = `<meta name="display-page" content="`

// displayPage serves the wall display's page, GET /display, with its name in it, so it can tell when the server has
// another.
func (s *Server) displayPage(w http.ResponseWriter, _ *http.Request) {
	s.servePage(w, "display.html", displayPageTag, displayPageTag+s.displayPageName())
}

// displayPageName names the built display page by its content, which names its script and stylesheet by theirs; "" when
// it isn't built.
func (s *Server) displayPageName() string {
	if s.page == nil {
		return ""
	}
	b, err := fs.ReadFile(s.page, "display.html")
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))[:16]
}

// The most rows of each list the wall display has room for (web/src/display/display.css): it never scrolls.
const (
	displayWaits    = 4 // the large one and three below it
	displayJobs     = 4
	displayFailures = 2
	displayNexts    = 3
	displayAccounts = 3
	displayWorkers  = 3
)

// displaySummary is GET /api/display: what the wall display shows, from what code-factory holds already. Reading it
// starts no work: no GitHub, tmux or Code Factory Cloud read, no job, no worker check and no connection to a worker. The one thing it reads is
// this machine's own CPU and memory, without a process listing. Only when its address last did is kept, in memory.
func (s *Server) displaySummary(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	on := "" // the worker the display is on
	if g := remoteRequest(r); g != nil {
		from := g.clientAddr(r).Unmap().WithZone("") // as ReadDisplayState and the samples have a worker's addresses
		s.noteDisplayRead(from, now)
		on = s.workerAt(from, now)
	}
	d := s.display(now, on)
	d.Mac = s.displayMachineUse(r.Context())
	writeJSON(w, http.StatusOK, d)
}

// display is the summary for a display on the worker on; "" for one anywhere else.
func (s *Server) display(now time.Time, on string) Display {
	d := Display{AnsweredAt: now.Local().Format(time.RFC3339), Dimmed: s.dimmed(now), Theme: s.displayTheme(), Page: s.displayPageName(), NeedsYou: []DisplayWait{}, Running: []DisplayJob{},
		Failed: []DisplayFailure{}, UpNext: []DisplayNext{}, Accounts: []DisplayAccount{}, Workers: []DisplayWorker{}}
	if s.Jobs != nil {
		s.displayWork(&d, now)
	}
	for _, a := range s.accountsView() {
		v := DisplayAccount{Name: a.Name, Left: []DisplayLeft{}}
		for _, u := range a.Usage {
			v.Left = append(v.Left, DisplayLeft{Window: u.Window, Percent: int(math.Round(min(max(100-u.UsedPercentage, 0), 100)))})
		}
		d.Accounts = append(d.Accounts, v)
	}
	usage := s.usageCents()
	for _, wk := range s.cfg.WorkerList() {
		health := s.workerHealth(wk)
		v := DisplayWorker{Name: wk.Alias, Kind: workerKind(wk), Health: health, UsageCents: usage[wk.Alias]}
		if health == "ok" {
			v.Figures = s.displayWorkerFigures(wk.Alias, now)
		}
		d.Workers = append(d.Workers, v)
	}
	if on != "" {
		d.Graph = s.workerGraph(on, now)
	}
	// When some are left out, never the ones worth knowing about: the workers with a problem and the one the display is on,
	// the accounts with least left.
	if len(d.Accounts) > displayAccounts {
		slices.SortStableFunc(d.Accounts, func(a, b DisplayAccount) int { return cmp.Compare(a.least(), b.least()) })
	}
	if len(d.Workers) > displayWorkers {
		rank := map[string]int{"problem": 0, "setting-up": 1, "checking": 1, "ok": 2}
		slices.SortStableFunc(d.Workers, func(a, b DisplayWorker) int { return cmp.Compare(rank[a.Health], rank[b.Health]) })
		if i := slices.IndexFunc(d.Workers, func(w DisplayWorker) bool { return w.Name == on }); i >= displayWorkers {
			d.Workers[displayWorkers-1] = d.Workers[i]
		}
	}
	d.Accounts, d.AccountCount = firstRows(d.Accounts, displayAccounts)
	d.Workers, d.WorkerCount = firstRows(d.Workers, displayWorkers)
	return d
}

// least is what is left of a's fuller usage window, in percent; 101, after every other, while its usage isn't known.
func (a DisplayAccount) least() int {
	least := 101
	for _, w := range a.Left {
		least = min(least, w.Percent)
	}
	return least
}

// firstRows is the first most of list, and how many there are in all.
func firstRows[T any](list []T, most int) ([]T, int) { return list[:min(len(list), most)], len(list) }

// displayWork fills in d's jobs, finish, Needs you and Up next, by the console's own views of them, so the two agree.
func (s *Server) displayWork(d *Display, now time.Time) {
	store := s.Jobs.Store
	all := store.Jobs()
	stored := map[string]state.Job{}
	pulls := map[string]int{} // each job's pull request, as the console shows it (addOpenPull)
	var views []Job
	for _, j := range all {
		if !j.Dismissed {
			v := jobView(j)
			s.addOpenPull(&v, j)
			stored[j.ID], pulls[j.ID] = j, v.PR
			views = append(views, v)
		}
	}
	// As the state file has them: the screen check drops those that ended, and reading their windows here would reach
	// out to workers.
	terms := map[string]state.Terminal{}
	var termViews []BlankTerminal
	for _, t := range store.Terminals() {
		if window.OfTerminal(t).Open() {
			terms[t.ID] = t
			termViews = append(termViews, s.terminalView(t))
		}
	}
	for _, n := range needsYou(views, termViews) {
		v := DisplayWait{Repo: n.Repo, Numbers: []int{}, Seconds: secondsSince(n.Since, now)}
		if j, ok := stored[n.Job]; ok {
			v.Numbers, v.PullRequest, v.Title, v.Wait = j.Numbers, pulls[j.ID], jobTitle(j), displayWait(j.Status, j.WaitKind)
		} else {
			t := terms[n.Terminal]
			v.PullRequest, v.Title, v.Wait = t.PullRequest, s.terminalTitle(t), displayWait("", t.WaitKind)
			if t.Issue > 0 {
				v.Numbers = []int{t.Issue}
			}
		}
		d.NeedsYou = append(d.NeedsYou, v)
	}
	for _, v := range views {
		j := stored[v.ID]
		switch {
		case v.WaitsOnYou:
		case v.Live:
			_, down := s.Jobs.Away(window.OfJob(j))
			d.Running = append(d.Running, DisplayJob{Repo: j.Repo, Numbers: j.Numbers, Title: jobTitle(j), Worker: j.Worker, WorkerKind: s.jobWorkerKind(j.Worker),
				Status: v.Status, Seconds: secondsSince(v.Started, now), Unreachable: down})
		case v.Failed:
			d.Failed = append(d.Failed, DisplayFailure{Repo: j.Repo, Title: jobTitle(j)})
		}
	}
	slices.Reverse(d.Failed)
	d.AutoPaused = store.Paused() || store.MachinesHeld()
	if finish := s.lastFinish(all, d.AutoPaused, now); !finish.IsZero() {
		d.Finish = finish.Local().Format(time.RFC3339)
	}
	d.UpNext = append(d.UpNext, s.upNext(d.AutoPaused, now)...)

	d.NeedsYou, d.NeedsYouCount = firstRows(d.NeedsYou, displayWaits)
	jobRows, failures, nexts := displayJobs, displayFailures, displayNexts
	if d.NeedsYouCount > 0 {
		jobRows, failures, nexts = 0, 0, 0 // Needs you takes their place: only their counts show
	}
	d.Running, d.RunningCount = firstRows(d.Running, jobRows)
	d.Failed, d.FailedCount = firstRows(d.Failed, failures)
	d.UpNext, d.UpNextCount = firstRows(d.UpNext, nexts)
}

// upNext is the next item of each repo that has one in its queue as last read, the repos with Auto on first. A repo's
// next is the first Auto would start; when Auto leaves them all alone for now, the first.
func (s *Server) upNext(held bool, now time.Time) []DisplayNext {
	var on, off []DisplayNext
	for _, repo := range s.cfg.ReposByName() {
		q, _, _ := s.Jobs.LastQueue(repo.Name)
		// An item a live job still has can be back in the queue (a Close or End job refused halfway): it runs, so it
		// isn't next.
		items := slices.DeleteFunc(slices.Clone(q.Items), func(it tracker.Item) bool {
			_, held := s.Jobs.Store.LiveJobOn(repo.Name, it.Numbers())
			return held
		})
		if len(items) == 0 {
			continue
		}
		i := max(0, slices.IndexFunc(items, func(it tracker.Item) bool {
			return !it.Settling(now) && (s.Sched == nil || s.Sched.WaitsOn(repo.Name, it) == "")
		}))
		v := DisplayNext{Repo: repo.Name, Numbers: items[i].Numbers(), Title: items[i].Heading(), Auto: "off"}
		a := s.Jobs.Store.AutoOf(repo.Name)
		if !a.On {
			off = append(off, v)
			continue
		}
		v.Auto = "on"
		if a.PausedNow(held) {
			v.Auto = "paused"
		}
		on = append(on, v)
	}
	return append(on, off...)
}

// jobTitle is a job's title, or its window's name for a job recorded before jobs kept their title.
func jobTitle(j state.Job) string {
	if j.Title != "" {
		return j.Title
	}
	return j.Name
}

// terminalTitle is the title of the issue or pull request t is for, as its repo's queue was last read, else its name.
func (s *Server) terminalTitle(t state.Terminal) string {
	q, _, _ := s.Jobs.LastQueue(t.Repo)
	if t.Issue > 0 {
		for _, list := range [][]tracker.ListedIssue{q.Triage, q.Human, q.Waiting} {
			if i := slices.IndexFunc(list, func(is tracker.ListedIssue) bool { return is.Number == t.Issue }); i >= 0 {
				return list[i].Title
			}
		}
	}
	if t.PullRequest > 0 {
		if i := slices.IndexFunc(q.Pulls, func(p tracker.PullRequest) bool { return p.Number == t.PullRequest }); i >= 0 {
			return q.Pulls[i].Title
		}
	}
	return t.Name
}

// displayWait is the kind of wait the wall display names, from a job's status ("" for a terminal) and its wait kind.
func displayWait(status state.Status, kind string) string {
	switch status {
	case state.AwaitingMerge:
		return "merge"
	case state.MergeStuck:
		return "merge-stuck"
	case state.Stalled:
		return "stalled"
	case state.NothingToBuild:
		return "nothing-to-build"
	case state.PROpen:
		if kind != jobs.WaitAnswer { // the merge step couldn't be typed past a prompt
			return "screen"
		}
	}
	switch kind {
	case "permission_prompt":
		return "permission"
	case "elicitation_dialog", jobs.WaitAnswer:
		return "question"
	case "idle_prompt":
		return "input"
	case "screen", jobs.WaitTrust, jobs.WaitSetup:
		return kind
	}
	return "other"
}

// secondsSince is how long ago at was, a time as the page's views have it; 0 when it has none.
func secondsSince(at string, now time.Time) int64 {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return 0
	}
	return max(0, int64(now.Sub(t)/time.Second))
}

// workerKind is which of the two kinds of worker wk is: a cloud worker, or the operator's own, a Fly Sprite they set up
// included.
func workerKind(wk config.Worker) string {
	if wk.Cloud != nil {
		return "cloud"
	}
	return "own"
}

// jobWorkerKind is the kind of the worker a job runs on; "" for the Mac, or for a worker no longer in the config.
func (s *Server) jobWorkerKind(alias string) string {
	wk, ok := s.cfg.Worker(alias)
	if !ok {
		return ""
	}
	return workerKind(wk)
}

// workerHealth is a worker's health, for the summary and the state: being set up, else as its last readiness check found
// it, which it never runs.
func (s *Server) workerHealth(wk config.Worker) string {
	if wk.SettingUp {
		return "setting-up"
	}
	if st, ok := s.cloudWorkerState(wk.Alias); ok && st.State != "" {
		if st.State == "failed" {
			return "problem"
		}
		return "checking"
	}
	if s.Workers == nil {
		return "checking"
	}
	rd, ok := s.Workers.Last(wk.Alias)
	status := rd.Status
	if status == workers.Asleep && rd.LastStatus != "" {
		status = rd.LastStatus // asleep is well, unless its last check found otherwise
	}
	switch {
	case !ok:
		return "checking"
	case status == workers.Ready || status == workers.Asleep:
		return "ok"
	}
	return "problem"
}
