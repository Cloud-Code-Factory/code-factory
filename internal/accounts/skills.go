package accounts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SkillsPlugin is the plugin with /triage and the skills the implement skills use when it is there: an account has it
// installed when its plugins/installed_plugins.json has the key SkillsPlugin@<marketplace>, whatever the marketplace.
const SkillsPlugin = "mattpocock-skills"

// SkillsIn says whether the bytes of an installed_plugins.json list SkillsPlugin, and the folders its installs name,
// those for the whole account (scope user) first. Bytes that aren't JSON list nothing. The guide and a worker's
// sessions read it here on the Mac, and a triage terminal on a worker reads the worker's own.
func SkillsIn(b []byte) (installed bool, folders []string) {
	var f struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(b, &f) != nil {
		return false, nil
	}
	var user, other []string
	for k, raw := range f.Plugins {
		if !strings.HasPrefix(k, SkillsPlugin+"@") {
			continue
		}
		installed = true
		var installs []struct {
			Scope       string `json:"scope"`
			InstallPath string `json:"installPath"`
		}
		if json.Unmarshal(raw, &installs) != nil {
			continue
		}
		for _, in := range installs {
			switch {
			case !filepath.IsAbs(in.InstallPath):
			case in.Scope == "user":
				user = append(user, in.InstallPath)
			default:
				other = append(other, in.InstallPath)
			}
		}
	}
	// The plugins are a map: sorted, so the same file always gives the same folder first.
	slices.Sort(user)
	slices.Sort(other)
	return installed, append(user, other...)
}

// InstalledSkills is SkillsIn for an account's config folder here: configDir, or <home>/.claude for the default account
// (configDir ""). A file missing or unreadable lists nothing.
func InstalledSkills(configDir, home string) (installed bool, folders []string) {
	if configDir == "" {
		if home == "" {
			return false, nil
		}
		configDir = filepath.Join(home, ".claude")
	}
	b, err := os.ReadFile(filepath.Join(configDir, "plugins", "installed_plugins.json"))
	if err != nil {
		return false, nil
	}
	return SkillsIn(b)
}
