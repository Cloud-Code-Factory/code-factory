package workers

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Reach is whether each worker can be reached, as the last command to it found, and since when. A worker
// that drops off (the network, the worker asleep, this machine asleep) keeps its jobs: they show it unreachable,
// and code-factory tries again with backoff (Due) until a command gets through. Its zero value is ready to use, and
// a nil Reach has every worker reachable.
type Reach struct {
	mu sync.Mutex
	m  map[string]*reachState
	up map[string]answers
	// unread is, for each worker whose last read (NoteRead) failed though it answered, the run of those.
	unread map[string]failedReads
}

// failedReads is how many reads of a worker's jobs in a row failed, and why the last did.
type failedReads struct {
	n   int
	msg string
}

// failingAfter is how many reads in a row fail before it is said (ReadsFailing): with one every 2 seconds, about 10
// seconds, so a passing failure isn't.
const failingAfter = 5

// maxReadError is the most of a failed read's error kept, in bytes: it may quote a whole line of what the worker said.
const maxReadError = 300

// answers is the run of answers a worker has given since it last came back.
type answers struct {
	from, last time.Time // from is zero when it hasn't been down
}

type reachState struct {
	since time.Time // when it went unreachable
	msg   string    // what ssh said
	wait  time.Duration
	next  time.Time // when to try it again
}

// Backoff between tries of an unreachable worker: the first, doubled each time, up to the last.
const (
	firstRetry = time.Second
	lastRetry  = 30 * time.Second
)

// Note records what a command to alias found: an ssh that didn't get through (IsUnreachable) puts the worker down,
// from the first such on, and makes its next try wait longer, once for each wait however many commands under way fail
// together; anything else (the command ran, whether or not it
// failed) puts it up. It is true when that changed whether the worker can be reached.
func (r *Reach) Note(alias string, err error) (changed bool) {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	st := r.m[alias]
	if IsUnreachable(err) {
		delete(r.unread, alias) // reads before an outage and after it aren't in a row
	}
	if err == nil || !IsUnreachable(err) {
		run := r.up[alias]
		run.last = now
		if st != nil {
			run.from = now
		}
		if r.up == nil {
			r.up = map[string]answers{}
		}
		r.up[alias] = run
		delete(r.m, alias)
		return st != nil
	}
	if st == nil {
		if r.m == nil {
			r.m = map[string]*reachState{}
		}
		st = &reachState{since: now, wait: firstRetry / 2}
		r.m[alias] = st
		changed = true
	}
	st.msg = err.Error()
	if !now.Before(st.next) {
		st.wait = min(2*st.wait, lastRetry)
		st.next = now.Add(st.wait)
	}
	return changed
}

// Down is since when alias can't be reached, and what ssh said; false when it can.
func (r *Reach) Down(alias string) (since time.Time, msg string, down bool) {
	if r == nil {
		return time.Time{}, "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.m[alias]
	if st == nil {
		return time.Time{}, "", false
	}
	return st.since, st.msg, true
}

// Answered is whether alias has answered a command since t, without having been down since.
func (r *Reach) Answered(alias string, t time.Time) bool {
	run := r.run(alias)
	return run.last.After(t) && !run.from.After(t)
}

// CameBack is whether alias has been down and answered again since t.
func (r *Reach) CameBack(alias string, t time.Time) bool { return r.run(alias).from.After(t) }

func (r *Reach) run(alias string) answers {
	if r == nil {
		return answers{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.up[alias]
}

// Due says whether to try alias now: always while it is reachable, and once its backoff has passed while it isn't.
func (r *Reach) Due(alias string) bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.m[alias]
	return st == nil || !time.Now().Before(st.next)
}

// NoteRead records whether what alias's jobs do (their hooks, screens and usage) could be read, once it answered.
func (r *Reach) NoteRead(alias string, err error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		delete(r.unread, alias)
		return
	}
	if r.unread == nil {
		r.unread = map[string]failedReads{}
	}
	msg := err.Error()
	if len(msg) > maxReadError {
		msg = strings.ToValidUTF8(msg[:maxReadError], "") + "…"
	}
	r.unread[alias] = failedReads{n: r.unread[alias].n + 1, msg: msg}
}

// ReadsFailing is whether reads of what alias's jobs do keep failing though it answers, and why the last did.
func (r *Reach) ReadsFailing(alias string) (msg string, failing bool) {
	if r == nil {
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f := r.unread[alias]
	return f.msg, f.n >= failingAfter
}

// KeepReads drops the failed reads of every worker but those in aliases: the others have nothing left to read.
func (r *Reach) KeepReads(aliases []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.unread, func(alias string, _ failedReads) bool { return !slices.Contains(aliases, alias) })
}

// Forget drops what is known of alias: it was removed.
func (r *Reach) Forget(alias string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.m, alias)
	delete(r.up, alias)
	delete(r.unread, alias)
}
