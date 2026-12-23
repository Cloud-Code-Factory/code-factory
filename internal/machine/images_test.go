package machine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An image arrives whole in its owner's own folder under code-factory's, readable only by the user, and goes with the
// owner's window; another owner's stays.
func TestContractAnImageIsSavedAndGoesWithItsWindow(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		image := bytes.Repeat([]byte("\x89PNG\r\n\x1a\n\x00'\"$"), 100_000) // over a pipe's buffer, with bytes a shell would mangle
		save := func(owner string) string {
			t.Helper()
			p, err := r.machine.SaveImage(ctx, owner, ".png", image)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
		a, b, other := save("ab12cd"), save("ab12cd"), save("ef34")
		f, err := r.machine.a.folders(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if a == b || filepath.Dir(a) != filepath.Join(f.Own, "images", "ab12cd") || filepath.Ext(a) != ".png" {
			t.Errorf("saved at %q and %q, code-factory's folder %q", a, b, f.Own)
		}
		if got, err := os.ReadFile(a); err != nil || !bytes.Equal(got, image) {
			t.Errorf("the image came through as %d bytes (%v), want %d", len(got), err, len(image))
		}
		if fi, err := os.Stat(a); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("its mode: %v %v", fi.Mode(), err)
		}
		w := window(t, r, "widgets-claude-ab12", "ab12cd")
		if _, err := r.machine.End(ctx, Ending{Window: Window{ID: w.ID, Terminal: "ab12cd"}, Rule: Keep, Images: "ab12cd"}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Dir(a)); !os.IsNotExist(err) {
			t.Errorf("its images are still there: %v", err)
		}
		if _, err := os.Stat(other); err != nil {
			t.Errorf("another owner's image went: %v", err)
		}
	})
}

// Images whose owner's End never came go once they are old, when another is saved.
func TestContractOldImagesGo(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		old, err := r.machine.SaveImage(ctx, "old", ".png", []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		then := time.Now().AddDate(0, 0, -imageDays-2)
		if err := os.Chtimes(filepath.Dir(old), then, then); err != nil {
			t.Fatal(err)
		}
		now, err := r.machine.SaveImage(ctx, "new", ".png", []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Errorf("the old image is still there: %v", err)
		}
		if _, err := os.Stat(now); err != nil {
			t.Errorf("the new image: %v", err)
		}
	})
}

// An owner that isn't a plain id names no folder, to save in or to remove.
func TestAnImagesOwnerIsAPlainID(t *testing.T) {
	m := Machines{Dir: t.TempDir()}.For("")
	for _, owner := range []string{"", "..", "a/b"} {
		if p, err := m.SaveImage(context.Background(), owner, ".png", []byte("x")); err == nil {
			t.Errorf("owner %q: saved at %q", owner, p)
		}
	}
	if _, err := m.End(context.Background(), Ending{Images: "../x"}); err == nil || !strings.Contains(err.Error(), "no image folder") {
		t.Errorf("End: %v", err)
	}
}
