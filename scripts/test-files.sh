#!/bin/sh
# The test files make test-web and make test-plugin run with FILE=...: those under the given folders whose name contains
# one of the words in $TEST_FILE, one per line. A path stands for its file name. A word that matches no file fails, so a
# mistyped name never looks like a pass.
# Usage: TEST_FILE="Queue hash" test-files.sh DIR...
set -euf
export LC_ALL=C # the same order everywhere

all=$(find "$@" -name '*.test.*' -type f | sort)
found=
for word in $TEST_FILE; do
	name=${word##*/}
	matched=
	for f in $all; do
		case ${f##*/} in *"$name"*) matched="$matched$f
" ;; esac
	done
	if [ -z "$name" ] || [ -z "$matched" ]; then
		echo "no test file matches $word" >&2
		exit 1
	fi
	found=$found$matched
done
[ -n "$found" ] || { echo "no test file named" >&2; exit 1; }
printf '%s' "$found" | sort -u
