package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// refusal is an answer of GitHub's.
type refusal struct {
	status int
	header map[string]string
	body   string
}

const (
	secondary = `{"message":"You have exceeded a secondary rate limit. Please wait a few minutes before you try again. (request ID 1A2B)"}`
	primary   = `{"message":"API rate limit exceeded for user ID 1."}`
)

func (r refusal) response(req *http.Request) *http.Response {
	h := http.Header{}
	for k, v := range r.header {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: r.status, Header: h, Body: io.NopCloser(strings.NewReader(r.body)), Request: req}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// limited is a client whose GitHub answers with now, with no network, so that a test's clock can be a fake one, and how
// many requests reached it. The test ends once no wait is left.
type limited struct {
	*client
	now  atomic.Pointer[refusal]
	sent atomic.Int32
}

func startLimited(t *testing.T, now refusal) *limited {
	l := &limited{}
	t.Cleanup(func() {
		until, _ := l.limit.waiting()
		time.Sleep(time.Until(until))
	})
	l.now.Store(&now)
	l.client = newClient(func(context.Context) (signIn, error) {
		return signIn{api: "https://api.github.invalid", token: "t"}, nil
	})
	l.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		l.sent.Add(1)
		return l.now.Load().response(r), nil
	})}
	return l
}

func (l *limited) read(t *testing.T) error {
	t.Helper()
	_, _, err := get[struct{}](t.Context(), l.client, "repos/a/b")
	return err
}

// waits is how long the wait that a read has just begun is.
func (l *limited) waits(t *testing.T) time.Duration {
	t.Helper()
	e, ok := errors.AsType[RateLimit](fmt.Errorf("wrapped: %w", l.read(t)))
	if !ok {
		t.Fatal("the read met no rate limit")
	}
	return time.Until(e.Until)
}

var ok = refusal{status: 200, body: `{}`}

// What it says has the time on the Mac's clock, as the console writes times.
func TestARateLimitSaysWhenGitHubIsAskedAgain(t *testing.T) {
	for hour, says := range map[int]string{0: "12:15 AM", 9: "9:15 AM", 12: "12:15 PM", 15: "3:15 PM"} {
		want := "GitHub is limiting requests for now. Trying again at " + says + "."
		if got := (RateLimit{Until: time.Date(2026, 12, 19, hour, 15, 0, 0, time.Local)}).Error(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// How long the wait is, by what the refusal's headers say, whichever way GitHub says it is a rate limit.
func TestTheWaitFollowsTheHeaders(t *testing.T) {
	in := func(d time.Duration) string { return strconv.FormatInt(time.Now().Add(d).Unix(), 10) }
	for name, c := range map[string]struct {
		r    func() refusal
		want time.Duration
	}{
		"Retry-After": {func() refusal {
			return refusal{403, map[string]string{"Retry-After": "90", "X-RateLimit-Remaining": "0", "X-RateLimit-Reset": in(time.Hour)}, secondary}
		}, 90 * time.Second},
		"Retry-After alone": {func() refusal { return refusal{403, map[string]string{"Retry-After": "30"}, `{"message":"No"}`} }, 30 * time.Second},
		"the reset": {func() refusal {
			return refusal{403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": in(20 * time.Minute)}, primary}
		}, 20 * time.Minute},
		"the reset, by GitHub's clock": {func() refusal {
			return refusal{429, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": in(-50 * time.Minute),
				"Date": time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)}, primary}
		}, 10 * time.Minute},
		"a reset with requests left": {func() refusal {
			return refusal{403, map[string]string{"X-RateLimit-Remaining": "12", "X-RateLimit-Reset": in(20 * time.Minute)}, secondary}
		}, time.Minute},
		"a reset that is past": {func() refusal {
			return refusal{403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": in(-time.Second)}, primary}
		}, time.Minute},
		"the message alone": {func() refusal { return refusal{403, nil, secondary} }, time.Minute},
		"429":               {func() refusal { return refusal{429, nil, secondary} }, time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := startLimited(t, c.r())
				if got := l.waits(t); got != c.want {
					t.Errorf("waits %v, want %v", got, c.want)
				}
				time.Sleep(c.want - time.Second)
				if err := l.read(t); l.sent.Load() != 1 || !errors.As(err, new(RateLimit)) {
					t.Errorf("during the wait: %d requests, %v", l.sent.Load(), err)
				}
				l.now.Store(&ok)
				time.Sleep(time.Second)
				if err := l.read(t); err != nil {
					t.Errorf("after the wait: %v", err)
				}
			})
		})
	}
}

