package config

import (
	"os"
	"path/filepath"
	"strings"
)

// ClaudeFolders are the Claude config folders in home: folders directly in it whose name starts with .claude and that
// hold a .claude.json, which claude writes in a folder used as CLAUDE_CONFIG_DIR. ~/.claude, the default account, is
// left out. It reads the home folder's listing and checks that .claude.json is there, never what any file holds.
func ClaudeFolders(home string) ([]ClaudeFolder, error) {
	entries, err := os.ReadDir(home)
	if err != nil {
		return nil, err
	}
	found := []ClaudeFolder{}
	for _, e := range entries {
		name := e.Name()
		if name == ".claude" || !strings.HasPrefix(name, ".claude") {
			continue
		}
		dir := filepath.Join(home, name)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			continue
		}
		if fi, err := os.Stat(filepath.Join(dir, ".claude.json")); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		suggested := strings.TrimLeft(strings.TrimPrefix(name, ".claude"), "-._")
		if suggested == "default" || !accountName.MatchString(suggested) {
			suggested = ""
		}
		found = append(found, ClaudeFolder{ConfigDir: "~/" + name, SuggestedName: suggested})
	}
	return found, nil
}
