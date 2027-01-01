// Package state is code-factory's one local state file: the jobs, skips, Auto switches and pauses. It is
// written whole, atomically, after every change, so a crash loses nothing that was answered.
package state

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Status is where a job stands. Every property of a status is in one table (statuses): ask the status.
type Status string

// Job statuses.
const (
	Working   Status = "working"
	Failed    Status = "failed"
	Stopped   Status = "stopped"    // Stop ended it: its window is gone, its claims released, its worktree and branch kept
	NeedsYou  Status = "needs-you"  // a prompt or question waits on you (Notification hook, or the screen check), or its session stopped for your answer
	TurnEnded Status = "turn-ended" // the session's turn ended (Stop hook) and nothing waits on you

	// The PR and merge flow (internal/jobs/flow.go).
	PROpen        Status = "pr-open"        // its pull request is open; its session stopped for your answer, or Merge Auto couldn't type the merge step past a prompt
	AwaitingMerge Status = "awaiting-merge" // Merge Ask: its pull request waits for your Merge click
	Merging       Status = "merging"        // its session runs /code-factory:merge
	Merged        Status = "merged"         // GitHub says merged: claims released, window gone, clean worktree removed
	MergeStuck    Status = "merge-stuck"    // the merge couldn't finish (Waiting says why): a failed job, waiting on you
	// Stalled: the flow couldn't move the job on for a reason that is no prompt on its screen (its pull request
	// couldn't be read, say); Waiting says why. A line typed into its session sets it working again.
	Stalled Status = "stalled"
	// NothingToBuild: its session reported that there is nothing to build (Waiting is its reason), and its branch has no
	// work of its own: it waits for you to close the issues already built (Built) or end the job. A line typed into its
	// session sets it working again.
	NothingToBuild Status = "nothing-to-build"
)

// props is what a status means.
type props struct {
	live       bool // its session is running: the terminal and Stop serve it
	waitsOnYou bool // it is in the Needs you list
	failed     bool // a failed job (the two-in-a-row pause counts it)
	holdsSlot  bool // it holds one of its repo's sessions at once
	canMerge   bool // the Merge click applies to it
}

// statuses is the one table of status properties. The slot rule: a job holds a slot while its session works
// (working, merging, and turn-ended while it moves on) or while a prompt on its screen, or its session, waits for your
// answer (needs-you, pr-open); not while its pull request waits for your Merge click, on a stuck merge, on a stalled
// flow, with nothing to build, nor once it has ended.
var statuses = map[Status]props{
	Working:        {live: true, holdsSlot: true},
	NeedsYou:       {live: true, waitsOnYou: true, holdsSlot: true},
	TurnEnded:      {live: true, holdsSlot: true},
	PROpen:         {live: true, waitsOnYou: true, holdsSlot: true, canMerge: true},
	AwaitingMerge:  {live: true, waitsOnYou: true, canMerge: true},
	Merging:        {live: true, holdsSlot: true},
	MergeStuck:     {live: true, waitsOnYou: true, failed: true, canMerge: true},
	Stalled:        {live: true, waitsOnYou: true},
	NothingToBuild: {live: true, waitsOnYou: true},
	Merged:         {},
	Stopped:        {},
	Failed:         {failed: true},
}

// Live says whether a job in this status has a running session.
func (s Status) Live() bool { return statuses[s].live }

// Finished says whether a job in this status has ended: failed, stopped or merged. Only a finished job can be
// dismissed.
func (s Status) Finished() bool {
	p, ok := statuses[s]
	return ok && !p.live
}

// CountsAsFailed says whether a job in this status is a failed job: failed, or a stuck merge.
func (s Status) CountsAsFailed() bool { return statuses[s].failed }

// WaitsOnYou says whether a job in this status is in the Needs you list.
func (s Status) WaitsOnYou() bool { return statuses[s].waitsOnYou }

// CanMerge says whether the Merge click applies to a job in this status.
func (s Status) CanMerge() bool { return statuses[s].canMerge }

// HoldsSlot is the slot rule (statuses). A status the table doesn't know holds a slot: a repo never runs more
// sessions than you allowed.
func (s Status) HoldsSlot() bool {
	p, ok := statuses[s]
	return !ok || p.holdsSlot
}

// EndedAt is about when a finished job ended: when its status last changed (every change records Since), or when it
// started, for a job recorded before jobs kept Since.
func (j Job) EndedAt() time.Time {
	if j.Since.IsZero() {
		return j.Started
	}
	return j.Since
}

