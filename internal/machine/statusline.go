package machine

// A job on a worker shows the account's own status line, as a job on the Mac does: the worker account's own
// statusLine command when its settings.json there has one, otherwise the Mac's, with the script it runs copied
// over, and code-factory's own line (statusline.Run's fallback) when neither has one.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// statusLineTimeout bounds each round trip the status line costs a start on a worker.
const statusLineTimeout = 20 * time.Second

// ownStatusLine is the own command of the status line of a job on the worker, for acct; "" when there is none.
// settings is the account's settings.json there, as Open's first round trip read it (nil: none could be read). The
// worker's own comes first; then the Mac's, whose script, when it names one, is copied to cf/statusline/<hash>/ on
// the worker and the command pointed at the copy. A failure along the way never fails the start: a script that can't
// be copied leaves the Mac's command as written.
func (w worker) ownStatusLine(ctx context.Context, cf string, acct config.Account, settings []byte) string {
	if own := accounts.StatusLineIn(settings); own != "" {
		return own
	}
	own := accounts.OwnStatusLine(acct.ConfigDir, w.macHome)
	if own == "" {
		return ""
	}
	start, end, local := scriptToken(own, w.macHome)
	if local == "" {
		return own
	}
	copied, err := w.copyScript(ctx, cf, local)
	if err != nil {
		slog.Warn("copying the account's status line script to a worker: its command is sent as written", "worker", w.alias,
			"script", local, "error", err)
		return own
	}
	return own[:start] + quote(copied) + own[end:]
}

// copyScript copies the file local to cf/statusline/<hash of its mode and content>/<its name> on the worker, with its
// mode, unless it is there already, and returns the copy's path. It is written to a temporary name, then moved into
// place.
func (w worker) copyScript(ctx context.Context, cf, local string) (string, error) {
	b, err := os.ReadFile(local)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(local)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%o\x00", info.Mode().Perm())
	h.Write(b)
	dest := path.Join(cf, "statusline", hex.EncodeToString(h.Sum(nil))[:16], filepath.Base(local))
	rctx, cancel := context.WithTimeout(ctx, statusLineTimeout)
	defer cancel()
	out, err := w.run(rctx, fmt.Sprintf(`[ -f %s ] || echo copy; exit 0`, quote(dest)), nil)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(out)) != "copy" {
		return dest, nil
	}
	if _, err := w.run(rctx, fmt.Sprintf(`f=%s; mkdir -p "$(dirname "$f")" && cat > "$f.$$" && chmod %o "$f.$$" && mv -f "$f.$$" "$f"`,
		quote(dest), info.Mode().Perm()), bytes.NewReader(b)); err != nil {
		return "", err
	}
	return dest, nil
}

// scriptToken finds the first word of the shell command cmd that names a script file here: after a leading ~/, $HOME/
// or ${HOME}/ is expanded to home, an absolute path to a regular text file outside the system's own folders (systemFile),
// so in /bin/bash ~/x.sh, /usr/bin/env node ~/x.js or ~/.local/bin/node ~/x.js the script is named, not the interpreter
// (a binary: textFile). It returns the word's span in cmd and the file;
// file is "" when no word names one. Words are split as a shell splits them, quotes included; a word with any other
// expansion names no file.
func scriptToken(cmd, home string) (start, end int, file string) {
	i := 0
	for i < len(cmd) {
		for i < len(cmd) && isSeparator(cmd[i]) {
			i++
		}
		if i >= len(cmd) {
			break
		}
		start = i
		var val strings.Builder
		bad, single, double := false, false, false
		if home != "" && strings.HasPrefix(cmd[i:], "~/") {
			val.WriteString(home)
			i++
		}
	word:
		for i < len(cmd) {
			c := cmd[i]
			switch {
			case single:
				if c == '\'' {
					single = false
				} else {
					val.WriteByte(c)
				}
			case c == '\'' && !double:
				single = true
			case c == '"':
				double = !double
			case c == '\\':
				if i+1 < len(cmd) && (!double || strings.IndexByte("$\"\\`", cmd[i+1]) >= 0) {
					i++
					val.WriteByte(cmd[i])
				} else {
					val.WriteByte(c)
				}
			case c == '$':
				if n := homeVar(cmd[i:]); n > 0 && home != "" {
					val.WriteString(home)
					i += n
					continue
				}
				bad = true
				val.WriteByte(c)
			case c == '`':
				bad = true
				val.WriteByte(c)
			case !double && isSeparator(c):
				break word
			default:
				val.WriteByte(c)
			}
			i++
		}
		end = i
		if v := val.String(); !bad && filepath.IsAbs(v) && !systemFile(v) {
			if info, err := os.Stat(v); err == nil && info.Mode().IsRegular() && textFile(v) {
				return start, end, v
			}
		}
	}
	return 0, 0, ""
}

// systemFile says whether the file at the absolute path p is in one of the folders the system's own programs live in
// (/bin, /sbin, /usr, /opt/homebrew, /System): an interpreter a status line command runs its script with, never the
// script to copy to a worker.
func systemFile(p string) bool {
	for _, dir := range []string{"/bin/", "/sbin/", "/usr/", "/opt/homebrew/", "/System/"} {
		if strings.HasPrefix(p, dir) {
			return true
		}
	}
	return false
}

// textFile says whether the file at p reads as text, a script rather than a program: no NUL byte in its first 8 KiB, as
// every executable format (ELF, Mach-O) has in its header.
func textFile(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 8192)
	n, _ := io.ReadFull(f, buf)
	return bytes.IndexByte(buf[:n], 0) < 0
}

// homeVar is the length of $HOME or ${HOME} at the start of s, 0 when neither is there.
func homeVar(s string) int {
	if strings.HasPrefix(s, "${HOME}") {
		return len("${HOME}")
	}
	if strings.HasPrefix(s, "$HOME") {
		if n := len("$HOME"); len(s) == n || !(s[n] == '_' || s[n] >= 'a' && s[n] <= 'z' || s[n] >= 'A' && s[n] <= 'Z' || s[n] >= '0' && s[n] <= '9') {
			return n
		}
	}
	return 0
}

func isSeparator(c byte) bool { return strings.IndexByte(" \t\n;|&<>()", c) >= 0 }
