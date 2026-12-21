#!/bin/sh
# Test for packaging/worker/Dockerfile's Node (make test-packaging): the version it pins meets engines.node in
# plugin/package.json, the one place the minimum is set; each architecture's tarball has a SHA-256 to check; and the
# image has libatomic1, which Node's arm64 build needs. Building the image itself is the Go worker suite's
# (internal/testworker), which runs node --version in it.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
dockerfile=${1:-"$root/packaging/worker/Dockerfile"}
fail=0

want=$(sed -n 's/.*"node"[[:space:]]*:[[:space:]]*">=[[:space:]]*\([0-9][0-9.]*\)".*/\1/p' "$root/plugin/package.json" | head -n 1)
have=$(sed -n 's/^ARG NODE_VERSION=\([0-9][0-9.]*\)$/\1/p' "$dockerfile")
[ -n "$want" ] || { echo "worker_node_test: no engines.node >=X.Y.Z in plugin/package.json"; exit 1; }
[ -n "$have" ] || { echo "worker_node_test: no ARG NODE_VERSION in $dockerfile"; exit 1; }
# The newer of the two by version order is the pinned one when it meets the minimum.
newer=$(printf '%s\n%s\n' "$want" "$have" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
[ "$newer" = "$have" ] || { echo "worker_node_test: the Dockerfile pins node $have, older than engines.node >=$want"; fail=1; }

for a in AMD64 ARM64; do
	grep -Eq "^ARG NODE_SHA256_$a=[0-9a-f]{64}$" "$dockerfile" || { echo "worker_node_test: no SHA-256 for the $a tarball"; fail=1; }
done
grep -q 'libatomic1' "$dockerfile" || { echo "worker_node_test: no libatomic1, which Node's arm64 build needs"; fail=1; }

[ "$fail" = 0 ] && echo "worker_node_test: ok"
exit "$fail"
