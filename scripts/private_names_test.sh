#!/bin/sh
# The tree names no private repo, employer or path on a developer's machine: the repo is meant to go public.
# Fails on any tracked line that matches PRIVATE, unless it matches one of the ALLOWED patterns below.
#
# Allowed, with the reason:
#   /Users/me/, /Users/alex, /Users/<you>/  placeholder macOS home folders in tests, screenshot fixtures and the
#                                            docs' examples: no real person's machine, and the product runs on macOS,
#                                            so a home folder there is what users see.
set -eu
cd "$(dirname "$0")/.."

PRIVATE='bisnow|~/work/|/Users/|sales-portal|command-center|autonomous-agents|pi-harness'
ALLOWED='/Users/(me|alex)([/"]|$)|/Users/<you>/'

found=$(git grep -nIiE "$PRIVATE" -- . ':!scripts/private_names_test.sh' | grep -vE "$ALLOWED" || true)
if [ -n "$found" ]; then
	echo "private names or paths in the tree (scripts/private_names_test.sh says what is allowed):" >&2
	echo "$found" >&2
	exit 1
fi
echo "ok: no private names or paths"
