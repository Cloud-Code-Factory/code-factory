#!/bin/sh
# run.sh: runs one of the plugin's scripts on the node needs-node.sh finds, so the check and every run agree on one:
#
#   sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh issue-context.ts 280
#
# The skills run every script this way, never with node: a job's node is its repo's, which may be too old for them. With
# no good enough node it prints the NEEDS NODE line and exits 1.
here=$(cd "$(dirname "$0")" && pwd)
case "${1:-}" in
""|*/*) echo "usage: sh $here/run.sh <a script in $here> [its arguments]" >&2; exit 2 ;;
esac
node=$(sh "$here/needs-node.sh" --print) || { echo "$node"; exit 1; }
script=$1
shift
exec "$node" "$here/$script" "$@"
