package machine

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// imageLimit bounds SaveImage: a worker's connection may be slow, or drop without a word.
const imageLimit = 2 * time.Minute

// imageDays is how long the images of an owner whose window is gone, but whose End never removed them, stay after its
// last one.
const imageDays = 7

// receivingMark is what SaveImage's script prints once it is reading the image: the machine has answered, however
// long the image then takes.
const receivingMark = "receiving\n"

// imageFolder is where owner's (a job's or blank terminal's id) images are on the machine, as an sh expression.
func (m Machine) imageFolder(owner string) (string, error) {
	if owner == "" || strings.ContainsAny(owner, "/.") {
		return "", fmt.Errorf("no image folder for %q", owner)
	}
	return m.a.own() + "/images/" + quote(owner), nil
}

// SaveImage writes an image pasted into owner's Claude window (a job's or blank terminal's id) to the machine, in a
// folder of the owner's own under code-factory's, outside its worktree, and returns its absolute path there. ext is
// its extension (".png"). The name is made up here. The folder goes with the window (Ending.Images). live are the owners
// whose windows are open: the sweep of old folders leaves theirs.
func (m Machine) SaveImage(ctx context.Context, owner, ext string, image []byte, live []string) (string, error) {
	return m.saveImage(ctx, owner, ext, bytes.NewReader(image), len(image), live)
}

func (m Machine) saveImage(ctx context.Context, owner, ext string, image io.Reader, size int, live []string) (string, error) {
	dir, err := m.imageFolder(owner)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, imageLimit)
	defer cancel()
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails
	keep := ""
	for _, id := range live {
		if _, err := m.imageFolder(id); err == nil { // a plain id, so no pattern of find's
			keep += " ! -name " + quote(id)
		}
	}
	// Counted before it takes its name: a connection that drops part way also ends the script's input.
	script := fmt.Sprintf(`umask 077; d=%s; f="$d"/%s
mkdir -p "$d" && echo receiving && cat > "$f.part" || exit 1
[ "$(wc -c < "$f.part")" -eq %d ] || { rm -f "$f.part"; echo "it didn't arrive whole" >&2; exit 1; }
mv -f "$f.part" "$f" || exit 1
find "${d%%/*}" -mindepth 1 -maxdepth 1 -type d -mtime +%d%s -exec rm -rf {} + 2>/dev/null
printf '%%s' "$f"`, dir, quote(hex.EncodeToString(b)+ext), size, imageDays, keep)
	out, err := m.a.run(ctx, script, image)
	rest, receiving := strings.CutPrefix(string(out), receivingMark)
	if err != nil {
		if receiving && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// A slow connection, not a machine that can't be reached.
			m.a.answered()
			return "", fmt.Errorf("saving the image%s took too long: the connection to it is slow", m.a.on())
		}
		return "", m.failed("saving the image", err)
	}
	// It is pasted into a terminal: nothing but a plain path may come back.
	p := rest
	if !strings.HasPrefix(p, "/") || strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", fmt.Errorf("saving the image%s: the machine said %q", m.a.on(), p)
	}
	return p, nil
}
