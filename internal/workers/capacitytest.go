package workers

import (
	"fmt"
	"strconv"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
)

// A capacity test's scripts (internal/capacity). All it leaves on the worker is one folder of its own, CapacityDir/<id>:
// a clone of the repo (repo), one of that for each copy (copy-<n>) and what each copy printed (copy-<n>.log).
//
// One script, the guard (CapacityGuardScript), runs for as long as the test does and is what ends it there: it makes the
// folder, and once the Mac says so, goes quiet or drops the connection, it ends every process of the test and removes
// the folder. The others do the test's work under it.
//
// A process is the test's when it carries the test's mark, capacityMark and the test's id, in its environment or in its
// arguments (macOS doesn't show the environment of its own programs), when it works in the test's folder, or
// when its parent or its process group's leader is the test's. So one that left its group or its parent is found too. The
// mark is never spelled out in the guard's own script, which would find itself.

// CapacityDir is where the capacity tests' folders are on a worker, under its home.
const CapacityDir = ".code-factory/capacity"

// CapacitySilence is how many seconds the guard waits without hearing from the Mac (a line on its input): the Mac went to
// sleep or crashed, or the connection dropped without a word.
const CapacitySilence = 60

// CapacityOutput is how much of the end of a copy's output is read.
const CapacityOutput = 16 << 10

const capacityMark = "cf-capacity-test-"

// capacityLib is what the scripts share: id is the test's, d its folder.
//   - members <id>: the pids of the test's processes.
//   - end_all <id>: ends them, politely for the first 2 seconds unless the folder has a kill file; fails if any is left.
//   - clean <id>: end_all, and then the folder is removed, and nothing else ever is: the id is letters and digits, and rm
//     follows no link. Fails if any of it is left.
const capacityLib = `[ -n "$HOME" ] || exit 97
root="$HOME/` + CapacityDir + `"
members() {
	t=` + capacityMark + `; t=$t$1
	{
		printf '%s\n' "$t"
		(cd "$root/$1" 2>/dev/null && pwd -P) || printf '%s\n' "$root/$1"
		if [ "$(uname -s)" = Linux ]; then
			printf '%s\n' "$t" | grep -lsF -f - /proc/[0-9]*/environ | sed 's/^/env /'
			ls -l /proc/[0-9]*/cwd 2>/dev/null | sed 's/^/cwd /'
			ps -A -ww -o pid= -o ppid= -o pgid= -o stat= -o args= | sed 's/^/ps /'
		else
			lsof -w -n -P -a -u "$(id -u)" -d cwd -F pn 2>/dev/null | awk '/^p/ { p = substr($0, 2) } /^n/ { print "at " p " " substr($0, 2) }'
			ps -A -E -ww -o pid= -o ppid= -o pgid= -o stat= -o args= | sed 's/^/ps /'
		fi
	} | awk '
		NR == 1 { mark = $0; next }
		NR == 2 { dir = $0; next }
		$1 == "env" { split($2, a, "/"); own[a[3]] = 1; next }
		$1 == "cwd" {
			split(substr($0, index($0, "/proc/")), a, "/")
			to = substr($0, index($0, " -> ") + 4)
			if (to == dir || index(to, dir "/") == 1) own[a[3]] = 1
			next
		}
		$1 == "at" {
			to = substr($0, length($2) + 5)
			if (to == dir || index(to, dir "/") == 1) own[$2] = 1
			next
		}
		$1 == "ps" && $5 !~ /^Z/ { up[$2] = $3; group[$2] = $4; if (index($0, mark)) own[$2] = 1 }
		END {
			do {
				more = 0
				for (p in up) if (!(p in own) && ((up[p] in own) || (group[p] in own))) { own[p] = 1; more = 1 }
			} while (more)
			for (p in own) if ((p in up) && p + 0 > 1) print p
		}'
}
end_all() {
	k=0
	while p=$(members "$1"); [ -n "$p" ]; do
		k=$((k + 1))
		[ "$k" -le 60 ] || return 1
		if [ "$k" -le 8 ] && [ ! -e "$root/$1/kill" ]; then s=TERM; else s=KILL; fi
		kill -s "$s" $p 2>/dev/null
		sleep 0.25
	done
}
remove() {
	[ -e "$root/$1" ] || [ -L "$root/$1" ] || return 0
	if [ -d "$root/$1" ] && [ ! -L "$root/$1" ]; then
		find "$root/$1" -type d ! -perm -700 -exec chmod 700 {} \; 2>/dev/null
	fi
	rm -rf "${root:?}/${1:?}" 2>/dev/null
	[ ! -e "$root/$1" ] && [ ! -L "$root/$1" ]
}
clean() {
	case $1 in '' | *[!a-zA-Z0-9]*) return 1 ;; esac
	[ ! -d "$root/$1" ] || : >"$root/$1/end"
	end_all "$1"
	remove "$1"
	# Again, for a script that was just starting under it.
	end_all "$1" && remove "$1"
}
`

