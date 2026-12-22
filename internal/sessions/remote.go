package sessions

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// RemoteControlList is the Claude app's list of Remote Control sessions: Open in Claude's link when a window's
// own session can't be found.
const RemoteControlList = "https://claude.ai/code"

// SessionFile is what code-factory reads of a file Claude Code writes for each running session,
// <config folder>/sessions/<pid>.json. It isn't a documented format: anything missing just means no link.
type SessionFile struct {
	PID             int    `json:"pid"`
	SessionID       string `json:"sessionId"`
	Name            string `json:"name"`
	Cwd             string `json:"cwd"`
	BridgeSessionID string `json:"bridgeSessionId"`
	StartedAt       int64  `json:"startedAt"`
}

// bridgeID is what a Remote Control session's id looks like, so a file can't make the link point anywhere else.
var bridgeID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// RemoteControlURL is the Remote Control link of the session among files (those of live processes) that is the job's
// session sessionID, or, with sessionID empty, the one named name; the newest when two match. Without one, or when it
// has no bridgeSessionId, it is RemoteControlList.
func RemoteControlURL(files []SessionFile, sessionID, name string) string {
	var best *SessionFile
	for i, f := range files {
		match := sessionID != "" && f.SessionID == sessionID || sessionID == "" && name != "" && f.Name == name
		if match && (best == nil || f.StartedAt > best.StartedAt) {
			best = &files[i]
		}
	}
	if best == nil || !bridgeID.MatchString(best.BridgeSessionID) {
		return RemoteControlList
	}
	return RemoteControlList + "/" + best.BridgeSessionID
}

// InWorktree is the files whose session works in worktree or a folder in it, by the worktree's own folder name (a
// terminal's has its id: term-<id4>). The folders above it aren't compared: Claude Code writes its folder with symlinks
// resolved, and the worktree's path may have some.
func InWorktree(files []SessionFile, worktree string) []SessionFile {
	dir := "/" + path.Base(worktree) + "/"
	return slices.DeleteFunc(slices.Clone(files), func(f SessionFile) bool { return !strings.Contains(f.Cwd+"/", dir) })
}

// ParseSessionFiles is the session files in out, one JSON object a line, as a worker's shell prints them
// (LiveSessionFilesScript); lines that don't parse are skipped.
func ParseSessionFiles(out []byte) []SessionFile {
	var files []SessionFile
	for line := range strings.Lines(string(out)) {
		var f SessionFile
		if json.Unmarshal([]byte(line), &f) == nil {
			files = append(files, f)
		}
	}
	return files
}

// LiveSessionFiles is the session files in configDir/sessions on this machine whose process is still running (by the
// pid in the file's name); files that don't parse are skipped.
func LiveSessionFiles(configDir string) []SessionFile {
	paths, _ := filepath.Glob(filepath.Join(configDir, "sessions", "*.json"))
	var files []SessionFile
	for _, p := range paths {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(p), ".json"))
		if err != nil || pid <= 0 || !alive(pid) {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var f SessionFile
		if json.Unmarshal(b, &f) == nil {
			files = append(files, f)
		}
	}
	return files
}

// alive is whether process pid is running (one of another user's counts).
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// LiveSessionFilesScript is a sh script that prints, one a line, the session files in dir (a word for the shell) whose
// process is still running: LiveSessionFiles, on a worker.
func LiveSessionFilesScript(dir string) string {
	return `for f in ` + dir + `/sessions/*.json; do p=${f##*/}; p=${p%.json}; ` +
		`case $p in ''|*[!0-9]*) continue;; esac; kill -0 "$p" 2>/dev/null || continue; tr -d '\n' < "$f"; echo; done; exit 0`
}
