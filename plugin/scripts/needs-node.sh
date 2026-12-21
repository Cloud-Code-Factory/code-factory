#!/bin/sh
# needs-node.sh: checks that node is on this machine and at least the version the plugin's scripts need, engines.node
# in the plugin's package.json. Silent with exit 0 when it is; otherwise one line, "NEEDS NODE: ...", on stdout
# and exit 1. The skills run it before their first node script, and stop when it fails. Plain sh: node may be missing.
root=$(cd "$(dirname "$0")/.." && pwd)
want=$(sed -n 's/.*"node"[[:space:]]*:[[:space:]]*">=[[:space:]]*\([0-9][0-9.]*\)".*/\1/p' "$root/package.json" 2>/dev/null | head -n 1)
if [ -z "$want" ]; then
	echo "NEEDS NODE: can't read engines.node from $root/package.json"
	exit 1
fi
if ! command -v node >/dev/null 2>&1; then
	echo "NEEDS NODE: node >=$want isn't installed on this machine (no node on PATH); install it, then run this again"
	exit 1
fi
have=$(node --version 2>/dev/null)
case "$have" in
v[0-9]*) ;;
*)
	echo "NEEDS NODE: node >=$want: the node on PATH ($(command -v node)) doesn't run; fix it, then run this again"
	exit 1
	;;
esac
# Compare major, minor and patch in turn. A pre-release or build suffix (v26.15.0-rc.1, v26.15.1+abc) is dropped, the
# numbers before it standing for the version, as the Go side (plugin.ParseVersion) does: v26.15.1-rc.1 is 26.15.1.
h=${have#v}
h=${h%%[-+]*}
case "$h" in
""|*[!0-9.]*|.*|*.|*..*)
	echo "NEEDS NODE: node >=$want, but the node on PATH ($(command -v node)) says its version is $have, which isn't one; fix it, then run this again"
	exit 1
	;;
esac
w=$want
i=0
while [ $i -lt 3 ]; do
	hp=${h%%.*}; wp=${w%%.*}
	[ "$h" = "$hp" ] && h=0 || h=${h#*.}
	[ "$w" = "$wp" ] && w=0 || w=${w#*.}
	hp=${hp:-0}; wp=${wp:-0}
	if [ "$hp" -gt "$wp" ]; then exit 0; fi
	if [ "$hp" -lt "$wp" ]; then
		echo "NEEDS NODE: node >=$want, but this machine has $have ($(command -v node)); update it, then run this again"
		exit 1
	fi
	i=$((i + 1))
done
exit 0
