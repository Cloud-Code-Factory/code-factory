package github

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeLogin is what GitHub answers a memory's lookups with, after a wait, and how many there were.
type fakeLogin struct {
	login   string
	err     error
	takes   time.Duration
	lookups int
}

func (f *fakeLogin) memory() *memory[string] {
	return &memory[string]{warn: warnLogin, read: func(ctx context.Context) (string, error) {
		f.lookups++
		login, err := f.login, f.err
		select {
		case <-time.After(f.takes):
			return login, err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}}
}

// is checks what m answers, and how many lookups there were by then.
func (f *fakeLogin) is(t *testing.T, m *memory[string], want string, lookups int) {
	t.Helper()
	got, err := m.get(context.Background())
	if got != want || (err != nil) != (want == "") || f.lookups != lookups {
		t.Errorf("%q, %v after %d lookups; want %q after %d", got, err, f.lookups, want, lookups)
	}
}

// The login is kept for an hour, then looked up again.
func TestTheLoginIsKeptForAnHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeLogin{login: "alex"}
		m := f.memory()
		f.is(t, m, "alex", 1)
		f.login = "robin"
		time.Sleep(59 * time.Minute)
		f.is(t, m, "alex", 1)
		time.Sleep(2 * time.Minute)
		f.is(t, m, "robin", 2)
	})
}

// Reads at the same moment share one lookup, and one that gives up doesn't take it from the others.
func TestReadsShareALoginLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeLogin{login: "alex", takes: 10 * time.Second}
		m := f.memory()
		var wg sync.WaitGroup
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if login, err := m.get(ctx); login != "" || !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("the read that gave up: %q, %v", login, err)
			}
		})
		for range 5 {
			wg.Go(func() { f.is(t, m, "alex", 1) })
		}
		wg.Wait()
	})
}

// A lookup nobody waits for any more is stopped, and the next read starts another.
func TestAnAbandonedLoginLookupIsStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeLogin{login: "alex", takes: time.Minute}
		m := f.memory()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, err := m.get(ctx); err == nil {
			t.Error("no error from a read that gave up")
		}
		synctest.Wait() // the test fails if the lookup is left running
		f.takes = 0
		f.is(t, m, "alex", 2)
	})
}

// A lookup that fails or stalls leaves the last login in use, and isn't tried again on every read; one GitHub refused the
// sign-in of doesn't.
func TestTheLastLoginOutlivesAFailedLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeLogin{login: "alex"}
		m := f.memory()
		f.is(t, m, "alex", 1)

		time.Sleep(2 * kept)
		f.err = errors.New("error connecting to api.github.com")
		f.is(t, m, "alex", 2)
		f.is(t, m, "alex", 2)

		time.Sleep(2 * retry)
		f.err, f.takes = nil, time.Hour // a stalled network
		began := time.Now()
		f.is(t, m, "alex", 3)
		if took := time.Since(began); took != staleTimeout {
			t.Errorf("a stalled lookup held the read up for %v, want %v", took, staleTimeout)
		}
		f.is(t, m, "alex", 3)

		f.err, f.takes = &callError{name: "api user", says: "gh: Bad credentials (HTTP 401)", refused: true}, 0
		m.expire()
		f.is(t, m, "", 4)
		f.err = errors.New("error connecting to api.github.com")
		f.is(t, m, "", 5) // none is known now
		f.err, f.login = nil, "robin"
		f.is(t, m, "robin", 6)
	})
}

// A Refresh during a lookup makes another: the one under way may have read the login from before a change.
func TestALookupUnderWayIsntTakenForARefreshs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeLogin{login: "alex", takes: 10 * time.Second}
		m := f.memory()
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = m.get(context.Background()) })
		time.Sleep(time.Second)
		synctest.Wait() // the lookup has read f
		f.login = "robin"
		m.forgetLookup()
		f.is(t, m, "robin", 2)
		wg.Wait()
		f.is(t, m, "robin", 2)
	})
}

// Requests refused with the same sign-in have it looked up again once, also one that took it as another's lookup was about
// to begin and is refused only after that has answered.
func TestWhatWasRefusedIsLookedUpAgainOnce(t *testing.T) {
	f := &fakeLogin{login: "old"}
	m := f.memory()
	_, first, _ := m.getFrom(t.Context())
	_, second, _ := m.getFrom(t.Context())
	for _, from := range []int{first, second} {
		if got, _, err := m.again(t.Context(), from); got != "old" || err != nil {
			t.Errorf("%q, %v", got, err)
		}
	}
	if f.lookups != 2 {
		t.Errorf("%d lookups, want 2", f.lookups)
	}
	_, third, _ := m.getFrom(t.Context())
	_, _, _ = m.again(t.Context(), third)
	if f.lookups != 3 {
		t.Errorf("%d lookups after what the second gave was refused, want 3", f.lookups)
	}
}