// GraphQL can say it in a 200 answer's errors, with the same headers.
func TestAGraphQLRateLimit(t *testing.T) {
	for body, is := range map[string]bool{
		`{"errors":[{"type":"RATE_LIMITED","message":"API rate limit already exceeded for user ID 1."}]}`:            true,
		`{"data":null,"errors":[{"message":"You have exceeded a secondary rate limit.","path":["reviewRequests"]}]}`: true,
		`{"data":{},"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a Repository"}]}`:                  false,
	} {
		synctest.Test(t, func(t *testing.T) {
			l := startLimited(t, refusal{200, map[string]string{"Retry-After": "40"}, body})
			ask := func() error {
				return query(t.Context(), l.client, Question{Query: "q", Forgive: "reviewRequests"}, func(struct{}) PageInfo { return PageInfo{} })
			}
			err := ask()
			if e, limited := errors.AsType[RateLimit](err); limited != is || is && time.Until(e.Until) != 40*time.Second {
				t.Errorf("%s: %v", body, err)
			}
			_ = ask()
			_ = l.read(t)
			if want := map[bool]int32{true: 1, false: 3}[is]; l.sent.Load() != want {
				t.Errorf("%s: %d requests, want %d", body, l.sent.Load(), want)
			}
		})
	}
}

// Any other refusal keeps its own words and starts no wait, even one that used up the last request.
func TestOtherRefusalsStartNoWait(t *testing.T) {
	spent := map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "4102444800"}
	with := func(k, v string) map[string]string {
		h := map[string]string{k: v}
		for k, v := range spent {
			h[k] = v
		}
		return h
	}
	scope := with("X-Oauth-Scopes", "gist")
	scope["X-Accepted-Oauth-Scopes"] = "repo"
	for name, r := range map[string]refusal{
		"a missing scope": {403, scope, `{"message":"No"}`},
		"single sign-on":  {403, with("X-GitHub-SSO", "required; url=https://github.com/orgs/acme/sso"), `{"message":"SAML"}`},
		"no access":       {403, map[string]string{"X-RateLimit-Remaining": "4000"}, `{"message":"Resource not accessible"}`},
		"not found":       {404, spent, `{"message":"Not Found"}`},
	} {
		l := startLimited(t, r)
		for range 2 {
			if err := l.read(t); err == nil || errors.As(err, new(RateLimit)) || !strings.HasPrefix(err.Error(), "gh api repos/a/b: gh: ") {
				t.Errorf("%s: %v", name, err)
			}
		}
		if l.sent.Load() != 2 {
			t.Errorf("%s: %d requests, want 2", name, l.sent.Load())
		}
	}
}

// Without headers, the wait doubles each time the try after it is refused again, up to 15 minutes, and a read that works
// starts it over.
func TestTheWaitDoubles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		no := refusal{403, nil, secondary}
		l := startLimited(t, no)
		for _, want := range []int{1, 2, 4, 8, 15, 15} {
			d := l.waits(t)
			if d != time.Duration(want)*time.Minute {
				t.Errorf("waits %v, want %d minutes", d, want)
			}
			time.Sleep(d)
		}
		l.now.Store(&ok)
		if err := l.read(t); err != nil {
			t.Fatal(err)
		}
		l.now.Store(&no)
		if d := l.waits(t); d != time.Minute {
			t.Errorf("after a read that worked it waits %v, want a minute", d)
		}
	})
}

// Requests under way together that are refused together are one refusal: the wait isn't doubled for each, nor made shorter
// by one that says less, and one that works says nothing of the limit met after it was sent. The full answer is logged once.
func TestRefusalsTogetherAreOne(t *testing.T) {
	var logged bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(was)
	synctest.Test(t, func(t *testing.T) {
		l := startLimited(t, ok)
		// Each request is answered after as long as its path says, with what it says.
		answers := map[string]refusal{"/1": {403, nil, secondary}, "/2": {403, nil, secondary}, "/3": ok,
			"/4": {403, map[string]string{"Retry-After": "5"}, secondary}, "/5": {403, map[string]string{"Retry-After": "300"}, secondary}}
		l.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			l.sent.Add(1)
			n, _ := strconv.Atoi(r.URL.Path[1:])
			time.Sleep(time.Duration(n) * time.Second)
			return answers[r.URL.Path].response(r), nil
		})
		began := time.Now()
		for path := range answers {
			go func() { _, _, _ = get[struct{}](t.Context(), l.client, path[1:]) }()
		}
		for _, c := range []struct{ after, until int }{{1, 61}, {2, 61}, {3, 61}, {4, 61}, {5, 305}} {
			time.Sleep(time.Until(began.Add(time.Duration(c.after)*time.Second + time.Millisecond)))
			if until, is := l.limit.waiting(); !is || until.Sub(began.Round(0)) != time.Duration(c.until)*time.Second {
				t.Errorf("after %ds the wait ends %v after the start, want %ds", c.after, until.Sub(began.Round(0)), c.until)
			}
		}
		if n := strings.Count(logged.String(), "request ID 1A2B"); n != 1 {
			t.Errorf("GitHub's answer is logged %d times, want once:\n%s", n, logged.String())
		}
		time.Sleep(5 * time.Minute)
		answers["/1"] = refusal{403, nil, secondary}
		_, _, err := get[struct{}](t.Context(), l.client, "1")
		if e, _ := errors.AsType[RateLimit](err); time.Until(e.Until) != 2*time.Minute {
			t.Errorf("the next refusal waits %v, want 2 minutes", time.Until(e.Until))
		}
	})
}

