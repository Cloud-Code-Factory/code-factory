package tmux

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
)

// What a terminal puts around a paste for a program that asked for bracketed paste. The page's terminal always does:
// tmux's attach client asks for it, whatever the program in the pane wants.
var (
	pasteStart = []byte("\x1b[200~")
	pasteEnd   = []byte("\x1b[201~")
)

// cutPaste splits a frame of keystrokes around the paste in it: what was typed before it, the pasted text and what was
// typed after. The page sends at most one paste a frame, so the paste runs to the frame's last end marker, and markers
// before that are part of the text: they are taken out, so none ends the paste early in the program.
func cutPaste(data []byte) (before, text, after []byte, ok bool) {
	before, rest, ok := bytes.Cut(data, pasteStart)
	end := bytes.LastIndex(rest, pasteEnd)
	if !ok || end < 0 {
		return data, nil, nil, false
	}
	return before, withoutMarkers(rest[:end]), rest[end+len(pasteEnd):], true
}

// withoutMarkers is text with no paste marker left in it, nor one made by taking another out.
func withoutMarkers(text []byte) []byte {
	out := make([]byte, 0, len(text))
	for _, b := range text {
		out = append(out, b)
		if b == '~' && (bytes.HasSuffix(out, pasteStart) || bytes.HasSuffix(out, pasteEnd)) {
			out = out[:len(out)-len(pasteStart)] // the two are as long
		}
	}
	return out
}

// noSanitizeFlag is a tmux that doesn't know paste-buffer -S refusing it.
var noSanitizeFlag = regexp.MustCompile(`unknown flag -S|usage: paste-buffer`)

// paste has tmux paste text into pane, which puts the markers around it only if the program there asked for them.
//
// text may be a secret: it goes to tmux on stdin, into a buffer with a name of its own (which tmux never takes for the
// user's latest one, or puts on the clipboard) that is gone afterwards, also when pasting fails.
//
// Where the window's panes are synchronized, the others get the paste too, as they get typed keys: paste-buffer, unlike
// send-keys, goes to its own pane only.
func (t *Tmux) paste(ctx context.Context, pane string, text []byte) error {
	out, err := t.pasteBuffer(ctx, pane, text)
	if err != nil {
		return err
	}
	if strings.HasPrefix(out, inMode) { // tmux reads the keys as its own commands
		return t.typeKeys(ctx, pane, bytes.Join([][]byte{pasteStart, text, pasteEnd}, nil))
	}
	if panes := strings.Fields(out); slices.Contains(panes, pane) || slices.Contains(panes, hidden+pane) {
		for _, other := range panes {
			if other != pane && !strings.HasPrefix(other, hidden) {
				_, _ = t.pasteBuffer(ctx, other, text) // one that has just gone is passed over, as tmux does for keys
			}
		}
	}
	return nil
}

// inMode is what pasteBuffer prints first for a pane in a mode, which it pastes nothing into.
const inMode = "in a mode"

// synchronized prints, for list-panes, the panes that tmux gives the keys typed into another synchronized one, and,
// after hidden, those it doesn't only because another pane is zoomed: keys typed into one of these still go to that one.
const (
	hidden       = "hidden:"
	synchronized = "#{?pane_synchronized,#{?pane_in_mode,,#{?pane_dead,,#{?pane_input_off,," +
		"#{?window_zoomed_flag,#{?pane_active,," + hidden + "},}#{pane_id}}}},}"
)

// pasteBuffer pastes text into pane alone, by way of a buffer, and returns inMode or the window's synchronized panes.
func (t *Tmux) pasteBuffer(ctx context.Context, pane string, text []byte) (string, error) {
	id := make([]byte, 8)
	_, _ = rand.Read(id) // never fails
	buffer := "code-factory-" + hex.EncodeToString(id)

	paste := func(flags string) string {
		return "paste-buffer -d -p -r " + flags + "-b " + buffer + " -t " + pane
	}
	if len(text) == 0 { // tmux has no empty buffers; a tmux that can't tell what the program asked for pastes nothing
		text = slices.Concat(pasteStart, pasteEnd)
		paste = func(flags string) string {
			return `if-shell -F -t ` + pane + ` "#{bracket_paste_flag}" "paste-buffer -d -r ` + flags + `-b ` + buffer +
				` -t ` + pane + `" "delete-buffer -b ` + buffer + `"`
		}
	}

	// Pasting goes past copy mode to the program, so whether the pane is in one is asked in the same call. -r keeps line
	// breaks as they are, and so does -S everything else, in the versions of tmux that would escape it.
	command := func(flags string) []string {
		return []string{"if-shell", "-F", "-t", pane, "#{pane_in_mode}",
			"delete-buffer -b " + buffer + " ; display-message -p '" + inMode + "'",
			paste(flags),
			";", "list-panes", "-t", pane, "-F", synchronized}
	}
	out, err := t.runInput(ctx, text, append([]string{"load-buffer", "-b", buffer, "-", ";"}, command("-S ")...)...)
	if err != nil && noSanitizeFlag.MatchString(err.Error()) {
		out, err = t.Run(ctx, command("")...)
	}
	if err != nil {
		_, _ = t.Run(context.WithoutCancel(ctx), "delete-buffer", "-b", buffer)
		return "", err
	}
	return out, nil
}
