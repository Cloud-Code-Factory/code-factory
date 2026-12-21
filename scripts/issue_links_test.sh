#!/bin/sh
# No comment or doc links one of this repo's issues or pull requests: the repo is meant to move to a new public repo,
# whose numbers start again from 1, so such a link would point to an unrelated issue there, or to none. Say what the
# issue decided in words instead. A bare #<n> isn't checked: test data and examples use them too often.
set -eu
cd "$(dirname "$0")/.."

found=$(git grep -nIE 'github\.com/Cloud-Code-Factory/code-factory/(issues|pull)/[0-9]' -- . ':!scripts/issue_links_test.sh' || true)
if [ -n "$found" ]; then
	echo "links to this repo's issues or pull requests (scripts/issue_links_test.sh says why):" >&2
	echo "$found" >&2
	exit 1
fi
echo "ok: no links to this repo's issues or pull requests"
