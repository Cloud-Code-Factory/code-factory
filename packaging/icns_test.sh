#!/bin/sh
# Test for icns.sh (make test-packaging): it renders AppIcon.svg into an .icns that holds all 10 images of an
# .iconset at their pixel sizes, and writes nothing into the source tree. Then its cache: the same inputs
# reuse the cached .icns without starting qlmanage, CODE_FACTORY_ICNS_FRESH=1 renders again, a changed SVG or icns.sh
# renders again, a failed render leaves no cache entry, and two cold runs at once both succeed. The cache tests use a
# temp cache (CODE_FACTORY_ICNS_CACHE) and a fake qlmanage on PATH, so they start no real qlmanage; the first check
# uses the default cache, as make app and release.sh do, so with a warm cache the whole test starts none.
# macOS only; elsewhere it skips.
set -eu
if [ "$(uname)" != Darwin ]; then echo "icns_test: skipped (not macOS)"; exit 0; fi

here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' INT TERM
before=$(cd "$here" && ls -A)
fail=0
err() { echo "icns_test: $*"; fail=1; }

"$here/icns.sh" "$here/AppIcon.svg" "$tmp/AppIcon.icns"
iconutil -c iconset -o "$tmp/out.iconset" "$tmp/AppIcon.icns"

for want in icon_16x16:16 icon_16x16@2x:32 icon_32x32:32 icon_32x32@2x:64 icon_128x128:128 \
	icon_128x128@2x:256 icon_256x256:256 icon_256x256@2x:512 icon_512x512:512 icon_512x512@2x:1024; do
	name=${want%%:*} px=${want##*:}
	f="$tmp/out.iconset/$name.png"
	if [ ! -f "$f" ]; then err "missing $name.png"; continue; fi
	got=$(sips -g pixelWidth -g pixelHeight "$f" | awk '/pixel/ {print $2}' | tr '\n' x)
	[ "$got" = "${px}x${px}x" ] || err "$name.png is ${got%x}, want ${px}x${px}"
done
count=$(ls "$tmp/out.iconset" | wc -l | tr -d ' ')
[ "$count" = 10 ] || err "$count images, want 10"

# Fake qlmanages: ok scales the real 1024px image to the size asked for and logs each start; broken logs and renders
# nothing, as qlmanage does when it fails.
mkdir "$tmp/ok" "$tmp/broken"
cp "$tmp/out.iconset/icon_512x512@2x.png" "$tmp/src.png"
cat >"$tmp/ok/qlmanage" <<FAKE
#!/bin/sh
echo start >>"$tmp/starts"
while [ \$# -gt 0 ]; do case \$1 in -s) px=\$2; shift 2;; -o) dir=\$2; shift 2;; -*) shift;; *) svg=\$1; shift;; esac; done
sips -z "\$px" "\$px" "$tmp/src.png" --out "\$dir/\$(basename "\$svg").png" >/dev/null
FAKE
printf '#!/bin/sh\necho start >>"%s/starts"\n' "$tmp" >"$tmp/broken/qlmanage"
chmod +x "$tmp/ok/qlmanage" "$tmp/broken/qlmanage"
: >"$tmp/starts"
starts() { wc -l <"$tmp/starts" | tr -d ' '; }
entries() { ls -A "$1" 2>/dev/null | wc -l | tr -d ' '; }
# icns QLMANAGE CACHE SVG OUT [ICNS_SH]: run icns.sh with that fake qlmanage first on PATH and that cache.
icns() {
	env -u CODE_FACTORY_ICNS_FRESH PATH="$tmp/$1:$PATH" CODE_FACTORY_ICNS_CACHE="$2" "${5:-$here/icns.sh}" "$3" "$4" 2>/dev/null
}
cache=$tmp/cache

# Cold: renders once (7 sizes) and leaves one entry. Warm: no qlmanage at all, even a broken one, and the same .icns.
icns ok "$cache" "$here/AppIcon.svg" "$tmp/a.icns" || err "cold render failed"
[ "$(starts)" = 7 ] || err "cold render started qlmanage $(starts) times, want 7"
[ "$(entries "$cache")" = 1 ] || err "cold render left $(entries "$cache") cache entries, want 1"
icns broken "$cache" "$here/AppIcon.svg" "$tmp/b.icns" || err "warm run rendered (a broken qlmanage failed it)"
[ "$(starts)" = 7 ] || err "warm run started qlmanage"
cmp -s "$tmp/a.icns" "$tmp/b.icns" || err "warm run's .icns differs from the render's"

# CODE_FACTORY_ICNS_FRESH=1 renders even with a warm cache.
if PATH="$tmp/broken:$PATH" CODE_FACTORY_ICNS_CACHE="$cache" CODE_FACTORY_ICNS_FRESH=1 \
	"$here/icns.sh" "$here/AppIcon.svg" "$tmp/c.icns" 2>/dev/null; then
	err "CODE_FACTORY_ICNS_FRESH=1 used the cache"
fi
[ "$(starts)" = 8 ] || err "CODE_FACTORY_ICNS_FRESH=1 started qlmanage $(($(starts) - 7)) times, want 1 (then failed)"
PATH="$tmp/ok:$PATH" CODE_FACTORY_ICNS_CACHE="$cache" CODE_FACTORY_ICNS_FRESH=1 \
	"$here/icns.sh" "$here/AppIcon.svg" "$tmp/c.icns" 2>/dev/null || err "fresh render failed"
[ "$(starts)" = 15 ] || err "fresh render started qlmanage $(($(starts) - 8)) times, want 7"

# A changed SVG renders again; a failed render leaves no entry (nor a temp file) behind.
{ cat "$here/AppIcon.svg"; echo "<!-- changed -->"; } >"$tmp/changed.svg"
if icns broken "$cache" "$tmp/changed.svg" "$tmp/d.icns"; then err "a changed SVG used the cache"; fi
[ "$(entries "$cache")" = 1 ] || err "a failed render left a cache entry"
icns ok "$cache" "$tmp/changed.svg" "$tmp/d.icns" || err "render of a changed SVG failed"
[ "$(entries "$cache")" = 2 ] || err "render of a changed SVG left $(entries "$cache") cache entries, want 2"

# A changed icns.sh renders again.
{ cat "$here/icns.sh"; echo "# changed"; } >"$tmp/icns.sh"
chmod +x "$tmp/icns.sh"
if icns broken "$cache" "$here/AppIcon.svg" "$tmp/e.icns" "$tmp/icns.sh"; then err "a changed icns.sh used the cache"; fi

# Two cold runs at once both succeed and leave one valid entry.
cold=$tmp/cold
icns ok "$cold" "$here/AppIcon.svg" "$tmp/f.icns" & p1=$!
icns ok "$cold" "$here/AppIcon.svg" "$tmp/g.icns" & p2=$!
wait "$p1" || err "the first of two concurrent cold runs failed"
wait "$p2" || err "the second of two concurrent cold runs failed"
[ "$(entries "$cold")" = 1 ] || err "two concurrent cold runs left $(entries "$cold") cache entries, want 1"
iconutil -c iconset -o "$tmp/cold.iconset" "$cold"/*.icns 2>/dev/null || err "the concurrent runs' cache entry isn't a valid .icns"

[ "$(cd "$here" && ls -A)" = "$before" ] || err "icns.sh wrote into packaging/"

[ "$fail" = 0 ] && echo "icns_test: ok"
exit "$fail"
