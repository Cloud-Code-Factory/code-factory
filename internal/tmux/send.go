package tmux

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
)

// tailLines is how much of the bottom of a screen the state rules read: a dialog scrolled further up is over.
const tailLines = 25

// tail is the last tailLines lines of screen, trailing newlines dropped.
func tail(screen string) []string {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	return lines[max(0, len(lines)-tailLines):]
}

// lineStart is line without its leading whitespace and box borders.
func lineStart(line string) string {
	return strings.TrimLeftFunc(line, func(r rune) bool { return unicode.IsSpace(r) || r == '│' || r == '|' })
}

// setupScreens begin the lines of Claude Code's first-run setup: the theme picker, signing in, the terminal
// setup offer.
var setupScreens = []string{
	"Choose the text style that looks best with your terminal",
	"Select login method",
	"Browser didn't open? Use the url below to sign in",
	"Paste code here if prompted",
	"Login successful. Press Enter to continue",
	"Use Claude Code's terminal setup?",
}

// trustOption is the folder-trust check's yes, read at a line's start.
var trustOption = regexp.MustCompile(`^(?:❯\s*)?[0-9]\.\s+Yes, I trust this folder`)

// permissionMarks, anywhere in the tail, mean a permission prompt.
var permissionMarks = []string{
	"Do you want to proceed",
	"Do you want to make this edit",
	"Do you want to create",
	"Do you want to allow",
	"❯ 1. Yes",
}

// menuOption is a choice menu's selected option.
var menuOption = regexp.MustCompile(`❯ [0-9]+\.`)

// workingLine is Claude Code's spinner line while a turn runs: a glyph, whitespace, a word and text up to an ellipsis,
// then, after nothing but spaces, an elapsed time in parentheses.
var workingLine = regexp.MustCompile(`^\s*\S\s+\S.*…\s*\([0-9]+[hms]`)

// inputRule is a rule Claude Code draws above and below its input box; the one above may carry the session's name,
// anywhere in it.
var inputRule = regexp.MustCompile(`^─(?:.*─)?$`)

// belowInput is what of lines can hold a prompt: those below Claude Code's input box (a rule, then a line starting ❯,
// then a rule), or all of them when it isn't drawn. A prompt takes the box's place, so with the box there, a numbered
// line in it or above it is what you typed ("❯ 1. rename the flag"), not a menu.
func belowInput(lines []string) []string {
	for i := len(lines) - 1; i > 0; i-- {
		if !strings.HasPrefix(lines[i], "❯") || !inputRule.MatchString(lines[i-1]) {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if inputRule.MatchString(lines[j]) {
				return lines[j+1:]
			}
		}
	}
	return lines
}

// screenState is the state a captured screen shows. The rules are checked in order, as some screens match several.
func screenState(screen string) string {
	all := tail(screen)
	lines := belowInput(all) // where a prompt can be
	for _, l := range lines {
		s := lineStart(l)
		for _, p := range setupScreens {
			if strings.HasPrefix(s, p) {
				return StateFirstRun
			}
		}
	}
	for _, l := range lines {
		s := lineStart(l)
		if strings.HasPrefix(s, "Accessing workspace:") || trustOption.MatchString(s) {
			return StateTrust
		}
	}
	text := strings.Join(lines, "\n")
	for _, m := range permissionMarks {
		if strings.Contains(text, m) {
			return StatePermission
		}
	}
	if menuOption.MatchString(text) || strings.Contains(text, "Enter to select") || strings.Contains(text, "Type something") {
		return StateInput
	}
	if strings.Contains(strings.Join(all, "\n"), "esc to interrupt") {
		return StateBusy
	}
	for _, l := range all {
		if workingLine.MatchString(l) {
			return StateBusy
		}
	}
	return StateIdle
}

// finishedLine is the line Claude Code prints when a turn ends, such as "✻ Cogitated for 1m 52s · done 11:15 AM".
var finishedLine = regexp.MustCompile(`^\s*\S\s+\S+ for [0-9]+[hms]`)

// stillRunning is the clause a finished line ends with while background tasks run: a bare count, or a list of counts
// of tasks by type (agents, shells, monitors). Any type counts, with up to one word before it ("2 background shells"),
// so one Claude Code adds later does too.
var stillRunning = func() *regexp.Regexp {
	word := `\pL[\pL\pN_-]*`
	typed := `[0-9]+ (?:` + word + ` )?` + word
	sep := `(?:, and |, | and )`
	return regexp.MustCompile(`· (?:` + typed + `(?:` + sep + typed + `)*(?:` + sep + `[0-9]+)?|[0-9]+) still running`)
}()

