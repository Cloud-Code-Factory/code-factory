package update

// The types of this package the console's API sends and decodes, as JSON: web/src/generated/update.ts is generated from
// this file (make gen; ADR 0011).

// Upgrade is where the upgrade stands, and brew's output (left out for a remote device).
type Upgrade struct {
	State  string `json:"state" tstype:"'idle' | 'running' | 'failed' | 'restarting'"`
	Output string `json:"output,omitempty"`
}
