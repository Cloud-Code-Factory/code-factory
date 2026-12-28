package menubar

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// serving is the console this process serves, while it does: what Quit closes the installed console of. It stays
// empty in "Running already" and "Didn't start", and is empty again once the server has stopped.
type serving struct{ url atomic.Pointer[string] }

// serve runs st's server until ctx ends or it fails.
func (s *serving) serve(ctx context.Context, st Started) error {
	s.url.Store(&st.URL)
	defer s.url.Store(nil)
	return st.Serve(ctx)
}

// closeWait is how long Quit gives CloseConsole to send its request, so the process doesn't end before it's sent.
const closeWait = time.Second

// quitOnClick waits for the menu's Quit: it asks the installed console to quit, if this process serves the console,
// then calls stop, which ends the menu and the server. When ctx ends first (a signal, which an update's restart sends
// too), the installed console is left alone.
func (a App) quitOnClick(ctx context.Context, clicked <-chan struct{}, s *serving, stop func()) {
	select {
	case <-ctx.Done():
		return
	case <-clicked:
	}
	defer stop()
	if url := s.url.Load(); url != nil && a.CloseConsole != nil && ctx.Err() == nil {
		a.closeConsole(*url, closeWait)
	}
}

// closeConsole runs CloseConsole, for wait at most. A failure is logged, and Code Factory quits all the same.
func (a App) closeConsole(url string, wait time.Duration) {
	done := make(chan error, 1)
	go func() { done <- a.CloseConsole(url) }()
	select {
	case err := <-done:
		if err != nil {
			slog.Error("close the installed console", "error", err.Error())
		}
	case <-time.After(wait):
		slog.Error("close the installed console", "error", "no answer in "+wait.String())
	}
}
