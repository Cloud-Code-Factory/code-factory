// Package firstrun runs the first-run terminals: claude on a worker, in a terminal inside Settings, where the operator
// finishes an account's first-run setup. One belongs to no repo, is in no tmux and is kept nowhere: it lives as long as
// the page's socket to it. While it is open, whether the setup is finished is read on the worker every few seconds, and
// it ends once it is. code-factory only reads that: claude alone writes it.
package firstrun

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
)

const (
	// checkEvery is how often an open terminal's account is read; well inside the silence its watchdog on the worker
	// allows (workers.FirstRunScript), as each read also tells the watchdog that this machine is still there.
	checkEvery = 3 * time.Second
	checkLimit = 20 * time.Second
	endLimit   = 25 * time.Second // for FirstRunEndScript, which waits for claude there to be gone
	closeLimit = 10 * time.Second // the most Close waits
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

	mu     sync.Mutex
	open   map[Target]*run
	closed bool
}

type run struct {
	once sync.Once
	stop chan struct{} // closed to end it
	gone chan struct{} // closed once nothing of it is left
}

func (r *run) end() { r.once.Do(func() { close(r.stop) }) }

// On is whether a terminal is open on the worker.
func (m *Manager) On(worker string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for t := range m.open {
		if t.Worker == worker {
			return true
		}
	}
	return false
}

// EndOn ends the terminals open on the worker, without waiting for them: it was removed.
func (m *Manager) EndOn(worker string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for t, r := range m.open {
		if t.Worker == worker {
			r.end()
		}
	}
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
// over. false when ctx ends first or the Manager is closed.
func (m *Manager) begin(ctx context.Context, t Target) (*run, bool) {
	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return nil, false
		}
		was := m.open[t]
		if was == nil {
			r := &run{stop: make(chan struct{}), gone: make(chan struct{})}
			if m.open == nil {
				m.open = map[Target]*run{}
			}
			m.open[t] = r
			m.mu.Unlock()
			return r, true
		}
		was.end()
		m.mu.Unlock()
		select {
		case <-was.gone:
		case <-ctx.Done():
			return nil, false
		}
	}
}

func (m *Manager) done(t Target, r *run) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.open, t)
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
	cur, ok := m.begin(r.Context(), t)
	if !ok {
		http.Error(w, "Code Factory is shutting down", http.StatusServiceUnavailable)
		return
	}
	defer m.done(t, cur)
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
		Ended: func(st *os.ProcessState, say func(string)) (websocket.StatusCode, string) {
			cancel()
			<-watching
			return m.ended(t, id, st, finished, say)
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
func (m *Manager) ended(t Target, id string, st *os.ProcessState, finished bool, say func(string)) (websocket.StatusCode, string) {
	end := func() bool {
		return m.read(context.Background(), t, workers.FirstRunEndScript(id, t.ConfigDir), endLimit)
	}
	if st.ExitCode() == 255 { // ssh didn't get through, or dropped: the watchdog there ends it, sooner if this gets there
		go end()
		return term.CloseUnreachable, "the worker can't be reached"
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
