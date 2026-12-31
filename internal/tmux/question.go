package tmux

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Asks says whether the session in a pane finished its turn on a question in plain text.
type Asks int

const (
	// AsksNo: it didn't, or its screen doesn't show clearly that it did.
	AsksNo Asks = iota
	// AsksYes: Claude's last message ends in a question mark, and nothing is still running.
	AsksYes
	// AsksUnseen: the screen doesn't show how the last message ends, as when a long answer in the input box pushes it
	// off a phone-sized pane.
	AsksUnseen
)

// Turn is what a session's screen shows of its turn.
type Turn struct {
	State string // as PaneState's
	// Asks is whether the session, idle, ended its turn on a plain-text question. The state stays idle, as such a session
	// still takes typed text.
	Asks Asks
	// Running is whether background tasks (agents, shells, monitors) still run after its last turn.
	Running bool
	// Ended is whether the session, idle, shows a turn that ended, with nothing typed since.
	Ended bool
}

// PaneTurn reads pane's screen for its session's turn.
func (t *Tmux) PaneTurn(ctx context.Context, pane string) Turn {
	state, running, screen := t.PaneStateAgents(ctx, pane)
	return PaneRead{State: state, Agents: running, Screen: screen}.Turn()
}

// Turn is PaneTurn of a screen already read.
func (r PaneRead) Turn() Turn {
	if r.State != StateIdle {
		return Turn{State: r.State, Running: r.Agents}
	}
	return Turn{State: r.State, Asks: lastMessageAsks(r.Screen), Running: r.Agents, Ended: turnEnded(r.Screen)}
}

// turnEnded reads an idle screen for the finished line of a turn that ended, above the input box, with neither a line
// you typed nor a message of Claude's under it: either starts another turn.
func turnEnded(screen string) bool {
	lines, _ := aboveInput(screen)
	for _, l := range slices.Backward(lines) {
		text, message := messageStart(l)
		switch {
		case strings.HasPrefix(l, "❯"), strings.HasPrefix(l, "!"), message && !strings.HasPrefix(text, "How is Claude doing"):
			return false
		case !message && !strings.HasPrefix(l, " ") && finishedLine.MatchString(l):
			return true
		}
	}
	return false
}

// toolCall is a tool call's line, such as "⏺ Bash(make test)" or "⏺ github - get_me (MCP)(…)", which starts as a
// message does. A message can start so too ("parse() is unused. Remove it?"): isToolCall tells them apart.
var toolCall = regexp.MustCompile(`^[\w:.-]+(?: - .+ \(MCP\))?\(`)

// isToolCall says whether text, a whole block without its bullet, is a tool call: the bracket after the tool's name
// closes at the very end, or never.
func isToolCall(text string) bool {
	name := toolCall.FindString(text)
	if name == "" {
		return false
	}
	depth := 1
	for i, r := range text[len(name):] {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 {
			return len(name)+i+1 == len(text)
		}
	}
	return strings.HasSuffix(text, ")") // a bracket in its own text never closes: "Bash(grep '(why?')"
}

// oneLine is lines, as a narrow pane wraps them, joined with single spaces.
func oneLine(lines []string) string {
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
}

// messageStart is line without the bullet that starts Claude's messages (● off a Mac), and whether it had one.
func messageStart(line string) (string, bool) {
	for _, bullet := range []string{"⏺ ", "● "} {
		if rest, ok := strings.CutPrefix(line, bullet); ok {
			return rest, true
		}
	}
	return line, false
}

// aboveInput is the lines above Claude Code's input box (belowInput says how it is drawn; its prompt is ! in bash mode),
// without trailing spaces, and whether the box is there.
func aboveInput(screen string) ([]string, bool) {
	lines := strings.Split(screen, "\n")
	for i := range lines {
		lines[i] = strings.TrimRightFunc(lines[i], unicode.IsSpace)
	}
	closed := false // a rule is below
	for i := len(lines) - 1; i > 0; i-- {
		if inputRule.MatchString(lines[i]) {
			closed = true
		} else if closed && (strings.HasPrefix(lines[i], "❯") || strings.HasPrefix(lines[i], "!")) && inputRule.MatchString(lines[i-1]) {
			return lines[:i-1], true
		}
	}
	return nil, false
}

