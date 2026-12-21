#!/bin/sh
# workers.sh OUTDIR VERSION: build code-factory for the Linux machines a worker can be (ADR 0007), at VERSION, into
# OUTDIR/workers/linux-<arch>/code-factory, for amd64 and arm64. These are what a job's session runs on a Linux worker
# (launch, statusline and its hooks): without cgo, so without the menu bar, and stripped to keep the app small. A Mac
# worker gets the app's own universal binary. internal/workerbin finds them: release.sh and make app put them in
# Code Factory.app/Contents/Resources, make build beside bin/code-factory.
set -eu
[ $# = 2 ] && [ -n "$1" ] && [ -n "$2" ] || { echo "usage: workers.sh OUTDIR VERSION" >&2; exit 2; }
out=$1
version=$2
root=$(cd "$(dirname "$0")/.." && pwd)
for arch in amd64 arm64; do
	echo "workers: building linux/$arch"
	dest="$out/workers/linux-$arch"
	mkdir -p "$dest"
	(cd "$root" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch \
		go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$dest/code-factory" ./cmd/code-factory)
done
