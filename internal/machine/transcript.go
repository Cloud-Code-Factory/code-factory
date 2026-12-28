package machine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

// Session is a session whose transcript to read, as plain values: the account's config folder on the machine ("" the
// default, ~/.claude; ~/… in the machine's home; or absolute), the worktree it runs in, and its id. Path, when set,
// is where the transcript is (a hook named it), and the rest isn't used.
type Session struct {
	ConfigDir, Worktree, ID string
	Path                    string
	// From is how many bytes the transcript had when the session was last resumed; 0 when it never was. What is before it
	// says nothing of the session since.
	From int64
}

// path is where Claude Code keeps the session's transcript on its machine: the account's config folder, projects/,
// the worktree's path with everything but letters and digits made "-", then <id>.jsonl. A path that isn't absolute is
// in the machine's home. "" without a worktree or a session.
func (s Session) path() string {
	if s.Path != "" {
		return s.Path
	}
	if s.Worktree == "" || s.ID == "" {
		return ""
	}
	dir := s.ConfigDir
	switch {
	case dir == "":
		dir = ".claude"
	case dir == "~":
		dir = "."
	case strings.HasPrefix(dir, "~/"):
		dir = strings.TrimPrefix(dir, "~/")
	}
	enc := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, s.Worktree)
	return path.Join(dir, "projects", enc, s.ID+".jsonl")
}

// Transcript is what a read of a session's transcript found.
type Transcript struct {
	// Started is false when the transcript isn't there yet: the session hasn't submitted its first prompt. It
	// is true when where the transcript is isn't known, as nothing then says the session hasn't started. A resumed
	// session (Session.From) hasn't started until its transcript has a new turn.
	Started bool
	// Mark stands for how far the transcript and its subagents' (beside it, in <session>/subagents/) have got: it
	// changes when any of them grows. Background agents write only to their own transcripts.
	Mark string
	// Last is the text of the last assistant entry in the transcript's end (TranscriptTail), when it was asked for.
	Last string
}

// TranscriptTail is how much of the end of a transcript a read takes for its last assistant text.
const TranscriptTail = 1 << 20

// resumedPart is how much past Session.From a read looks at for a resumed session's first new turn. More than that with
// none in it is taken for one.
const resumedPart = 256 << 10

// readLimit bounds a read on a worker, where a connection that dropped without a word answers nothing
// (ErrUnreachable).
const readLimit = 20 * time.Second

// Transcript reads session s's transcript: whether it has started, how far it has got, and, with last, its last
// assistant text. It is one read: natively on the Mac, with no shell, and one bounded round trip on a worker. A
// session whose transcript can't be found (no worktree or no id) reads as started, with nothing read.
func (m Machine) Transcript(ctx context.Context, s Session, last bool) (Transcript, error) {
	p := s.path()
	if p == "" {
		return Transcript{Started: true}, nil
	}
	if m.a.remote() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, readLimit)
		defer cancel()
	}
	own := part{path: p, off: -TranscriptTail}
	switch {
	case last:
		own.max = TranscriptTail
	case s.From > 0:
		own.off, own.max = s.From, resumedPart
	}
	gots, err := m.a.read(ctx, []part{own, {path: strings.TrimSuffix(p, ".jsonl") + "/subagents/*.jsonl"}})
	if err != nil {
		return Transcript{}, m.failed("reading a transcript", err)
	}
	if len(gots) == 0 || gots[0].path != p {
		return Transcript{}, fmt.Errorf("reading a transcript%s: no answer for %s", m.a.on(), p)
	}
	var mark strings.Builder
	fmt.Fprintf(&mark, "%d", gots[0].size)
	for _, g := range gots[1:] {
		fmt.Fprintf(&mark, "\x00%s:%d", path.Base(g.path), g.size)
	}
	size, data := gots[0].size, gots[0].data
	t := Transcript{Started: size >= 0, Mark: mark.String()}
	if s.From > 0 {
		if at := max(size-TranscriptTail, 0); last && at < s.From { // some of the tail is from before
			data = data[min(s.From-at, int64(len(data))):]
		}
		t.Started = size-s.From > int64(len(data)) || hasTurn(data)
	}
	if last {
		t.Last = lastAssistantIn(bytes.NewReader(data))
	}
	return t, nil
}

// hasTurn is whether data, lines of a transcript, has an entry of a turn: a prompt or an answer. Claude Code writes
// others as it opens a session.
func hasTurn(data []byte) bool {
	for line := range bytes.Lines(data) {
		var e struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &e) == nil && (e.Type == "user" || e.Type == "assistant") {
			return true
		}
	}
	return false
}

// lastAssistantIn is the text of the last assistant entry in a Claude Code transcript (JSON lines) read from r, or
// its tail: a line cut at the start is skipped.
func lastAssistantIn(r io.Reader) string {
	var last string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var e struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Type != "assistant" {
			continue
		}
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(e.Message.Content, &parts) == nil {
			var b strings.Builder
			for _, p := range parts {
				if p.Type == "text" {
					b.WriteString(p.Text)
				}
			}
			if b.Len() > 0 {
				last = b.String()
			}
			continue
		}
		var s string
		if json.Unmarshal(e.Message.Content, &s) == nil && s != "" {
			last = s
		}
	}
	return last
}
