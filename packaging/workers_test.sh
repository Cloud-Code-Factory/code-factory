#!/bin/sh
# Test for packaging/workers.sh (make test-packaging): it builds code-factory for Linux amd64 and arm64, the builds a
# worker receives (ADR 0007), each an ELF binary for its CPU at workers/linux-<arch>/code-factory. On a Linux machine
# whose CPU is one of them (CI), that build's launch and statusline subcommands run. Building both here is what makes
# a darwin-only import break CI.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
fail=0

"$root/packaging/workers.sh" "$tmp/out" v0.0.0-test >"$tmp/log" 2>&1 || { echo "workers_test: workers.sh failed:"; cat "$tmp/log"; exit 1; }

for arch in amd64 arm64; do
	bin="$tmp/out/workers/linux-$arch/code-factory"
	[ -x "$bin" ] || { echo "workers_test: no $bin"; fail=1; continue; }
	info=$(go version -m "$bin")
	printf '%s\n' "$info" | grep -q "GOOS=linux" || { echo "workers_test: $bin isn't built for linux:"; echo "$info"; fail=1; }
	printf '%s\n' "$info" | grep -q "GOARCH=$arch" || { echo "workers_test: $bin isn't built for $arch:"; echo "$info"; fail=1; }
done

host=$(uname -m)
case "$(uname)/$host" in
Linux/x86_64) run=amd64 ;;
Linux/aarch64 | Linux/arm64) run=arm64 ;;
*) run= ;;
esac
if [ -n "$run" ]; then
	bin="$tmp/out/workers/linux-$run/code-factory"
	got=$("$bin" -version)
	[ "$got" = v0.0.0-test ] || { echo "workers_test: -version says $got, want v0.0.0-test"; fail=1; }
	got=$(printf '{"model":{"display_name":"Opus"}}' | "$bin" statusline "$tmp/usage.json")
	case "$got" in *Opus*) ;; *) echo "workers_test: statusline printed '$got', want the model's name"; fail=1 ;; esac
	# launch with a launch file that isn't there: it runs, and says the session didn't start.
	if "$bin" launch "$tmp/no-such-launch.json" 2>"$tmp/err"; then
		echo "workers_test: launch with no launch file succeeded"; fail=1
	fi
	grep -q "the job's session didn't start" "$tmp/err" || { echo "workers_test: launch said:"; cat "$tmp/err"; fail=1; }
else
	echo "workers_test: not running the builds (not Linux amd64 or arm64)"
fi

[ "$fail" = 0 ] && echo "workers_test: ok"
exit "$fail"