// What asks to know when the wait is over is told then, once, however the wait grew.
func TestTheEndOfTheWaitIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := startLimited(t, refusal{403, map[string]string{"Retry-After": "75"}, secondary})
		var told atomic.Int32
		stop := l.limit.onEnd(func() { told.Add(1) })
		_ = l.read(t)
		time.Sleep(74 * time.Second)
		if told.Load() != 0 {
			t.Error("told before the wait was over")
		}
		time.Sleep(time.Second + time.Millisecond)
		if told.Load() != 1 {
			t.Errorf("told %d times once it was over, want once", told.Load())
		}
		stop()
		_ = l.read(t)
		time.Sleep(76 * time.Second)
		if told.Load() != 1 {
			t.Error("told after it stopped asking")
		}
	})
}

// A rate limit that gh meets as it is asked for its sign-in counts as a refusal without headers, also when the last sign-in
// known stands in for it.
func TestARateLimitOnTheSignInLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		refuse, lookups := true, 0
		l := startLimited(t, ok)
		l.client = newClient(func(context.Context) (signIn, error) {
			lookups++
			if refuse {
				return signIn{}, &callError{name: "api /", says: "gh: You have exceeded a secondary rate limit. (HTTP 403)"}
			}
			return signIn{api: "https://api.github.invalid", token: "t"}, nil
		})
		l.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			l.sent.Add(1)
			return l.now.Load().response(r), nil
		})}
		if d := l.waits(t); d != time.Minute {
			t.Errorf("waits %v, want a minute", d)
		}
		if _, err := l.whoami(t.Context()); !errors.As(err, new(RateLimit)) || lookups != 1 {
			t.Errorf("the login during the wait: %v after %d lookups", err, lookups)
		}
		time.Sleep(time.Minute)
		refuse = false
		if err := l.read(t); err != nil {
			t.Fatal(err)
		}
		refuse = true
		l.signIn.expire()
		if err := l.read(t); !errors.As(err, new(RateLimit)) || l.sent.Load() != 1 {
			t.Errorf("with the last sign-in known: %v, %d requests", err, l.sent.Load())
		}
	})
}

// Who gh makes a change as is known during the wait too, with nothing sent: the last login known, while gh has the token it was
// read with.
func TestTheLoginOfGhDuringTheWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := startLimited(t, refusal{200, nil, "unused"})
		l.http = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			l.sent.Add(1)
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"login":"alex"}`)), Request: r}, nil
		})}
		token := func(is string, err error) func(context.Context) (string, error) {
			return func(context.Context) (string, error) { return is, err }
		}
		if name, err := l.loginOfGh(t.Context(), token("", errors.New("not asked"))); name != "alex" || err != nil {
			t.Fatalf("before the wait: %q, %v", name, err)
		}
		_ = l.limit.refused(l.limit.refusals, "api x", "limited", nil)
		l.signIn.forgetLookup()
		l.login.forgetLookup()
		sent := l.sent.Load()
		if name, err := l.loginOfGh(t.Context(), token("t", nil)); name != "alex" || err != nil {
			t.Errorf("with the same token: %q, %v", name, err)
		}
		for _, other := range []func(context.Context) (string, error){token("another", nil), token("", errors.New("signed out"))} {
			if name, err := l.loginOfGh(t.Context(), other); name != "" || !IsRateLimit(err) {
				t.Errorf("without it: %q, %v", name, err)
			}
		}
		if got := l.sent.Load(); got != sent {
			t.Errorf("%d requests during the wait", got-sent)
		}
	})
}
