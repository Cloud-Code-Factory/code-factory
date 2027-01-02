package config

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/config.ts is generated from
// this file (make gen; ADR 0011).

// Account is a Claude config folder signed in once. The default account (no name) is whatever login claude has
// with CLAUDE_CONFIG_DIR unset.
type Account struct {
	Name      string `json:"name"`
	ConfigDir string `json:"configDir"`
	// UsageCap is the account's usage cap, 1 to 100; 0 (not set) is DefaultUsageCap.
	UsageCap int `json:"usageCap,omitempty"`
}

// Labels are the label names a repo uses; empty ones take the defaults. No label says an issue is a spec: its
// sub-issues do (a spec label in an older config is ignored, and goes at the next save).
type Labels struct {
	Ready      string `json:"ready"`      // ready-for-agent
	InProgress string `json:"inProgress"` // in-progress
	// Triage marks the issues waiting for triage: the repo's triage queue. Nothing in it is started by Auto.
	Triage string `json:"triage"` // needs-triage
	// Human marks the issues a person has to do, and Waiting those that wait for something outside the repo's issues: no job
	// is started on either, whatever other labels they have. They aren't looked for on GitHub, so one it hasn't got gives no warning.
	Human   string `json:"human"`   // ready-for-human
	Waiting string `json:"waiting"` // waiting
}

// ClaudeFolder is a Claude config folder found on the machine, offered as a named account: its ConfigDir as the
// config stores folders (~/ for the home folder) and the SuggestedName made from the folder's name, empty when that
// name would be refused (the account-name pattern, default reserved).
type ClaudeFolder struct {
	ConfigDir     string `json:"configDir"`
	SuggestedName string `json:"suggestedName"`
}

// NightHours are the daily hours, by this machine's clock, in which every wall display may be dimmed: from From up to
// To, each HH:MM, over midnight when From is the later. A config without them has them off (nighthours.go).
type NightHours struct {
	From string `json:"from"`
	To   string `json:"to"`
}
