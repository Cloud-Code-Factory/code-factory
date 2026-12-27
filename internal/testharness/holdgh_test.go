package testharness

import (
	"net/http"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/testwatch"
)

// A held gh answers once it is released, and one still held when its test ends doesn't outlive the test.
func TestHeldGhCalls(t *testing.T) {
	Parallel(t)
	var held []int
	t.Cleanup(func() { // after the server's own cleanups, as it comes before Start
		if len(held) == 0 {
			t.Error("the test ended with no gh held")
		}
		for _, pid := range held {
			if testwatch.Running(pid) {
				t.Errorf("gh %d outlived its test", pid)
			}
		}
	})
	s := Start(t, Options{Refresh: time.Hour, Repos: []Repo{{Name: "acme/widgets", Folder: GitRepo(t)}},
		Issues: map[string][]Issue{"acme/widgets": {}}})
	var st struct{ Repos []struct{ QueueReading bool } }
	s.GetJSON("/api/state", &st) // once the first read has landed

	refresh := func() chan int { // its status, or 0 if the server went away first
		code := make(chan int, 1)
		r := s.Request("POST", "/api/refresh", nil)
		r.Header.Set("Origin", s.URL)
		go func() {
			resp, err := http.DefaultClient.Do(r)
			if err != nil {
				code <- 0
				return
			}
			_ = resp.Body.Close()
			code <- resp.StatusCode
		}()
		return code
	}
	release := s.HoldGh()
	answered := refresh()
	s.WaitFor("gh to be held", func() bool { return len(s.heldGh()) > 0 })
	select {
	case code := <-answered:
		t.Fatalf("a refresh answered %d while every gh call was held", code)
	default:
	}
	release()
	if code := <-answered; code < 200 || code >= 300 {
		t.Fatalf("the refresh once released: %d", code)
	}

	before := len(s.heldGh())
	s.HoldGh()
	refresh()
	s.WaitFor("gh to be held again", func() bool { held = s.heldGh(); return len(held) > before })
}
