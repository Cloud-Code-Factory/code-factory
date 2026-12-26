package machine

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// part is a bounded part of a file to read: up to max bytes from off, or, when off is negative, from that far before
// the file's end (or its start, for a file shorter than that). A path that isn't absolute is in the machine's home. A
// * in its last element reads every regular file there that matches, in order of name.
//
// A part with a cmd is what that sh command prints, up to max bytes of it, under path as its name: its size is what it
// printed, and what it said on stderr is dropped.
type part struct {
	path     string
	off, max int64
	cmd      string
}

// got is what a read found of one file: its path, as the part named it (a match of a * in its folder as the part gave
// it), its size (-1: it isn't there), and the part read.
type got struct {
	path string
	size int64
	data []byte
}

// glob says whether p reads every file that matches its last element.
func (p part) glob() bool { return strings.Contains(path.Base(p.path), "*") }

// span is the bytes of a file of size that p reads: from start, n of them.
func (p part) span(size int64) (start, n int64) {
	start = p.off
	if start < 0 {
		start = max(size+start, 0)
	}
	start = min(start, size)
	return start, max(min(p.max, size-start), 0)
}

// read on the Mac: natively, with no shell.
func (m mac) read(_ context.Context, parts []part) ([]got, error) {
	home := m.home
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return nil, err
		}
	}
	at := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(home, p)
	}
	var out []got
	for _, p := range parts {
		if p.cmd != "" {
			data, _ := exec.Command("/bin/sh", "-c", p.cmd).Output()
			g := got{path: p.path, size: int64(len(data))}
			g.data = data[:min(int64(len(data)), p.max)]
			out = append(out, g)
			continue
		}
		if !p.glob() {
			out = append(out, readFile(at(p.path), p))
			out[len(out)-1].path = p.path
			continue
		}
		dir, pattern := path.Split(p.path)
		matches, _ := filepath.Glob(filepath.Join(at(dir), pattern))
		sort.Strings(matches)
		for _, f := range matches {
			if g := readFile(f, p); g.size >= 0 {
				g.path = dir + filepath.Base(f)
				out = append(out, g)
			}
		}
	}
	return out, nil
}

// readFile is p's part of the regular file f; size -1 when there is none.
func readFile(f string, p part) got {
	fh, err := os.Open(f)
	if err != nil {
		return got{size: -1}
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return got{size: -1}
	}
	g := got{size: fi.Size()}
	if start, n := p.span(g.size); n > 0 {
		g.data = make([]byte, n)
		k, _ := fh.ReadAt(g.data, start)
		g.data = g.data[:k]
	}
	return g
}

// globPattern is what a part's last element may hold to read every file that matches: nothing sh would read as more
// than a pattern.
func globPattern(s string) bool {
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-*") == ""
}

// readScript reads parts on a worker, from its home: for each file a line "<size> <bytes> <path>", then those bytes
// of it. A file that isn't there is "-1 0 <path>".
const readScript = `cd "$HOME" || exit 1
r() {
	if [ ! -f "$1" ]; then printf '%s 0 %s\n' -1 "$1"; return; fi
	s=$(($(wc -c < "$1")))
	o=$2
	if [ "$o" -lt 0 ]; then o=$((s+o)); [ "$o" -lt 0 ] && o=0; fi
	[ "$o" -gt "$s" ] && o=$s
	n=$((s-o)); [ "$n" -gt "$3" ] && n=$3
	printf '%s %s %s\n' "$s" "$n" "$1"
	if [ "$n" -gt 0 ]; then tail -c +$((o+1)) "$1" | head -c "$n"; fi
}
c() {
	t=$(mktemp) || exit 1
	sh -c "$2" >"$t" 2>/dev/null
	s=$(($(wc -c < "$t")))
	exec 4<"$t"
	rm -f "$t" # before it prints: with the connection gone, printing ends the shell
	n=$s; [ "$n" -gt "$3" ] && n=$3
	printf '%s %s %s\n' "$s" "$n" "$1"
	if [ "$n" -gt 0 ]; then head -c "$n" <&4; fi
	exec 4<&-
}
`

// mostOf is the most bytes parts ask for of the file a worker's answer names; false when none asks for it.
func mostOf(parts []part, name string) (most int64, ok bool) {
	for _, p := range parts {
		if p.cmd == "" && p.glob() {
			dir, pattern := path.Split(strings.TrimPrefix(p.path, "./"))
			in, base := path.Split(name)
			if match, err := path.Match(pattern, base); err != nil || !match || in != dir {
				continue
			}
		} else if strings.TrimPrefix(p.path, "./") != name {
			continue
		}
		most, ok = max(most, p.max), true
	}
	return most, ok
}

// read on a worker: one script, in one round trip, bounded by what the parts ask for.
func (w worker) read(ctx context.Context, parts []part) ([]got, error) {
	var b strings.Builder
	b.WriteString(readScript)
	for _, p := range parts {
		if p.cmd != "" {
			fmt.Fprintf(&b, "c %s %s %d\n", quote(p.path), quote(p.cmd), p.max)
			continue
		}
		if !p.glob() {
			fmt.Fprintf(&b, "r %s %d %d\n", quote(p.path), p.off, p.max)
			continue
		}
		dir, pattern := path.Split(p.path)
		if !globPattern(pattern) {
			return nil, fmt.Errorf("reading %q on %s: not a pattern a read takes", p.path, w.alias)
		}
		if dir == "" {
			dir = "./"
		}
		fmt.Fprintf(&b, "for f in %s%s; do [ -f \"$f\" ] && r \"$f\" %d %d; done\n", quote(dir), pattern, p.off, p.max)
	}
	b.WriteString("exit 0\n")
	out, err := w.run(ctx, b.String(), nil)
	if err != nil {
		return nil, err
	}
	var gots []got
	left := bytes.NewReader(out)
	rd := bufio.NewReader(left)
	for {
		line, err := rd.ReadString('\n')
		if err == io.EOF && line == "" {
			return gots, nil
		}
		f := strings.SplitN(strings.TrimSuffix(line, "\n"), " ", 3)
		if err != nil || len(f) != 3 {
			return nil, fmt.Errorf("reading files on %s: it said %q", w.alias, line)
		}
		size, err1 := strconv.ParseInt(f[0], 10, 64)
		n, err2 := strconv.ParseInt(f[1], 10, 64)
		if err1 != nil || err2 != nil || n < 0 {
			return nil, fmt.Errorf("reading files on %s: it said %q", w.alias, line)
		}
		g := got{path: strings.TrimPrefix(f[2], "./"), size: size}
		// What it says is checked before it is believed: a length only it knows would have room made for it.
		if most, ok := mostOf(parts, g.path); !ok || n > most || n > int64(rd.Buffered()+left.Len()) {
			return nil, fmt.Errorf("reading files on %s: it said %q, more than was asked for or came", w.alias, line)
		}
		if n > 0 {
			g.data = make([]byte, n)
			if _, err := io.ReadFull(rd, g.data); err != nil {
				return nil, fmt.Errorf("reading %s on %s: fewer than its %d bytes came", g.path, w.alias, n)
			}
		}
		gots = append(gots, g)
	}
}
