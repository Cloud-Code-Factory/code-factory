package github

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimit is a read that GitHub refused because the sign-in made too many requests, or that wasn't sent because it had
// refused one: nothing is sent, for any repo, until Until. It is the one failure that isn't said in gh's words: GitHub's
// answer goes to the log.
type RateLimit struct {
	Until time.Time // when GitHub may be asked again
}

// Limiting is what a RateLimit says but for its time, for words that are kept, or read in another time zone than the Mac's.
const Limiting = "GitHub is limiting requests for now"

func (e RateLimit) Error() string {
	return Limiting + ". Trying again at " + e.Until.Local().Format("3:04 PM") + "."
}

// IsRateLimit is whether err is, or wraps, a RateLimit.
func IsRateLimit(err error) bool { return errors.As(err, new(RateLimit)) }

// RateLimited is until when GitHub isn't asked, and false when it may be.
func RateLimited() (until time.Time, is bool) { return mac.limit.waiting() }

// OnRateLimitEnd has f called, on a goroutine of its own, each time a wait for GitHub is over, until stop is called.
func OnRateLimitEnd(f func()) (stop func()) { return mac.limit.onEnd(f) }

// How long the wait is when GitHub's answer doesn't say: firstWait, doubled each time the try after it is refused again, up
// to longestWait. mostWait bounds one that the answer gives.
const (
	firstWait   = time.Minute
	longestWait = 15 * time.Minute
	mostWait    = 24 * time.Hour
)

// lookAgain is the longest the end of a wait is slept to in one go: a sleep doesn't count the time the Mac itself sleeps.
const lookAgain = 5 * time.Second

// rateLimit is the one wait of every read a client makes, kept in memory only.
type rateLimit struct {
	mu sync.Mutex
	// until is when the last wait ends, by the wall clock, which goes on while the Mac sleeps.
	until time.Time
	// refusals counts those that began a wait. A request notes it as it is sent, so one refused when it has moved on was under
	// way as another was refused.
	refusals int
	guess    time.Duration // the last wait whose length no header gave; 0 once a read has worked since
	timing   bool          // a goroutine sleeps until the wait is over
	ends     map[*func()]bool
}

func (l *rateLimit) waiting() (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.until, time.Now().Before(l.until)
}

// try is asked before each request: a RateLimit while it must wait, and otherwise what refused and worked take.
func (l *rateLimit) try() (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().Before(l.until) {
		return 0, RateLimit{l.until}
	}
	return l.refusals, nil
}

// worked notes that the request of try was answered.
func (l *rateLimit) worked(try int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if try == l.refusals {
		l.guess = 0
	}
}

// refused notes that the request of try, which errors name as the gh call name, was refused for the rate limit, with what
// GitHub said and the answer's headers (nil: gh made the request), and returns the read's error.
func (l *rateLimit) refused(try int, name, says string, h http.Header) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now().Round(0)
	wait, first := waitIn(h, now), try == l.refusals
	if first {
		l.refusals++
	}
	switch {
	case wait > 0:
	case first:
		l.guess = min(max(2*l.guess, firstWait), longestWait)
		wait = l.guess
	case !now.Before(l.until): // sent before the wait, and answered after it
		wait = max(l.guess, firstWait)
	}
	if until := now.Add(wait); until.After(l.until) {
		l.until = until
	}
	if first {
		slog.Warn("GitHub limits requests: nothing is read from it for now", "until", l.until.Format(time.RFC3339), "call", "gh "+name, "answer", says)
	}
	if !l.timing {
		l.timing = true
		go l.tellEnd()
	}
	return RateLimit{l.until}
}

// tellEnd waits until the wait is over, and tells those onEnd has.
func (l *rateLimit) tellEnd() {
	for {
		l.mu.Lock()
		left := l.until.Sub(time.Now().Round(0))
		if left <= 0 {
			l.timing = false
			for f := range l.ends {
				go (*f)()
			}
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
		time.Sleep(min(left, lookAgain))
	}
}

func (l *rateLimit) onEnd(f func()) (stop func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ends == nil {
		l.ends = map[*func()]bool{}
	}
	l.ends[&f] = true
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.ends, &f)
	}
}

// waitIn is how long the headers of a refusal say to wait: Retry-After or, with no requests left, until X-RateLimit-Reset, by
// GitHub's own clock when they give it. 0 when they don't say.
func waitIn(h http.Header, now time.Time) time.Duration {
	if secs, err := strconv.ParseInt(strings.TrimSpace(h.Get("Retry-After")), 10, 64); err == nil && secs > 0 {
		return time.Duration(min(secs, int64(mostWait/time.Second))) * time.Second
	}
	if !noneLeft(h) {
		return 0
	}
	reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil {
		return 0
	}
	if date, err := http.ParseTime(h.Get("Date")); err == nil {
		now = date
	}
	return min(max(time.Unix(reset, 0).Sub(now), 0), mostWait)
}

func noneLeft(h http.Header) bool { return h.Get("X-RateLimit-Remaining") == "0" }

// limitWords is what GitHub's message says of a rate limit, primary or secondary ("abuse detection" on an older GitHub
// Enterprise Server).
var limitWords = regexp.MustCompile(`(?i)\brate limit|\babuse detection\b`)

// rateLimitSays is what GitHub says in an answer that refuses a request for its rate limit: a 403 or 429 that says so by its
// message or headers, or GraphQL's error in a 200. It is "" for any other answer.
func rateLimitSays(a answer, graphql bool) string {
	switch {
	case a.status == http.StatusForbidden || a.status == http.StatusTooManyRequests:
		// A refusal for something else can use up the last request too.
		other := missingScope(a) != "" || ssoURL.MatchString(a.header.Get("X-GitHub-SSO"))
		if a.status == http.StatusTooManyRequests || limitWords.MatchString(messageOf(a.body)) ||
			a.header.Get("Retry-After") != "" || noneLeft(a.header) && !other {
			return failureSays(a)
		}
	case graphql && a.status == http.StatusOK && bytes.Contains(a.body, []byte(`"errors"`)):
		var page struct {
			Errors []struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(a.body, &page) // the read itself says what is wrong with it
		for _, e := range page.Errors {
			if strings.HasPrefix(e.Type, "RATE_LIMIT") || limitWords.MatchString(e.Message) {
				return "gh: " + e.Message
			}
		}
	}
	return ""
}
