package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	// loginKept is how long gh's login is kept before it is looked up again, and loginRetry how soon after a lookup that
	// failed while the last login known stands in for it.
	loginKept  = time.Hour
	loginRetry = time.Minute
	// mineTimeout is the longest a read waits for gh's login when it can do without: only Mine needs it, or the last one
	// known can be used.
	mineTimeout = 15 * time.Second
)

// macLogin is the login gh is signed in as on the Mac, kept for every repo.
var macLogin = loginMemory{read: readLogin}

// Login is the login gh is signed in as on the Mac, as remembered. It is looked up when none is known, an hour after the
// last lookup, after RefreshLogin, and after GitHub refused gh's sign-in. When that fails for a reason other than the
// sign-in, it is the last login known, and an error only with none.
func Login(ctx context.Context) (string, error) { return macLogin.get(ctx) }

// RefreshLogin has the next Login look it up again: the console's Refresh, after which a change of login in gh counts.
func RefreshLogin() { macLogin.forgetLookup() }

func readLogin(ctx context.Context) (string, error) {
	out, err := runGh(ctx, "api", "user") // not ghOut, which would tell macLogin of a refusal: it hears of it from here
	if err != nil {
		return "", err
	}
	var u ghUser
	if err := json.Unmarshal(out, &u); err != nil {
		return "", fmt.Errorf("gh api user: %w", err)
	}
	if u.Login == "" {
		return "", errors.New("gh api user: GitHub's answer names no login")
	}
	return u.Login, nil
}

// signInRefused is the error of a gh call that failed for want of a sign-in GitHub takes: gh has none, or GitHub refused it.
type signInRefused struct{ says string }

func (e *signInRefused) Error() string { return e.says }

// loginMemory keeps the login that read looks up. Calls to get that need a lookup at the same moment share one.
type loginMemory struct {
	read func(ctx context.Context) (string, error)

	mu       sync.Mutex
	login    string       // the last one known; "" for none
	due      time.Time    // when login is looked up again
	warned   bool         // a lookup failed and that was logged; none has worked since
	underWay *loginLookup // the lookup a get that needs one waits for; nil: it starts one
}

type loginLookup struct {
	done    chan struct{} // closed once login and err are set
	login   string
	err     error
	waiting int                // the calls to get waiting for it, under loginMemory.mu
	cancel  context.CancelFunc // stops it, once nobody waits
}

func (m *loginMemory) get(ctx context.Context) (string, error) {
	m.mu.Lock()
	if m.login != "" && time.Now().Before(m.due) {
		defer m.mu.Unlock()
		return m.login, nil
	}
	l := m.underWay
	if l == nil {
		l = m.start(ctx)
	}
	l.waiting++
	if m.login != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, mineTimeout)
		defer cancel()
	}
	m.mu.Unlock()

	var gaveUp error
	select {
	case <-l.done:
	case <-ctx.Done():
		gaveUp = fmt.Errorf("gh api user: %w", ctx.Err())
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	l.waiting--
	err := gaveUp
	if gaveUp == nil {
		if l.err == nil {
			return l.login, nil
		}
		err = l.err
	} else if m.underWay == l {
		if errors.Is(gaveUp, context.DeadlineExceeded) { // not a caller that went away
			m.failed(gaveUp)
		}
		if l.waiting == 0 {
			m.underWay = nil
		}
	}
	if l.waiting == 0 {
		l.cancel()
	}
	if m.login != "" {
		return m.login, nil
	}
	return "", err
}

// start starts a lookup, which goes on after ctx ends for the others that wait for it. m.mu is held.
func (m *loginMemory) start(ctx context.Context) *loginLookup {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	l := &loginLookup{done: make(chan struct{}), cancel: cancel}
	m.underWay = l
	go func() {
		defer cancel()
		login, err := m.read(ctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		l.login, l.err = login, err
		close(l.done)
		if m.underWay != l {
			return // abandoned, or begun before a Refresh: it says nothing of the login now
		}
		m.underWay = nil
		if err != nil {
			m.failed(err)
			return
		}
		m.login, m.due, m.warned = login, time.Now().Add(loginKept), false
	}()
	return l
}

// failed notes that the login couldn't be looked up: the last one known stays in use, unless GitHub refused the sign-in it
// was read with. m.mu is held.
func (m *loginMemory) failed(err error) {
	if _, refused := errors.AsType[*signInRefused](err); refused {
		m.login = ""
	}
	m.due = time.Now().Add(loginRetry)
	if !m.warned {
		m.warned = true
		slog.Warn("reading gh's login, which says which issues are yours", "lastKnownUsed", m.login != "", "error", err)
	}
}

// expire has the next get look the login up again, or wait for the lookup under way.
func (m *loginMemory) expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.due = time.Time{}
}

// forgetLookup is expire, but the next get doesn't make do with a lookup already under way.
func (m *loginMemory) forgetLookup() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.due, m.underWay = time.Time{}, nil
}
