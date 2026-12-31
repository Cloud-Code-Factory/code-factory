package sshrefusal

import (
	"bytes"
	"io"
	"strings"
)

// ranMark is a line a script says on stderr first, to tell that it runs. A refused session's ssh says so on stderr and
// exits as a script can, so without the mark a script that failed with the same words would be taken for one that never
// ran, and its worker for one that can't be reached.
const ranMark = "code-factory: the script runs"

// RanScript goes before a script, whose output then goes through CutRan or a RanWriter.
const RanScript = "echo '" + ranMark + "' >&2\n"

// CutRan is said, what a script after RanScript printed on stderr, without the mark, and whether the script ran.
func CutRan(said string) (string, bool) {
	before, after, ok := strings.Cut("\n"+said, "\n"+ranMark+"\n")
	if !ok {
		return said, false
	}
	return strings.TrimPrefix(before+"\n"+after, "\n"), true
}

// RanWriter is CutRan for output shown as it comes: it passes on to W all but the mark. Flush it once the command ended.
type RanWriter struct {
	W    io.Writer
	Ran  bool   // the script ran
	held []byte // the start of a line that may be the mark
	mid  bool   // what comes next goes on a line that isn't the mark
}

func (w *RanWriter) Write(p []byte) (int, error) {
	const mark = ranMark + "\n"
	if w.Ran {
		return w.W.Write(p)
	}
	in := append(w.held, p...)
	w.held = nil
	var out []byte
	for len(in) > 0 {
		if !w.mid && bytes.HasPrefix(in, []byte(mark)) {
			w.Ran = true
			out = append(out, in[len(mark):]...)
			break
		}
		if !w.mid && strings.HasPrefix(mark, string(in)) {
			w.held = in
			break
		}
		end := bytes.IndexByte(in, '\n') + 1
		if w.mid = end == 0; w.mid {
			end = len(in)
		}
		out, in = append(out, in[:end]...), in[end:]
	}
	if len(out) > 0 {
		if _, err := w.W.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// Flush passes on what was held back.
func (w *RanWriter) Flush() {
	if len(w.held) > 0 {
		_, _ = w.W.Write(w.held)
		w.held = nil
	}
}
