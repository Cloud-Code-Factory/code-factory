package menubar

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
)

// Quit asks the installed console to quit once, before the server stops, and only when this process serves the
// console: not when a signal or an update's restart ends the menu, not from "Running already" or "Didn't start" (which
// never serve), and not once the server has stopped with an error.
func TestQuitClosesTheInstalledConsole(t *testing.T) {
	const url = "http://127.0.0.1:7390/#token=abc"
	untilStopped := func(ctx context.Context) error { <-ctx.Done(); return nil }
	for _, c := range []struct {
		name   string
		serve  func(ctx context.Context) error // nil: this process serves nothing
		signal bool                            // the menu ends by a signal, not by Quit
		closes bool
	}{
		{name: "Quit", serve: untilStopped, closes: true},
		{name: "a signal or an update's restart", serve: untilStopped, signal: true},
		{name: "Running already or Didn't start"},
		{name: "stopped with an error", serve: func(context.Context) error { return errors.New("port gone") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				var closed []string
				a := App{CloseConsole: func(u string) error {
					if ctx.Err() != nil {
						t.Error("closed after the server was told to stop")
					}
					closed = append(closed, u)
					return nil
				}}
				var s serving
				if c.serve != nil {
					go s.serve(ctx, Started{URL: url, Serve: c.serve})
				}
				clicked := make(chan struct{}, 1)
				go a.quitOnClick(ctx, clicked, &s, stop)
				synctest.Wait()
				if c.signal {
					stop()
					synctest.Wait()
				}
				clicked <- struct{}{}
				synctest.Wait()
				if ctx.Err() == nil {
					t.Error("still running")
				}
				if want := map[bool]int{true: 1}[c.closes]; len(closed) != want || want == 1 && closed[0] != url {
					t.Errorf("closed %q, want %d", closed, want)
				}
			})
		})
	}
}

// A close that fails is logged, one that hangs is given up on, and with none given Quit is as it was: each time Code
// Factory quits.
func TestQuitWhenClosingFails(t *testing.T) {
	for _, c := range []struct {
		name   string
		close  func(string) error
		logged string
	}{
		{"none", nil, ""},
		{"fails", func(string) error { return errors.New("refused") }, "refused"},
		{"hangs", func(string) error { time.Sleep(time.Minute); return nil }, "no answer in 1s"},
	} {
		t.Run(c.name, func(t *testing.T) {
			logs := logtest.Capture(t)
			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				var s serving
				go s.serve(ctx, Started{URL: "http://127.0.0.1:7390/", Serve: func(ctx context.Context) error { <-ctx.Done(); return nil }})
				synctest.Wait()
				clicked := make(chan struct{}, 1)
				clicked <- struct{}{}
				start := time.Now()
				App{CloseConsole: c.close}.quitOnClick(ctx, clicked, &s, stop)
				if ctx.Err() == nil {
					t.Error("still running")
				}
				if d := time.Since(start); d > closeWait {
					t.Errorf("quitting waited %s", d)
				}
				time.Sleep(time.Minute) // the hung close ends inside the bubble
			})
			got := logs.Find("close the installed console")
			if c.logged == "" && len(got) != 0 || c.logged != "" && (len(got) != 1 || got[0].Attrs["error"] != c.logged) {
				t.Errorf("logged %v, want %q", logs.All(), c.logged)
			}
		})
	}
}
