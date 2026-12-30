// Package firstrun runs the first-run terminals: claude on a worker, in a terminal inside Settings, where the operator
// finishes an account's first-run setup. One belongs to no repo, is in no tmux and is kept nowhere: it lives as long as
// the page's socket to it. While it is open, whether the setup is finished is read on the worker every few seconds, and
// it ends once it is. code-factory only reads that: claude alone writes it.
package firstrun

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const (
	// checkEvery is how often an open terminal's account is read; well inside the silence its watchdog on the worker
	// allows (workers.FirstRunScript), as each read also tells the watchdog that the Mac is still there.
	checkEvery = 3 * time.Second
	checkLimit = 20 * time.Second
	endLimit   = 25 * time.Second // for FirstRunEndScript, which waits for claude there to be gone
	closeLimit = 10 * time.Second // the most Close and EndOn wait
)

// Target is the account a terminal is for: the worker, and the account's config folder there ("" the default account).
type Target struct{ Worker, ConfigDir string }

// Manager runs the first-run terminals, one per account on a worker at a time.
type Manager struct {
	Terms *term.Terminals
	// Cmd and Run run a script on a worker, over its connection (workers.SSH).
	Cmd func(ctx context.Context, worker, script string, tty bool) *exec.Cmd
	Run func(ctx context.Context, worker, script string) ([]byte, error)
	// OnFinished runs once a setup is finished and its claude is gone: the worker's readiness check.
	OnFinished func(worker string)
	// Worker is which worker an alias is now (uses.Uses.Now): one added again under it takes over no terminal of the old one's.
	Worker uses.Now

	mu     sync.Mutex
	open   map[place]*run
	closed bool
}

// place is where a terminal is open: on this very worker, for this account.
type place struct {
	worker    uses.Worker
	configDir string
}

var errClosed = errors.New("Code Factory is shutting down")

type run struct {
	once sync.Once
	stop chan struct{} // closed to end it
	gone chan struct{} // closed once nothing of it is left
}

func (r *run) end() { r.once.Do(func() { close(r.stop) }) }

// EndOn ends the terminals open on a worker that was removed, and waits for them to be gone from it.
func (m *Manager) EndOn(worker string) {
	m.mu.Lock()
	var open []*run
	for at, r := range m.open {
		if m.Worker.Ends(at.worker, worker) {
			r.end()
			open = append(open, r)
		}
	}
	m.mu.Unlock()
	wait(open)
}

// Close ends every terminal and waits for them to be gone from their workers; none opens after it.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	var open []*run
	for _, r := range m.open {
		r.end()
		open = append(open, r)
	}
	m.mu.Unlock()
	wait(open)
}

// wait waits for the runs, told to end, to be gone, for closeLimit at most.
func wait(open []*run) {
	timeout := time.NewTimer(closeLimit)
	defer timeout.Stop()
	for _, r := range open {
		select {
		case <-r.gone:
		case <-timeout.C:
			return
		}
	}
}

// begin makes t's run, once the one open for it, if any, is gone: the page connecting again, or another window, takes it
// over. It is done with once end is called. An error when ctx ends first, the Manager is closed, or the worker was removed
// (config.NotFound): that is looked at as the run is made, so EndOn finds every run there is.
func (m *Manager) begin(ctx context.Context, t Target) (r *run, end func(), err error) {
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return nil, nil, errClosed
		}
		worker, err := m.Worker.Is(t.Worker)
		if err != nil {
			m.mu.Unlock()
			return nil, nil, err
		}
		at := place{worker, t.ConfigDir}
		was := m.open[at]
		if was == nil {
			r := &run{stop: make(chan struct{}), gone: make(chan struct{})}
			if m.open == nil {
				m.open = map[place]*run{}
			}
			m.open[at] = r
			m.mu.Unlock()
			return r, func() { m.done(at, r) }, nil
		}
		was.end()
		m.mu.Unlock()
		select {
		case <-was.gone:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
}

func (m *Manager) done(at place, r *run) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.open, at)
	close(r.gone)
}

// isClosed is whether Close was called.
func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

// Serve opens the terminal for t on r's WebSocket, and returns once it is over. The caller has checked who asks, and
// that t is an account of a worker in the config.
func (m *Manager) Serve(w http.ResponseWriter, r *http.Request, t Target) {
	cur, done, err := m.begin(r.Context(), t)
	if errors.As(err, new(config.NotFound)) {
		term.Gone(w, r, err.Error())
		return
	}
	if err != nil {
		http.Error(w, errClosed.Error(), http.StatusServiceUnavailable)
		return
	}
	defer done()
	id := rand.Text()
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	finished := false // once watching is closed
	watching := make(chan struct{})
	go func() {
		defer close(watching)
		if finished = m.watch(ctx, t, id); finished {
			cur.end()
		}
	}()
	m.Terms.ServeCommand(w, r, term.Command{
		Cmd: m.Cmd(ctx, t.Worker, workers.FirstRunScript(id, t.ConfigDir), true),
		End: cur.stop,
		Ended: func(st *os.ProcessState, drew string, say func(string)) (websocket.StatusCode, string) {
			cancel()
			<-watching
			return m.ended(t, id, st, drew, finished, say)
		},
	})
	cancel()
	<-watching
}

// watch reads whether t's setup is finished every checkEvery, and is true once it is; false when ctx ends first.
func (m *Manager) watch(ctx context.Context, t Target, id string) bool {
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
		if m.read(ctx, t, workers.FirstRunCheckScript(id, t.ConfigDir), checkLimit) {
			return true
		}
	}
}

// read is whether script, a check or the end of t's terminal, says the setup is finished; false when it couldn't run.
func (m *Manager) read(ctx context.Context, t Target, script string, limit time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, err := m.Run(ctx, t.Worker, script)
	return err == nil && workers.FirstRunFinished(out)
}

// ended is what is left once the ssh running the terminal is gone, st being how: claude and its folder gone from the
// worker, and the worker checked again if the setup is finished. It answers what the page's socket closes with.
func (m *Manager) ended(t Target, id string, st *os.ProcessState, drew string, finished bool, say func(string)) (websocket.StatusCode, string) {
	end := func() bool {
		return m.read(context.Background(), t, workers.FirstRunEndScript(id, t.ConfigDir), endLimit)
	}
	if st.ExitCode() == 255 { // ssh didn't get through, or dropped: the watchdog there ends it, sooner if this gets there
		go end()
		return term.CloseUnreachable, term.CantReach
	}
	if refused, ok := sshrefusal.In("", drew); ok && !st.Success() { // nothing ran there
		return term.CloseUnreachable, term.Refused(refused)
	}
	if why := workers.FirstRunFailure(st.ExitCode()); why != "" {
		return term.CloseSetup, why
	}
	// Read once more: it may have finished since the last look, just before claude was quit or the page closed.
	finished = end() || finished
	slog.Info("a first-run terminal ended", "worker", t.Worker, "configDir", t.ConfigDir, "finished", finished)
	if finished && !m.isClosed() && m.OnFinished != nil {
		say("\x1b[?1049l\x1b[0m\x1b[2J\x1b[HSetup finished. Checking " + t.Worker + " again…\r\n")
		m.OnFinished(t.Worker)
	}
	return term.CloseEnded, "the terminal ended"
}
