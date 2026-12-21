package scheduler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

// A repo paused on a capped account is resumed on the next pass after its account is changed (as Start on and its
// Settings' Account do, through the repo edit) to one under its cap, and paused again when changed back.
func TestUsageCapPauseFollowsTheRepoAccount(t *testing.T) {
	dir := t.TempDir()
	b, err := json.Marshal(map[string]any{
		"repos":    []map[string]any{{"name": "acme/widgets", "folder": dir}},
		"accounts": []map[string]any{{"name": "personal", "configDir": "/p", "usageCap": 95}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	store, err := state.Open(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{Store: store, Cfg: cfg}
	now := time.Now()
	week := []accounts.Window{{Name: "seven_day", UsedPercentage: 81, ResetsAt: now.Add(48 * time.Hour)}}
	acs := []accounts.Status{
		{Name: "", Checked: now, LoggedIn: true, Usage: week, UsageCap: 70},
		{Name: "personal", ConfigDir: "/p", Checked: now, LoggedIn: true, Usage: week, UsageCap: 95},
	}
	pass := func() []state.Pause {
		t.Helper()
		for _, repo := range cfg.RepoList() {
			if err := s.checkAccount(repo, acs); err != nil {
				t.Fatal(err)
			}
		}
		return store.AutoOf("acme/widgets").Pauses
	}
	setAccount := func(name string) {
		t.Helper()
		if _, err := cfg.UpdateRepo("acme/widgets", func(r *config.Repo) error { r.Account = name; return nil }); err != nil {
			t.Fatal(err)
		}
	}

	ps := pass()
	if len(ps) != 1 || ps[0].Kind != PauseUsageCap || !strings.Contains(ps[0].Reason, "the default account's weekly window is at 81%") {
		t.Fatalf("on the default account: pauses %+v, want the usage cap", ps)
	}
	setAccount("personal")
	if ps := pass(); len(ps) != 0 {
		t.Fatalf("on personal (under its cap): pauses %+v, want none", ps)
	}
	setAccount("")
	if ps := pass(); len(ps) != 1 || ps[0].Kind != PauseUsageCap {
		t.Fatalf("back on the default account: pauses %+v, want the usage cap", ps)
	}
}
