package accounts

import (
	"cmp"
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
// those for the whole account (scope user) first, and the newest of each kind first. Any install listed counts, one for a
// single project or a disabled one too, as the guide has always had it. Bytes that aren't JSON list nothing. The guide and a worker's
// sessions read it here on the Mac, and a triage terminal on a worker reads the worker's own.
func SkillsIn(b []byte) (installed bool, folders []string) {
	var f struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(b, &f) != nil {
		return false, nil
	}
	type install struct {
		Scope       string `json:"scope"`
		InstallPath string `json:"installPath"`
		LastUpdated string `json:"lastUpdated"` // RFC 3339 in UTC, so it sorts as text
	}
	var found []install
	for k, raw := range f.Plugins {
		if !strings.HasPrefix(k, SkillsPlugin+"@") {
			continue
		}
		installed = true
		var installs []install
		if json.Unmarshal(raw, &installs) != nil {
			continue
		}
		for _, in := range installs {
			if filepath.IsAbs(in.InstallPath) {
				found = append(found, in)
			}
		}
	}
	// The plugins are a map: the path settles a tie, so the same file always gives the same folder first.
	slices.SortFunc(found, func(a, b install) int {
		if user := a.Scope == "user"; user != (b.Scope == "user") {
			if user {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.LastUpdated, a.LastUpdated), cmp.Compare(a.InstallPath, b.InstallPath))
	})
	for _, in := range found {
		folders = append(folders, in.InstallPath)
	}
	return installed, folders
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
