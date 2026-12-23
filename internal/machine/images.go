package machine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// imageLimit bounds SaveImage: a worker's connection may be slow, or drop without a word.
const imageLimit = 2 * time.Minute

// imageDays is how long an owner's images stay after its last one, for an owner whose End never removed them.
const imageDays = 7

// imageFolder is where owner's (a job's or blank terminal's id) images are on the machine, as an sh expression.
func (m Machine) imageFolder(owner string) (string, error) {
	if owner == "" || strings.ContainsAny(owner, "/.") {
		return "", fmt.Errorf("no image folder for %q", owner)
	}
	return m.a.own() + "/images/" + quote(owner), nil
}

// SaveImage writes an image pasted into owner's Claude window (a job's or blank terminal's id) to the machine, in a
// folder of the owner's own under code-factory's, outside its worktree, and returns its absolute path there. ext is
// its extension (".png"). The name is made up here. The folder goes with the window (Ending.Images).
func (m Machine) SaveImage(ctx context.Context, owner, ext string, image []byte) (string, error) {
	dir, err := m.imageFolder(owner)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, imageLimit)
	defer cancel()
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails
	// Counted before it takes its name: a connection that drops part way also ends the script's input.
	script := fmt.Sprintf(`umask 077; d=%s; f="$d"/%s
mkdir -p "$d" && cat > "$f.part" || exit 1
[ "$(wc -c < "$f.part")" -eq %d ] || { rm -f "$f.part"; echo "it didn't arrive whole" >&2; exit 1; }
mv -f "$f.part" "$f" || exit 1
find "${d%%/*}" -mindepth 1 -maxdepth 1 -type d -mtime +%d -exec rm -rf {} + 2>/dev/null
printf '%%s' "$f"`, dir, quote(hex.EncodeToString(b)+ext), len(image), imageDays)
	out, err := m.a.run(ctx, script, bytes.NewReader(image))
	if err != nil {
		return "", m.failed("saving the image", err)
	}
	// It is pasted into a terminal: nothing but a plain path may come back.
	p := string(out)
	if !strings.HasPrefix(p, "/") || strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", fmt.Errorf("saving the image%s: the machine said %q", m.a.on(), p)
	}
	return p, nil
}
