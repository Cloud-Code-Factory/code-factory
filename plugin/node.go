package plugin

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// NodeMinimum is the oldest node the plugin's scripts run on: engines.node in its package.json (">=X.Y.Z"), the one
// place it is set. The worker readiness check asks for it, and the skills' needs-node.sh reads the same file.
func NodeMinimum() string {
	min, err := nodeMinimum(packageJSON)
	if err != nil {
		panic(err) // the embedded package.json is the build's own: a test keeps it readable
	}
	return min
}

func nodeMinimum(pkg []byte) (string, error) {
	var p struct {
		Engines struct {
			Node string `json:"node"`
		} `json:"engines"`
	}
	if err := json.Unmarshal(pkg, &p); err != nil {
		return "", fmt.Errorf("plugin package.json: %w", err)
	}
	v, ok := strings.CutPrefix(strings.TrimSpace(p.Engines.Node), ">=")
	if !ok || ParseVersion(v) == nil {
		return "", fmt.Errorf("plugin package.json: engines.node is %q, not >=X.Y.Z", p.Engines.Node)
	}
	return strings.TrimSpace(v), nil
}

// ParseVersion is a version's numbers, as node --version prints it (v26.15.1) or bare (26.15.1); nil when it isn't one.
// A pre-release or build suffix (v26.15.0-rc.1, v27.0.0-nightly2026…, 26.15.1+abc) is dropped, the numbers before it
// standing for the version, as needs-node.sh does: v26.15.1-rc.1 is 26.15.1.
func ParseVersion(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	if v == "" {
		return nil
	}
	var out []int
	for _, part := range strings.Split(v, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// AtLeast says whether the version have is min or newer; false when have isn't a version.
func AtLeast(have, min string) bool {
	h, m := ParseVersion(have), ParseVersion(min)
	if h == nil || m == nil {
		return false
	}
	for i := range max(len(h), len(m)) {
		a, b := 0, 0
		if i < len(h) {
			a = h[i]
		}
		if i < len(m) {
			b = m[i]
		}
		if a != b {
			return a > b
		}
	}
	return true
}