// Run is a time a job's session ran, from its start until the job ended.
type Run struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Resumed is whether the job was ever resumed. Such a job that ends its turns with no pull request keeps its session
// open and waits on you (Stalled), where one never resumed fails.
func (j Job) Resumed() bool { return len(j.EarlierRuns) > 0 }

// Runs is every time its session ran, oldest first; the last goes on until now while it is live.
func (j Job) Runs(now time.Time) []Run {
	to := now
	if !j.Status.Live() {
		to = j.EndedAt()
	}
	return append(slices.Clone(j.EarlierRuns), Run{From: j.Started, To: to})
}

// CanResume is whether Resume applies: the job failed or was stopped, wasn't dismissed, and had a session that started in
// a worktree. Whether those are still there is looked at only on the click. A job recorded before jobs kept
// SessionOpened had one when it was stopped, or a hook came from it.
func (j Job) CanResume() bool {
	started := (j.SessionOpened || j.Hooked || j.Status == Stopped) && !j.NeverStarted
	return (j.Status == Failed || j.Status == Stopped) && !j.Dismissed && started && j.SessionID != "" && j.Worktree != ""
}

// Steps a job's session runs after its work turn (Job.Step).
const (
	StepPullRequest = "pull-request" // /code-factory:pull-request was typed
	StepMerge       = "merge"        // /code-factory:merge was typed
)

