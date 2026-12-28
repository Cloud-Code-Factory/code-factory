package workers

import (
	_ "embed"
	"fmt"
	"strconv"

	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
)

// A capacity test's scripts (internal/capacity). All it leaves on the worker is one folder of its own, CapacityDir/<id>:
// the workload (work.cjs), a folder for each copy of it (copy-<n>) and what each copy printed (copy-<n>.log).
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

// CapacityOutputScript prints the end of what the copy printed.
func CapacityOutputScript(id string, copy int) string {
	return fmt.Sprintf(`tail -c %d "$HOME/`+CapacityDir+`/"%s/copy-%d.log`+"\n", CapacityOutput, shellQuote(id), copy)
}

// CapacityWork is the workload a copy runs: a program for Node, and how much of it there is.
type CapacityWork struct {
	Script string // capacitywork.cjs, or for tests one that takes the same arguments and answers as it does
	Memory int64  // what a copy takes in all, in bytes
	Units  int    // how much work it does, on about one CPU: the same on every machine
}

//go:embed capacitywork.cjs
var capacityWork string

const (
	// capacityUnits is how much work a copy does: a starting point, to be tuned, for about 15 seconds alone on a typical
	// worker.
	//
	// Measured on 2026-12-25 in a VM with 4 CPUs and 4 GB on a Raspberry Pi 5 (Debian 13, Node 26.15.1): 15 seconds alone.
	// 2, 3, 4 and 5 at once, holding less memory so that 5 fit, took 1.06, 1.2, 1.4 and over 1.5 times as long. A faster
	// machine takes less.
	capacityUnits = 18
	// copyOverhead is what a copy's Node and git take of its memory themselves: the rest is filled.
	copyOverhead = 192 << 20
)

// BuiltInWork is code-factory's own workload, which stands for one busy implementer: it takes what Suggest sets aside for
// one.
func BuiltInWork() CapacityWork {
	return CapacityWork{Script: capacityWork, Memory: ImplementerMemory, Units: capacityUnits}
}

// marked is a script that runs body with the test's mark on it and on all it starts, in the test's folder, $d, unless the
// test has ended there. In it, $0 is the mark. The environment is what a job's session gets, the worker's own less the
// forbidden variables, and less options of the worker's own for Node.
func marked(id, body string) string {
	return sessions.UnsetForbidden() + `unset NODE_OPTIONS
t=` + capacityMark + shellQuote(id) + `
exec env CODE_FACTORY_CAPACITY_TEST="$t" /bin/sh -c ` + shellQuote(`trap : HUP PIPE
d="$HOME/`+CapacityDir+`/"`+shellQuote(id)+`
[ -d "$d" ] && [ ! -e "$d/end" ] && cd "$d" || { echo "the test has ended there" >&2; exit 1; }
`+body) + ` "$t"
`
}

// CapacityPutScript keeps the workload's program, the script's input, in the folder of the test id.
func CapacityPutScript(id string) string {
	return marked(id, `cat >"$d/work.cjs"
`)
}

// CapacityRunScript runs copies copies of the workload at once, each in a folder of its own. It prints CapacityStarted as
// they start, and "<copy> 0" as each has done its work, or "<copy> <exit code>" for one that failed. Each copy then holds
// its memory until the script's input ends, which the caller sees to once all have done their work: so they overlap.
// They run on the node on PATH, or on the Mac the one capacity.Local found (CODE_FACTORY_NODE).
func CapacityRunScript(id string, work CapacityWork, copies int) string {
	return marked(id, fmt.Sprintf(`rm -rf "${d:?}"/copy-* || exit 1
exec 4<&0
echo `+CapacityStarted+`
i=1
while [ "$i" -le %d ]; do
	(
		"${CODE_FACTORY_NODE:-node}" "$d/work.cjs" "$i" %d %d "$d/copy-$i" "$0" 3>&1 >"$d/copy-$i.log" 2>&1 <&4
		rc=$?
		[ "$rc" = 0 ] || echo "$i $rc"
	) &
	i=$((i + 1))
done
wait
exit 0
`, copies, max(0, work.Memory-copyOverhead), work.Units))
}

// CapacityStarted is what CapacityRunScript prints as its copies start.
const CapacityStarted = "started"