// CapacityGuardScript is the guard of the capacity test id (letters and digits), run over a connection with no terminal
// (Cmd). It prints CapacityHere once the test has its folder, CapacityReady once what dead tests left is removed, which may
// take a while, and then reads lines: any says the Mac is still there,
// and CapacityKill that its processes are to be killed at once, once it ends. When its input ends, when none came for
// CapacitySilence, or after limit seconds, it cleans up and prints CapacityClean, or CapacityLeft if any of it is left.
// What a test whose guard died with the worker left is removed first; another Mac's running test isn't touched.
func CapacityGuardScript(id string, limit int) string {
	return `trap '' HUP INT TERM PIPE
` + capacityLib + `id=` + shellQuote(id) + `
umask 077
mkdir -p "$root" && mkdir "$root/$id" || exit 97
echo $$ >"$root/$id/guard" || exit 97
echo ` + CapacityHere + `
for o in "$root"/*; do
	[ -d "$o" ] && [ ! -L "$o" ] || continue
	was=${o##*/}
	[ "$was" != "$id" ] || continue
	if [ -s "$o/guard" ]; then
		case "$(ps -p "$(cat "$o/guard")" -ww -o args= 2>/dev/null)" in *"$was"*) continue ;; esac
	elif [ -z "$(find "$o" -prune -mmin +60 2>/dev/null)" ]; then
		continue
	fi
	clean "$was"
done
d="$root/$id"
exec 3<&0
(
	while IFS= read -r l <&3; do
		[ "$l" != ` + CapacityKill + ` ] || : >"$d/kill"
		: >"$d/heard"
	done
	: >"$d/end"
) </dev/null >/dev/null 2>&1 &
reader=$!
echo ` + CapacityReady + `
quiet=0
n=0
while [ -d "$d" ] && [ ! -e "$d/end" ] && [ "$quiet" -lt ` + strconv.Itoa(CapacitySilence*5) + ` ] && [ "$n" -lt ` + strconv.Itoa(limit*5) + ` ]; do
	if [ -e "$d/heard" ]; then rm -f "$d/heard"; quiet=0; else quiet=$((quiet + 1)); fi
	n=$((n + 1))
	sleep 0.2
done
if clean "$id"; then echo ` + CapacityClean + `; else echo ` + CapacityLeft + `; fi
kill -s KILL "$reader" 2>/dev/null
exit 0
`
}

// What the guard prints and reads, a line each.
const (
	CapacityHere  = "here"
	CapacityReady = "ready"
	CapacityClean = "clean"
	CapacityLeft  = "left"
	CapacityKill  = "kill"
)

// CapacityCleanScript cleans up what the test id left, when its guard couldn't be heard doing it, and prints CapacityClean
// or CapacityLeft as the guard does.
func CapacityCleanScript(id string) string {
	return capacityLib + `if clean ` + shellQuote(id) + `; then echo ` + CapacityClean + `; else echo ` + CapacityLeft + `; fi
exit 0
`
}

