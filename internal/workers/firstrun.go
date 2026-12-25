package workers

import (
	"fmt"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
)

// The first-run terminal: claude on the worker in a terminal of its own, so the operator finishes its first-run setup
// from Settings. It lives as long as its connection (Cmd with a tty). Its folder on the worker, firstRunDir/<id>, holds
// the empty folder claude runs in (work) beside what a watchdog there goes by, and goes when the terminal does.

// firstRunDir is where the first-run terminals' folders are on a worker, under its home.
const firstRunDir = ".code-factory/first-run"

// firstRunSilence is how many seconds the watchdog waits without hearing from this machine (FirstRunCheckScript): it
// crashed, or its connection dropped without a word.
const firstRunSilence = 60

// firstRunFailed is what FirstRunScript exits with when claude never started, by its exit code.
var firstRunFailed = map[int]string{97: "no folder could be made for it there", 98: "claude isn't installed there"}

// FirstRunFailure is why the first-run terminal that exited with code never started claude; "" when it did.
func FirstRunFailure(code int) string { return firstRunFailed[code] }

func firstRunFolder(id string) string { return `"$HOME/` + firstRunDir + `/` + id + `"` }

// FirstRunScript is the script that runs claude on the worker for the account whose config folder there is dir ("" the
// default account), run with a terminal (Cmd's tty), for the first-run terminal id (letters and digits). claude gets
// what a job's session does: the worker's environment less the forbidden variables, the account's config folder and a
// color terminal. The hang-up that a closed connection sends can be lost or ignored, so a watchdog that ignores it ends
// claude and whatever it started, and removes the folder: once the script is gone, FirstRunEndScript says
// so, or nothing was heard for firstRunSilence. Folders that a worker's own crash left are removed at the next start.
func FirstRunScript(id, dir string) string {
	var b strings.Builder
	b.WriteString(sessions.UnsetForbidden())
	if dir != "" {
		fmt.Fprintf(&b, "CLAUDE_CONFIG_DIR=%s; export CLAUDE_CONFIG_DIR\n", remotePath(dir))
	}
	fmt.Fprintf(&b, `TERM=xterm-256color; COLORTERM=${COLORTERM:-truecolor}; export TERM COLORTERM
command -v claude >/dev/null 2>&1 || exit 98
d=%s; main=$$
for o in "${d%%/*}"/*/; do
	[ -f "$o/pid" ] && ! kill -0 "$(cat "$o/pid")" 2>/dev/null && rm -rf "$o"
done
(umask 077; mkdir -p "$d/work" && echo "$main" >"$d/pid") && cd "$d/work" || exit 97
trap '' HUP INT QUIT TERM
(
	n=0
	while kill -0 "$main" 2>/dev/null && [ ! -e "$d/end" ] && [ "$n" -lt %d ]; do
		if [ -e "$d/heard" ]; then rm -f "$d/heard"; n=0; else n=$((n+1)); fi
		sleep 1
	done
	kill -s TERM 0
	c=$(cat "$d/claude" 2>/dev/null); n=0
	while [ -n "$c" ] && kill -0 "$c" 2>/dev/null && [ "$n" -lt 5 ]; do sleep 1; n=$((n+1)); done
	cd / && rm -rf "$d"
	rmdir "${d%%/*}" 2>/dev/null
	kill -s KILL 0
) </dev/null >/dev/null 2>&1 &
trap - HUP INT QUIT TERM
/bin/sh -c 'echo $$ >"$1/claude"; exec claude' sh "$d"
exit 0
`, firstRunFolder(id), firstRunSilence)
	return b.String()
}

// FirstRunCheckScript tells the first-run terminal id that this machine is still there, and prints what
// FirstRunFinished reads: whether the account has finished claude's first-run setup. It only reads the account's file.
func FirstRunCheckScript(id, dir string) string {
	return fmt.Sprintf("d=%s; [ -d \"$d\" ] && : >\"$d/heard\"\n%s%s && echo onboarded\nexit 0\n",
		firstRunFolder(id), onboardedFunc, onboarded(dir))
}

// FirstRunEndScript has the first-run terminal id end, waits until nothing of it is left on the worker, and prints what
// FirstRunCheckScript does.
func FirstRunEndScript(id, dir string) string {
	return fmt.Sprintf(`d=%s; n=0
[ -d "$d" ] && : >"$d/end"
while [ -d "$d" ] && [ "$n" -lt 10 ]; do sleep 1; n=$((n+1)); done
%s%s && echo onboarded
exit 0
`, firstRunFolder(id), onboardedFunc, onboarded(dir))
}

// FirstRunFinished is whether out, from FirstRunCheckScript or FirstRunEndScript, says the setup is finished.
func FirstRunFinished(out []byte) bool { return strings.TrimSpace(string(out)) == "onboarded" }
