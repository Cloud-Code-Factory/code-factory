#!/bin/sh
# cask.sh VERSION SHA256: print the tap's Casks/code-factory.rb, from code-factory.rb.in, for a release (the release
# workflow). VERSION is without the tag's v (1.2.0); SHA256 is the release zip's.
set -eu
[ $# = 2 ] || { echo "usage: cask.sh VERSION SHA256" >&2; exit 2; }
version=$1 sha=$2
printf '%s' "$version" | grep -Eq '^[0-9][0-9A-Za-z.+-]*$' ||
	{ echo "cask.sh: version $version should start with a digit (no v)" >&2; exit 1; }
printf '%s' "$sha" | grep -Eq '^[0-9a-f]{64}$' || { echo "cask.sh: $sha is not a sha256" >&2; exit 1; }
sed -e "s/@VERSION@/$version/" -e "s/@SHA256@/$sha/" "$(dirname "$0")/code-factory.rb.in"
