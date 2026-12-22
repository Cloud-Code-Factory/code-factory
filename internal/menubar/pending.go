package menubar

import (
	"log/slog"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
)

// PendingChange is a pending remote change (ADR 0006): a change to remote access proposed in this machine's console
// that widens access, waiting for this machine to confirm it here or with `code-factory remote confirm`.
type PendingChange struct {
	ID          string
	Description string // each setting that changes, then the warnings (a first setup, passkeys that stop)
}

// askPending shows the pending remote change, if one waits that wasn't asked about yet (asked keeps the last one
// asked), in a native confirmation: Confirm applies it, anything else declines it. A change that lapsed or was
// replaced meanwhile is refused by the server, never applied.
func (a App) askPending(r *Remote, asked *string) {
	if r == nil || r.PendingChange == nil || a.Confirm == nil {
		return
	}
	ch, ok := r.PendingChange()
	if !ok || ch.ID == *asked {
		return
	}
	*asked = ch.ID
	yes := a.Confirm("Confirm this remote access change?", "The console on the Mac asks to change remote "+
		"access:\n\n"+ch.Description+"\n\nConfirm only a change you just made in the console.")
	hook, doing := r.DeclineChange, "declining"
	if yes {
		hook, doing = r.ConfirmChange, "confirming"
	}
	if hook == nil {
		return
	}
	if err := hook(ch.ID); err != nil {
		slog.Error("remote access: "+doing+" a change", "error", cloud.LogText(err))
	}
}

// remoteSettingsRoute is the console's address for the Settings modal's Remote access section.
const remoteSettingsRoute = "/settings/remote"

// remoteSettingsURL is the link Internet access settings… opens: the console with its Remote access settings open.
func remoteSettingsURL(console string) string {
	base, frag, ok := strings.Cut(console, "#")
	if !ok || frag == "" {
		return base + "#" + remoteSettingsRoute
	}
	return base + "#" + frag + "&" + remoteSettingsRoute
}