// lastMessageAsks reads an idle screen for a turn that ended on a question. What is above the input box is blocks: a
// line starting at the left edge, then the indented and blank lines under it. Claude's message is a block that starts
// with its bullet, unless the message is longer than the screen: then its end is the indented text at the top, and
// only a finished line below it tells that it ended a turn.
func lastMessageAsks(screen string) Asks {
	lines, ok := aboveInput(screen)
	if !ok {
		return AsksUnseen
	}
	finished := false
	for {
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) == 0 {
			return AsksUnseen
		}
		start := len(lines) - 1
		for start > 0 && (lines[start] == "" || strings.HasPrefix(lines[start], " ")) {
			start--
		}
		block := lines[start:]
		text, message := messageStart(block[0])
		switch {
		case strings.HasPrefix(block[0], "※"), // the recap Claude Code adds while you're away
			message && strings.HasPrefix(oneLine(append([]string{text}, block[1:]...)), "How is Claude doing this session?"): // its own survey
		case strings.HasPrefix(block[0], "❯"), strings.HasPrefix(block[0], "!"):
			return AsksNo // what you typed, which can read as a finished line ("❯ wait for 5m")
		case !message && !strings.HasPrefix(block[0], " ") && finishedLine.MatchString(block[0]):
			// Not agentsRunning's answer: it reads only the bottom of the screen, which a long answer in the input box
			// fills, and it can be an older turn's when the last one has no finished line.
			if stillRunning.MatchString(oneLine(block)) {
				return AsksNo
			}
			finished = true
		case message:
			whole := append([]string{text}, block[1:]...)
			if isToolCall(strings.Join(whole, "\n")) {
				return AsksNo
			}
			return blockAsks(whole, false)
		case block[0] == "" || strings.HasPrefix(block[0], " "):
			if !finished {
				return AsksUnseen // scrolled up, or a message with no finished line
			}
			return blockAsks(block, true)
		default:
			return AsksNo // a line of Claude Code's own
		}
		lines = lines[:start]
	}
}

// blockAsks says whether block, which ends in text, ends its last paragraph in a question. A tool's output, under a ⎿,
// isn't Claude's text. With the block's start cut off, the ⎿ may be too: its output is indented further than a
// message's two spaces. A list item's lines are too, so a last paragraph of only such lines could be either: AsksUnseen.
func blockAsks(block []string, cut bool) Asks {
	for _, l := range block {
		if strings.HasPrefix(strings.TrimSpace(l), "⎿") {
			return AsksNo
		}
	}
	if !EndsInQuestion(block[len(block)-1]) {
		return AsksNo
	}
	if !cut {
		return AsksYes
	}
	for i := len(block) - 1; i >= 0 && block[i] != ""; i-- {
		if rest, ok := strings.CutPrefix(block[i], "  "); ok && !strings.HasPrefix(rest, " ") {
			return AsksYes
		}
	}
	return AsksUnseen
}

// EndsInQuestion says whether line ends in a question mark, whatever closing quotes, brackets and Markdown marks follow
// it.
func EndsInQuestion(line string) bool {
	line = strings.TrimRightFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.In(r, unicode.Pe, unicode.Pf) || strings.ContainsRune("\"'`*_~>", r)
	})
	r, _ := utf8.DecodeLastRuneInString(line)
	return strings.ContainsRune("?？؟", r)
}

// LastParagraph is the last paragraph of the message a finished turn left on screen, a row to a line: the rows just
// above the last finished line. "" when there is no finished line, or a newer message is below it.
func LastParagraph(screen string) string {
	lines := strings.Split(screen, "\n")
	end := len(lines) - 1
	for ; end >= 0 && !finishedLine.MatchString(lines[end]); end-- {
		text, message := messageStart(lines[end])
		if message && !strings.HasPrefix(text, "How is Claude doing") { // its own survey is no newer message
			return ""
		}
	}
	for end--; end >= 0 && strings.TrimSpace(lines[end]) == ""; end-- {
	}
	var rows []string
	for ; end >= 0 && strings.TrimSpace(lines[end]) != ""; end-- {
		row, _ := messageStart(lines[end])
		rows = append([]string{strings.TrimSpace(row)}, rows...)
	}
	return strings.Join(rows, "\n")
}