// agentsRunning says whether the last finished line on screen says background tasks are still running,
// reading the indented lines a narrow pane wraps it onto.
func agentsRunning(screen string) bool {
	lines := tail(screen)
	last := -1
	for i, l := range lines {
		if finishedLine.MatchString(l) {
			last = i
		}
	}
	if last < 0 {
		return false
	}
	joined := lines[last]
	for _, l := range lines[last+1:] {
		trimmed := strings.TrimSpace(l)
		if !strings.HasPrefix(l, " ") || trimmed == "" || finishedLine.MatchString(l) {
			break
		}
		if r, _ := utf8.DecodeRuneInString(trimmed); strings.ContainsRune("❯>─│╭╰|", r) {
			break
		}
		joined += " " + l
	}
	return stillRunning.MatchString(strings.Join(strings.Fields(joined), " "))
}

// maxText is the most characters CleanText lets through.
const maxText = 4000

var lineBreaks = regexp.MustCompile(`\s*[\r\n]+\s*`)

// CleanText makes operator text safe to type as one line: line breaks become spaces (Enter is never typed mid-message),
// tabs become spaces, and control, bidi-reordering and unprintable characters go. Nothing left, or more than maxText
// characters, is an error.
func CleanText(s string) (string, error) {
	s = lineBreaks.ReplaceAllString(s, " ")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return -1
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
			return -1
		case !unicode.IsPrint(r) && !unicode.IsSpace(r):
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("nothing to send")
	}
	if n := utf8.RuneCountInString(s); n > maxText {
		return "", fmt.Errorf("text is %d characters, more than the %d allowed", n, maxText)
	}
	return s, nil
}

// Blocked is a refusal to type, for a reason the operator can act on.
type Blocked struct{ Msg string }

func (b Blocked) Error() string { return b.Msg }

// NotResponding is a session that couldn't be typed into, or whose screen couldn't be read, because tmux gave no answer.
type NotResponding struct {
	Typed bool  // something may have been typed; otherwise nothing was
	Err   error // what tmux's call failed with, when it is known
}

func (n NotResponding) Error() string {
	if n.Typed {
		return "the session stopped responding while it was typed into: look at its terminal before trying again"
	}
	return "the session isn't responding: try again in a moment"
}

func (n NotResponding) Unwrap() error { return n.Err }

// sendable says whether a pane in state takes typed text: at a prompt, or busy (Claude Code queues it).
func sendable(state string) bool { return state == StateIdle || state == StateBusy }

// refusal is why nothing is typed into a pane in state.
func refusal(state string) Blocked {
	switch state {
	case StatePermission:
		return Blocked{"the session is asking for permission: answer that first"}
	case StateTrust:
		return Blocked{"the session is asking whether to trust its folder: answer it yourself, in the terminal or with Send"}
	case StateFirstRun:
		return Blocked{"Claude Code is in its first-run setup on that machine: finish it yourself, in the terminal or with Send"}
	case StateInput:
		return Blocked{"the session is showing a choice menu: answer it in the terminal"}
	case StateDead:
		return Blocked{"the session has ended"}
	}
	return Blocked{"the session's window is gone"}
}

// TypeLine types text (already cleaned) into pane and presses Enter, only at a prompt or while busy. Anything else,
// before or (but for Enter) while typing, is a Blocked; a session that gives no answer is NotResponding, and Enter isn't
// pressed in one that stopped answering once the text was in.
func (t *Tmux) TypeLine(ctx context.Context, pane, text string) error {
	return t.typeLine(ctx, pane, text, false)
}

// SendLine is the operator's own Send: TypeLine, except that it also answers the folder-trust check and the first-run
// setup.
func (t *Tmux) SendLine(ctx context.Context, pane, text string) error {
	return t.typeLine(ctx, pane, text, true)
}

func (t *Tmux) typeLine(ctx context.Context, pane, text string, own bool) error {
	if err := checkPane(pane); err != nil {
		return err
	}
	state := t.PaneState(ctx, pane)
	if state == StateNotResponding {
		return NotResponding{}
	}
	if own && (state == StateTrust || state == StateFirstRun) {
		if err := t.typeOnce(ctx, pane, text, true); err != nil {
			return err
		}
		return t.typeOnce(ctx, pane, "Enter", false)
	}
	if !sendable(state) {
		return refusal(state)
	}
	if err := t.typeOnce(ctx, pane, text, true); err != nil {
		return err
	}
	switch t.PaneState(ctx, pane) {
	case StateNotResponding:
		return NotResponding{Typed: true}
	case StatePermission, StateInput, StateTrust, StateFirstRun:
		return Blocked{"the text was typed but not sent: a question appeared meanwhile; open the terminal to finish"}
	}
	return t.typeOnce(ctx, pane, "Enter", false)
}

// typeOnce is SendKeys, with NotResponding for a call that tmux may have carried out without saying so. One whose SSH
// session was refused never ran: only before Enter is there text in the pane already.
func (t *Tmux) typeOnce(ctx context.Context, pane, keys string, literal bool) error {
	err := t.SendKeys(ctx, pane, keys, literal)
	if cutOff(err) || t.Unreachable(err) {
		return NotResponding{Typed: !literal || !errors.As(err, new(sshrefusal.Error)), Err: err}
	}
	return err
}