// Job is one job: a queue item running (or once run) in its own session.
type Job struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"`    // owner/name
	Kind    string `json:"kind"`    // "spec" or "issues" (tracker.Spec, tracker.Issues)
	Numbers []int  `json:"numbers"` // the spec, or the group's issues; each claimed while the job holds it
	Name    string `json:"name"`    // its window and Remote Control name
	// Title is its spec's title, or its group's first issue's, as its queue had it when it started; empty in a job
	// recorded before jobs kept it.
	Title   string `json:"title,omitempty"`
	Account string `json:"account"` // empty: the default account
	// WindowRecord is its session's window, and the machine that is on.
	WindowRecord
	// Implementers is its machine's implementers at once as it started, which its session was told; 0 in a job recorded
	// before jobs kept it.
	Implementers int `json:"implementers,omitempty"`
	// Spool is the file on its worker its hooks append to, and SpoolRead how many bytes of it this machine has
	// handled (ADR 0007).
	Spool     string `json:"spool,omitempty"`
	SpoolRead int64  `json:"spoolRead,omitempty"`
	Status    Status `json:"status"`
	Error     string `json:"error,omitempty"` // why it failed
	Worktree  string `json:"worktree,omitempty"`
	Branch    string `json:"branch,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	PluginDir string `json:"pluginDir,omitempty"` // the plugin folder its session runs with: kept while it is live
	Claimed   bool   `json:"claimed"`             // its claims are on in GitHub
	HookToken string `json:"hookToken,omitempty"`
	// Started is when its session started or, once it was resumed, when it was last resumed.
	Started  time.Time `json:"started"`
	Waiting  string    `json:"waiting,omitempty"`  // in needs you: what waits on you
	WaitKind string    `json:"waitKind,omitempty"` // in needs you: permission_prompt, idle_prompt, elicitation_dialog, screen, trust, setup, answer, or flow
	// Asked is what its session had stopped to ask you, while a prompt on its screen has that wait's place: a menu you
	// opened there, say. The wait is back once the prompt closes with the session idle.
	Asked string    `json:"asked,omitempty"`
	Since time.Time `json:"since,omitzero"` // when its status last changed
	Step  string    `json:"step,omitempty"` // the step its session runs: "" (its work), pull-request, merge
	PR    int       `json:"pr,omitempty"`   // its pull request's number, once there is one
	PRURL string    `json:"prUrl,omitempty"`
	// StepWaits: its session wasn't responding when its next step in the merge flow was due, and nothing was typed, or
	// GitHub limited the reads that decide the step: it is taken once the session responds and GitHub may be read. Cleared
	// when its status changes.
	StepWaits bool   `json:"stepWaits,omitempty"`
	LastLine  string `json:"lastLine,omitempty"` // the last line of its last turn's last message (Stop hook); while it works, only a turn's whose end is still to be seen on its screen
	// Background: its last Stop hook came while background tasks (agents, shells, monitors) still ran, so its turn isn't over
	// though its screen may read idle. Cleared when its turn ends.
	Background bool `json:"background,omitempty"`
	// Hooked: a hook has come from its session, so the session has started (lostStop).
	Hooked bool `json:"hooked,omitempty"`
	// SessionOpened: its session's window opened, so there may be a session to resume. Not in a job recorded before jobs
	// kept it (CanResume). NeverStarted: it ended with Claude Code still at the folder-trust check or its first-run setup,
	// before its first prompt, so there is none.
	SessionOpened bool `json:"sessionOpened,omitempty"`
	NeverStarted  bool `json:"neverStarted,omitempty"`
	// EarlierRuns is when its session ran before each time the job was resumed, oldest first: none in a job that never was.
	EarlierRuns []Run `json:"earlierRuns,omitempty"`
	// TranscriptFrom is how many bytes its session's transcript had when it was last resumed: what is before that says
	// nothing of the session since.
	TranscriptFrom int64  `json:"transcriptFrom,omitempty"`
	Note           string `json:"note,omitempty"` // after the merge: whether its worktree was removed or kept; ended with nothing to build: why
	// Built are the issues a job in nothing to build says are already built, those of its own only: what Close closes.
	// Commented are those the closing comment is already on, so a Close tried again posts no second one.
	Built     []int `json:"built,omitempty"`
	Commented []int `json:"commented,omitempty"`
	// Released are the issues whose claim is already off while Claimed still says others' are on.
	Released []int `json:"released,omitempty"`
	// Closed are the issues its Close closed. Unclaiming: a Close or End job has begun to take its claims off, so they are
	// put back if its session works again instead.
	Closed     []int `json:"closed,omitempty"`
	Unclaiming bool  `json:"unclaiming,omitempty"`
	// NothingToBuild: it ended (Stopped, or Failed as its session went) while in nothing to build, so Auto leaves its
	// item alone until it changes, as after a job that failed with no pull request.
	NothingToBuild bool `json:"nothingToBuild,omitempty"`
	// Notice is what to know about the commit its branch started at (machine.Worktree's Notice), and NodeNotice about the
	// Node its session runs on now (machine.Opened's): information only, they wait on nothing.
	Notice     string `json:"notice,omitempty"`
	NodeNotice string `json:"nodeNotice,omitempty"`
	// ServerLost: it failed because the tmux server its window was on went, taking every job there with it. Nothing
	// the job did, so it doesn't count towards the failed-jobs pause.
	ServerLost bool `json:"serverLost,omitempty"`
	// Dismissed: you took this finished job off the page's Jobs list. It still counts as it did (the failed-jobs
	// rule), and its worktree and branch are as it left them.
	Dismissed bool `json:"dismissed,omitempty"`
	// RepoConfig is its repo's settings as they were when it started: it keeps them across config edits, and
	// after its repo is removed or while no config is loaded. nil in a job recorded before jobs kept them. Merge is
	// the exception: it is read live from the config, and taken from here only once the repo is out of the config.
	RepoConfig *config.Repo `json:"repoConfig,omitempty"`
}

// File is the state file's contents.
type File struct {
	Jobs  []Job  `json:"jobs"`
	Skips []Skip `json:"skips,omitempty"`
	Auto  []Auto `json:"auto,omitempty"` // each repo's Auto switch and its pauses (auto.go)
	// Terminals are the blank terminals open now (terminals.go): not jobs.
	Terminals []Terminal `json:"terminals,omitempty"`
	// WorkerMemory is what is kept of each worker's memory while jobs ran there (workermemory.go).
	WorkerMemory []WorkerMemory `json:"workerMemory,omitempty"`
	// Paused is the global Pause: nothing starts by itself while it is on.
	Paused bool `json:"paused,omitempty"`
	// GuideSeen: the getting-started guide was seen, so the page no longer opens on it (guide.go).
	GuideSeen bool `json:"guideSeen,omitempty"`
	// LoginItemAsked: you were asked about Open at login (the menu bar's question, or Finish setup), so the menu bar
	// never asks again (guide.go).
	LoginItemAsked bool `json:"loginItemAsked,omitempty"`
	// LastActivity is when there was last activity (activity.go).
	LastActivity time.Time `json:"lastActivity,omitzero"`
	// Saved is when the file was last written: the last time this code-factory is known to have run, at which a
	// restart ends a hold of every machine the file can't hold (auto.go).
	Saved time.Time `json:"saved,omitzero"`
}

// Store is the state file and its contents in memory.
type Store struct {
	path string
	mu   sync.Mutex
	f    File
	now  func() time.Time // the clock (tests set it); nil: time.Now
	// machinesHeld: every machine is held back from Auto (auto.go). Never in the file, so a restart starts with it off.
	machinesHeld bool
}

func (s *Store) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

// Open reads the state file at path, or starts an empty one.
func Open(path string) (*Store, error) { return openAt(path, nil) }

// openAt is Open with the clock now (nil: time.Now).
func openAt(path string, now func() time.Time) (*Store, error) {
	s := &Store{path: path, now: now}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.f); err != nil {
		return nil, err
	}
	// An Auto paused in a file written before paused time was kept starts its pause now, so it isn't counted as Auto time.
	// One whose pause ended with the last run (every machine held back, never kept) ends it at the last save, the last time
	// the pause is known to have been on: the time code-factory wasn't running isn't paused time.
	// It is saved now, or a restart before the next save would start that pause again later.
	at, settled := s.clock(), false
	for i := range s.f.Auto {
		a := &s.f.Auto[i]
		end := at
		if !a.PausedNow(s.f.Paused) && !a.PausedSince.IsZero() && !s.f.Saved.IsZero() && s.f.Saved.Before(at) {
			end = s.f.Saved
			if end.Before(a.PausedSince) {
				end = a.PausedSince
			}
		}
		if a.settle(s.f.Paused, end) {
			settled = true
		}
	}
	if settled {
		if err := s.save(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Jobs is every job, oldest first (a copy).
func (s *Store) Jobs() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Job, len(s.f.Jobs))
	for i, j := range s.f.Jobs {
		j.Numbers = slices.Clone(j.Numbers)
		out[i] = j
	}
	return out
}

// Job is the job with this id.
func (s *Store) Job(id string) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.Jobs, func(j Job) bool { return j.ID == id })
	if i < 0 {
		return Job{}, false
	}
	return s.f.Jobs[i], true
}

// Put adds the job, or replaces the one with its id, and saves the file.
func (s *Store) Put(j Job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.f.Jobs, func(x Job) bool { return x.ID == j.ID }); i >= 0 {
		s.noteStatus(s.f.Jobs[i].Status, j)
		s.f.Jobs[i] = j
	} else {
		s.noteStatus("", j)
		s.f.Jobs = append(s.f.Jobs, j)
	}
	return s.save()
}

// Update changes the job with this id in place, under the store's lock, and saves the file when change returns
// true. It returns the job as it now is, and false when there is no such job.
func (s *Store) Update(id string, change func(*Job) bool) (Job, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.f.Jobs, func(j Job) bool { return j.ID == id })
	if i < 0 {
		return Job{}, false, nil
	}
	j := s.f.Jobs[i]
	j.Numbers = slices.Clone(j.Numbers)
	if !change(&j) {
		return s.f.Jobs[i], true, nil
	}
	s.noteStatus(s.f.Jobs[i].Status, j)
	s.f.Jobs[i] = j
	return j, true, s.save()
}

// noteStatus is what every write of a job does with its change of status from from: it logs it, and keeps when it was
// activity.
func (s *Store) noteStatus(from Status, j Job) {
	logStatus(from, j)
	if isActivity(from, j.Status) {
		s.f.LastActivity = s.clock()
	}
}

// logStatus logs a job's change of status from from, once, with why when there is a reason: what waits on you,
// why it failed, its pull request.
func logStatus(from Status, j Job) {
	if from == j.Status {
		return
	}
	if from == "" {
		from = "none"
	}
	args := []any{"job", j.Name, "repo", j.Repo, "from", string(from), "to", string(j.Status)}
	if why := j.Waiting; why != "" {
		args = append(args, "why", why)
	} else if j.Error != "" && j.Status.CountsAsFailed() {
		args = append(args, "why", j.Error)
	}
	if j.PRURL != "" {
		args = append(args, "pr", j.PRURL)
	} else if j.PR != 0 {
		args = append(args, "pr", j.PR)
	}
	slog.Info("job status", args...)
}

func (s *Store) save() error {
	s.f.Saved = s.clock()
	b, err := json.MarshalIndent(s.f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".state-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// LiveJobOn is a live job of repo that has one of numbers, whatever GitHub says of its claim on it.
func (s *Store) LiveJobOn(repo string, numbers []int) (Job, bool) {
	for _, j := range s.Jobs() {
		if j.Repo == repo && j.Status.Live() && slices.ContainsFunc(numbers, func(n int) bool { return slices.Contains(j.Numbers, n) }) {
			return j, true
		}
	}
	return Job{}, false
}
