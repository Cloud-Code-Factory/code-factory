#!/bin/sh
# needs-node.sh: checks that there is a node here of at least the version the plugin's scripts need, engines.node in the
# plugin's package.json. Silent with exit 0 when there is (with --print it prints that node, which run.sh runs the
# scripts on); otherwise one line, "NEEDS NODE: ...", on stdout and exit 1. The skills run it before their first script,
# and stop when it fails. Plain sh: node may be missing.
#
# It takes CODE_FACTORY_NODE, which Code Factory sets on the Mac to the node it found for the scripts (every one on PATH,
# Homebrew's, nvm's: internal/nodejs), and then the first node on PATH, the only one on a worker.
root=$(cd "$(dirname "$0")/.." && pwd)
want=$(sed -n 's/.*"node"[[:space:]]*:[[:space:]]*">=[[:space:]]*\([0-9][0-9.]*\)".*/\1/p' "$root/package.json" 2>/dev/null | head -n 1)
if [ -z "$want" ]; then
	echo "NEEDS NODE: can't read engines.node from $root/package.json"
	exit 1
fi

# check sets why to what is wrong with the node $1, "" when it is new enough.
check() {
	why=
	have=$("$1" --version 2>/dev/null)
	case "$have" in
	v[0-9]*) ;;
	*)
		why="node >=$want: the node here ($1) doesn't run; fix it, then run this again"
		return
		;;
	esac
	# Compare major, minor and patch in turn. A pre-release or build suffix (v26.15.0-rc.1, v26.15.1+abc) is dropped, the
	# numbers before it standing for the version, as the Go side (plugin.ParseVersion) does: v26.15.1-rc.1 is 26.15.1.
	h=${have#v}
	h=${h%%[-+]*}
	case "$h" in
	""|*[!0-9.]*|.*|*.|*..*)
		why="node >=$want, but the node here ($1) says its version is $have, which isn't one; fix it, then run this again"
		return
		;;
	esac
	w=$want
	i=0
	while [ $i -lt 3 ]; do
		hp=${h%%.*}; wp=${w%%.*}
		[ "$h" = "$hp" ] && h=0 || h=${h#*.}
		[ "$w" = "$wp" ] && w=0 || w=${w#*.}
		hp=${hp:-0}; wp=${wp:-0}
		if [ "$hp" -gt "$wp" ]; then return; fi
		if [ "$hp" -lt "$wp" ]; then
			why="node >=$want, but this machine has $have ($1); update it, then run this again"
			return
		fi
		i=$((i + 1))
	done
}

said=
for node in "${CODE_FACTORY_NODE:-}" "$(command -v node 2>/dev/null)"; do
	[ -n "$node" ] && [ -x "$node" ] || continue
	check "$node"
	if [ -z "$why" ]; then
		[ "${1:-}" != --print ] || echo "$node"
		exit 0
	fi
	[ -n "$said" ] || said=$why
done
# Not as a default in ${said:-...}: bash, a Mac's sh, takes the apostrophe there for an open quote.
[ -n "$said" ] || said="node >=$want isn't installed on this machine (no node on PATH); install it, then run this again"
echo "NEEDS NODE: $said"
exit 1
