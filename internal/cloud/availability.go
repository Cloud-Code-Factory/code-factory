package cloud

import (
	"context"
	"os"
	"sync"
	"time"
)

// Availability is whether this Mac's cloud workers can take jobs now: not while it is signed out of Code
// Factory Cloud, the account doesn't include cloud workers, or its spend cap is reached. It keeps the account's last
// answer, read while Settings is open and before each start on a cloud worker; signing out forgets it, so signing back
// in starts from a fresh read.
type Availability struct {
	// Client is Code Factory Cloud's client now; it returns nil when there is none here.
	Client func() *Client

	mu   sync.Mutex
	tok  string // the token the last answer was read with: another (a new sign-in) makes it stale
	read bool
	why  string
	// file is the token file as last read, and what it held (fileTok, fileErr): while it stays the same file, with
	// the same size and time, Why only looks at it, not reading it again before each start on a cloud worker.
	file     os.FileInfo
	filePath string
	fileTok  string
	fileErr  error
}

// The reasons a cloud worker takes no job, as its card says them.
const (
	WhySignedOut   = "this Mac is signed out of Code Factory Cloud: sign in again in Settings › Code Factory Cloud"
	WhyNotIncluded = "your Code Factory Cloud account doesn't include cloud workers: add them on your account page"
	WhySpendCap    = "your spend cap for cloud workers is reached this month: running jobs finish, and no new one starts until you raise it on your account page"
)

// Why is why cloud workers take no job now, "" when they can. fresh reads the account again; otherwise it is the
// last answer, or "" when none was read since this Mac signed in (the start on one reads it).
func (a *Availability) Why(ctx context.Context, fresh bool) string {
	c := a.client()
	if c == nil {
		return WhySignedOut
	}
	tok, err := a.token(c)
	if err != nil {
		a.forget()
		return WhySignedOut
	}
	if fresh {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		_, err := a.Account(ctx)
		if err != nil && Is(err, CodeSignedOut) {
			return WhySignedOut
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.read || a.tok != tok {
		return ""
	}
	return a.why
}

// Account reads the account and keeps what it says of cloud workers; Settings reads it with this too.
func (a *Availability) Account(ctx context.Context) (Account, error) {
	c := a.client()
	if c == nil {
		return Account{}, errSignedOut
	}
	tok, _ := a.token(c)
	acct, err := c.Account(ctx)
	a.Saw(tok, acct, err)
	return acct, err
}

// Saw keeps an answer to the account read with tok.
func (a *Availability) Saw(tok string, acct Account, err error) {
	var why string
	switch {
	case Is(err, CodeSignedOut):
		a.forget()
		return
	case err != nil:
		why = "Code Factory Cloud didn't answer about your account, so no job starts on cloud workers until it does: " + err.Error()
	case !acct.Workers:
		why = WhyNotIncluded
	case acct.AtSpendCap():
		why = WhySpendCap
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tok, a.read, a.why = tok, true, why
}

// token is c's saved token, read again only when its file changed: signing in writes a new file (renamed into
// place), signing out removes it.
func (a *Availability) token(c *Client) (string, error) {
	path := c.path()
	fi, err := os.Stat(path)
	if err != nil {
		a.mu.Lock()
		a.file = nil
		a.mu.Unlock()
		return "", errSignedOut
	}
	a.mu.Lock()
	if a.file != nil && a.filePath == path && os.SameFile(a.file, fi) && a.file.ModTime().Equal(fi.ModTime()) &&
		a.file.Size() == fi.Size() {
		tok, err := a.fileTok, a.fileErr
		a.mu.Unlock()
		return tok, err
	}
	a.mu.Unlock()
	tok, err := c.token()
	a.mu.Lock()
	a.file, a.filePath, a.fileTok, a.fileErr = fi, path, tok, err
	a.mu.Unlock()
	return tok, err
}

func (a *Availability) forget() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tok, a.read, a.why = "", false, ""
}

func (a *Availability) client() *Client {
	if a == nil || a.Client == nil {
		return nil
	}
	return a.Client()
}
