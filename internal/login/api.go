package login

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/login.ts is generated from
// this file (make gen; ADR 0011).

// State is one login as the page shows it. ConfigDir "" is the default account (CLAUDE_CONFIG_DIR unset). Worker is
// the worker it runs on; "" this machine. A worker's GitHub sign-in has no config folder, and has the one-time Code to
// enter at URL while it waits; one with a token (Token) has neither, and never says what the token is.
type State struct {
	Worker    string `json:"worker,omitempty"`
	ConfigDir string `json:"configDir"`
	Phase     Phase  `json:"phase" tstype:"'' | 'starting' | 'waiting' | 'checking' | 'done' | 'failed'"`
	URL       string `json:"url,omitempty"`
	Code      string `json:"code,omitempty"`
	Token     bool   `json:"token,omitempty"`
	Error     string `json:"error,omitempty"`
}
