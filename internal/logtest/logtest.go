// Package logtest captures what code logs through log/slog's default logger, for tests to assert on.
package logtest

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// Record is one log line: its level, message and key=value fields.
type Record struct {
	Level slog.Level
	Msg   string
	Attrs map[string]string
}

// String is the line as the text handler would roughly write it, for failure messages.
func (r Record) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %q", r.Level, r.Msg)
	for k, v := range r.Attrs {
		fmt.Fprintf(&b, " %s=%q", k, v)
	}
	return b.String()
}

// Recorder keeps every record logged while it is the default logger's handler.
type Recorder struct {
	mu   sync.Mutex
	recs []Record
}

// Capture makes a new Recorder slog's default handler (Info and above) until the test ends.
func Capture(t testing.TB) *Recorder {
	t.Helper()
	r := &Recorder{}
	old := slog.Default()
	slog.SetDefault(slog.New(handler{r: r}))
	t.Cleanup(func() { slog.SetDefault(old) })
	return r
}

// All is every record so far.
func (r *Recorder) All() []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Record(nil), r.recs...)
}

// Find is the records with this message.
func (r *Recorder) Find(msg string) []Record {
	var out []Record
	for _, rec := range r.All() {
		if rec.Msg == msg {
			out = append(out, rec)
		}
	}
	return out
}

// Contains is whether any record's message or field values contain s.
func (r *Recorder) Contains(s string) bool {
	for _, rec := range r.All() {
		if strings.Contains(rec.Msg, s) {
			return true
		}
		for _, v := range rec.Attrs {
			if strings.Contains(v, s) {
				return true
			}
		}
	}
	return false
}

type handler struct {
	r     *Recorder
	attrs []slog.Attr
}

func (handler) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelInfo }

func (h handler) Handle(_ context.Context, rec slog.Record) error {
	out := Record{Level: rec.Level, Msg: rec.Message, Attrs: map[string]string{}}
	for _, a := range h.attrs {
		out.Attrs[a.Key] = a.Value.String()
	}
	rec.Attrs(func(a slog.Attr) bool {
		out.Attrs[a.Key] = a.Value.String()
		return true
	})
	h.r.mu.Lock()
	h.r.recs = append(h.r.recs, out)
	h.r.mu.Unlock()
	return nil
}

func (h handler) WithAttrs(as []slog.Attr) slog.Handler {
	return handler{r: h.r, attrs: append(append([]slog.Attr(nil), h.attrs...), as...)}
}

func (h handler) WithGroup(string) slog.Handler { return h }
