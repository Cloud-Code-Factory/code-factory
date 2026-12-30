package sessions

import (
	"os"
	"path/filepath"
	"strings"
)

// A job's session on the Mac gives way to code-factory and tmux: the launcher lowers its own CPU priority, then becomes
// the session (Launch.Nice). macOS's background mode isn't used: it also holds back disk access and keeps work on the
// efficiency cores, which would slow jobs on an idle Mac.

// jobNice is the nice value a job's session on the Mac runs at, and so all its builds and tests.
const jobNice = 10

// problemExt ends the name of the file a launcher leaves beside its launch file, <id>.json, when it couldn't do
// something the session starts without. The window's own output isn't enough: claude takes it over at once.
const problemExt = ".problem"

// noteProblem leaves problem for code-factory to log (TakeProblems). The file appears whole.
func noteProblem(launchFile, problem string) {
	p := strings.TrimSuffix(launchFile, ".json") + problemExt
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(problem), 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, p)
}

// TakeProblems calls log with each problem launchers left in launchDir, and its launch file's id (a job's session id),
// then removes it.
func TakeProblems(launchDir string, log func(id, problem string)) {
	files, _ := filepath.Glob(filepath.Join(launchDir, "*"+problemExt))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		log(strings.TrimSuffix(filepath.Base(f), problemExt), string(b))
		_ = os.Remove(f)
	}
}
