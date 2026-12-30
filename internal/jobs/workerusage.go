package jobs

import (
	"errors"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/statusline"
)

// The usage cap covers both machines (ADR 0007): the status line of a job on a worker saves its account's usage in
// the worker's ~/.code-factory/usage, and the spool watch brings it here on the round trip that reads the worker's
// spools (ReadSpools, machine.Collect), where the account checks read it. There is one puller, and one rule
// (takeUsage).

// usageName is a usage file's name as the worker lists it: an account's name (UsageFile), never a path.
var usageName = regexp.MustCompile(`^[A-Za-z0-9._-]+\.json$`)

// takeUsage takes the usage files collected from worker alias, by name, into the Mac's when each is the newer
// reading (statusline.Merge) and the account is signed in there as here (sameLogin): usage is the account's,
// not the machine's, and the accounts' watch reads it here.
func (m *Manager) takeUsage(alias string, files map[string][]byte) {
	for name, data := range files {
		if !usageName.MatchString(name) || name == ".json" {
			continue
		}
		if !m.sameLogin(alias, usageAccount(name)) {
			continue
		}
		m.mergeMu.Lock()
		_, err := statusline.Merge(filepath.Join(m.Dir, "usage", name), data)
		m.mergeMu.Unlock()
		ahead := errors.Is(err, statusline.ErrAhead)
		if m.leftOut(alias+"\x00ahead\x00"+name, ahead) {
			slog.Warn("leaving out a worker's usage", "worker", alias, "file", name, "why", err.Error())
		}
		if err != nil && !ahead {
			slog.Warn("taking in a worker's usage", "worker", alias, "file", name, "error", err)
		}
	}
}

// sameLogin says whether worker's last readiness check found account ("" the default account) signed in there as the
// same login as here: a worker signed in to another login, say another organization of the same email, writes
// that login's usage, which isn't the account's. Before the check has the account, it isn't taken as the same. A
// worker's usage left out is logged once, until it is taken in again.
func (m *Manager) sameLogin(worker, account string) bool {
	same, why := false, "the worker's readiness check hasn't read the account yet"
	if m.Readiness != nil {
		if r, ok := m.Readiness(worker); ok {
			// Its repo may have been taken off workers while its job runs on: the account is then one the worker no longer
			// needs.
			if c, ok := r.Account(account); ok {
				switch {
				case !c.SignedIn:
					why = "the account isn't signed in there"
				case c.OtherLogin():
					why = "the account is signed in there to another login than on the Mac"
				default:
					same = true
				}
			}
		}
	}
	if m.leftOut(worker+"\x00"+account, !same) {
		slog.Warn("leaving out a worker's usage", "worker", worker, "account", account, "why", why)
	}
	return same
}

// leftOut keeps whether the usage key names is left out, and is true when that starts, so it is logged once.
func (m *Manager) leftOut(key string, left bool) bool {
	m.usageMu.Lock()
	defer m.usageMu.Unlock()
	was := m.usageLeft[key]
	if m.usageLeft == nil {
		m.usageLeft = map[string]bool{}
	}
	m.usageLeft[key] = left
	return left && !was
}

// usageAccount is the account a usage file is for, by its name (UsageFile): "default.json" is the default account.
func usageAccount(file string) string {
	name := strings.TrimSuffix(file, ".json")
	if name == "default" {
		return ""
	}
	return name
}
