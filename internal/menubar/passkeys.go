package menubar

import (
	"fmt"
	"log/slog"
	"time"
)

// maxPasskeyLines is how many lines the Passkeys submenu has.
const maxPasskeyLines = 8

// Passkey is an Internet-level passkey, as the menu lists it.
type Passkey struct {
	ID       string
	Name     string // its device's short name, such as "Safari on iPhone" (passkey.Passkey.Device): never its user agent
	Address  string // where it enrolled from
	Approved bool   // false: waiting for Approve or Deny
	Added    time.Time
	LastUsed time.Time // its last sign-in; zero: never
}

// lastUsed is when p last signed in, as the CLI and the console say it.
func (p Passkey) lastUsed() string {
	if p.LastUsed.IsZero() {
		return "never"
	}
	return p.LastUsed.Local().Format("2006-01-02 15:04")
}

// passkeyLine is a line of the Passkeys submenu: a passkey (Approve and Deny while pending, else Revoke), or with no
// ID a line of text ("" hides it).
type passkeyLine struct {
	ID      string
	Title   string
	Pending bool
}

// passkeyState is the Passkeys submenu: its title, whether it shows, and its lines, always n of them.
type passkeyState struct {
	Title string
	Shown bool
	Lines []passkeyLine
}

// passkeyMenu is the Passkeys submenu for r's passkeys in n lines: pending ones first, the last line saying how many
// more there are when they don't fit. Hidden with no passkeys, or no hooks (another code-factory's).
func passkeyMenu(r *Remote, n int) passkeyState {
	out := passkeyState{Title: "Passkeys", Lines: make([]passkeyLine, n)}
	if r == nil || r.Passkeys == nil {
		return out
	}
	var pending, approved []passkeyLine
	for _, p := range r.Passkeys() {
		if p.Approved {
			approved = append(approved, passkeyLine{ID: p.ID, Title: fmt.Sprintf("%s (added %s, last used %s)", p.Name,
				p.Added.Local().Format("2006-01-02"), p.lastUsed())})
		} else {
			pending = append(pending, passkeyLine{ID: p.ID, Title: fmt.Sprintf("Waiting: %s, %s (%s)", p.ID, p.Name, p.Address),
				Pending: true})
		}
	}
	all := append(pending, approved...)
	if len(all) == 0 {
		return out
	}
	out.Shown = true
	if len(pending) > 0 {
		out.Title = fmt.Sprintf("Passkeys (%d waiting)", len(pending))
	}
	if len(all) > n {
		copy(out.Lines, all[:n-1])
		out.Lines[n-1] = passkeyLine{Title: fmt.Sprintf("%d more: code-factory remote passkeys", len(all)-(n-1))}
		return out
	}
	copy(out.Lines, all)
	return out
}

// approvePasskey is a pending passkey's Approve: it asks first, since the device then signs in from anywhere, and
// says to match the ID, since whoever opened the enrollment link first made the passkey that waits.
func (a App) approvePasskey(r *Remote, l passkeyLine) {
	a.passkeyAction(r, l, "Approve passkey "+l.ID+"?",
		l.Title+"\n\nApprove only when the device shows the ID "+l.ID+" too: the device then signs in to the console "+
			"from anywhere. If the ID doesn't match, someone else used the enrollment link: deny it.",
		func(r *Remote) func(string) error { return r.Approve }, "approving")
}

// denyPasskey is a pending passkey's Deny: the passkey is discarded.
func (a App) denyPasskey(r *Remote, l passkeyLine) {
	a.passkeyAction(r, l, "Deny passkey "+l.ID+"?", l.Title+"\n\nIt is discarded and never signs in.",
		func(r *Remote) func(string) error { return r.Deny }, "denying")
}

// revokePasskey is a passkey's Revoke: it goes, and its sessions end at once.
func (a App) revokePasskey(r *Remote, l passkeyLine) {
	a.passkeyAction(r, l, "Revoke passkey "+l.ID+"?", l.Title+"\n\nIts device is signed out at once and can't sign in again.",
		func(r *Remote) func(string) error { return r.Revoke }, "revoking")
}

func (a App) passkeyAction(r *Remote, l passkeyLine, title, msg string, hook func(*Remote) func(string) error, doing string) {
	if r == nil || l.ID == "" || a.Confirm == nil || hook(r) == nil {
		return
	}
	if !a.Confirm(title, msg) {
		return
	}
	if err := hook(r)(l.ID); err != nil {
		slog.Error("passkeys: "+doing+" a passkey", "id", l.ID, "error", err.Error())
	}
}