// CapacitySweepScript ends what a round of the test id left running, such as a server its command started, and leaves the
// test itself going.
func CapacitySweepScript(id string) string { return capacityLib + `end_all ` + shellQuote(id) + "\n" }

// CapacityOutputScript prints the end of what the copy printed.
func CapacityOutputScript(id string, copy int) string {
	return fmt.Sprintf(`tail -c %d "$HOME/`+CapacityDir+`/"%s/copy-%d.log`+"\n", CapacityOutput, shellQuote(id), copy)
}

// marked is a script that runs body with the test's mark on it and on all it starts, in the test's folder, $d, unless the
// test has ended there. In it, $0 is the mark. The environment is what a job's session gets: the worker's own less the
// forbidden variables.
func marked(id, body string) string {
	return sessions.UnsetForbidden() + `GH_PROMPT_DISABLED=1 GIT_TERMINAL_PROMPT=0
export GH_PROMPT_DISABLED GIT_TERMINAL_PROMPT
t=` + capacityMark + shellQuote(id) + `
exec env CODE_FACTORY_CAPACITY_TEST="$t" /bin/sh -c ` + shellQuote(`trap : HUP PIPE
d="$HOME/`+CapacityDir+`/"`+shellQuote(id)+`
[ -d "$d" ] && [ ! -e "$d/end" ] && cd "$d" || { echo "the test has ended there" >&2; exit 1; }
`+body) + ` "$t"
`
}

// CapacityCloneScript clones the default branch of repo (owner/name) for the test id, with the worker's gh sign-in. The
// clone is only what the copies' are made from: nothing runs in it.
func CapacityCloneScript(id, repo string) string {
	return marked(id, `gh repo clone `+shellQuote(repo)+` "$d/repo" -- -q >&2
`)
}

// CapacityRunScript runs copies copies of a command at once, each in a new clone of its own. The command is the script's
// input, so it is never part of a shell line. It prints CapacityStarted once the clones are made and the copies start, and
// "<copy> <exit code>" as each ends.
func CapacityRunScript(id string, copies int) string {
	return marked(id, `n=`+strconv.Itoa(copies)+`
c=$(cat)
url=$(git -C "$d/repo" remote get-url origin) || exit 1
i=1
while [ "$i" -le "$n" ]; do
	if [ -e "$d/copy-$i" ]; then
		find "$d/copy-$i" -type d ! -perm -700 -exec chmod 700 {} \;
		rm -rf "${d:?}/copy-${i:?}" || exit 1
	fi
	git clone -q --no-checkout "$d/repo" "$d/copy-$i" >&2 && git -C "$d/copy-$i" remote set-url origin "$url" &&
		git -C "$d/copy-$i" reset -q --hard >&2 || exit 1
	i=$((i + 1))
done
group= signals=
if command -v setsid >/dev/null 2>&1; then
	group=setsid
	# A command in the background ignores an interrupt, and so would all it starts, unlike in a job.
	if env --default-signal=INT,QUIT true 2>/dev/null; then signals="env --default-signal=INT,QUIT"; fi
else
	set -m
fi
echo `+CapacityStarted+`
i=1
while [ "$i" -le "$n" ]; do
	(
		rc=1
		if cd "$d/copy-$i"; then
			[ -n "$group" ] || set -m
			$group $signals /bin/sh -c 'eval "$1"
exit $?' "$0" "$c" </dev/null >"$d/copy-$i.log" 2>&1 &
			pid=$!
			wait "$pid"
			rc=$?
			kill -s KILL -- "-$pid" 2>/dev/null
		fi
		echo "$i $rc"
	) &
	i=$((i + 1))
done
wait
exit 0
`)
}

// CapacityStarted is what CapacityRunScript prints as its copies start.
const CapacityStarted = "started"
