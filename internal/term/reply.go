package term

const esc = 0x1b

// isReply says whether a frame from the browser is made up only of the terminal's answers to queries tmux's attach
// client sent it (device attributes, mode and position reports, focus, DCS and OSC strings, mouse reports), back to
// back, with nothing else around them. Such a frame goes to the pty; anything else is keys for the pane.
func isReply(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for len(b) > 0 {
		n := replyLen(b)
		if n == 0 {
			return false
		}
		b = b[n:]
	}
	return true
}

// isFocus says whether b is one focus report: the terminal took the focus, or lost it.
func isFocus(b []byte) bool { return string(b) == "\x1b[I" || string(b) == "\x1b[O" }

// usesMouse says whether b, which isReply, has a mouse report of a button or the wheel: the terminal is used. One that
// the mouse only moved over it isn't.
func usesMouse(b []byte) bool {
	for len(b) > 0 {
		n := replyLen(b)
		if n == 0 {
			return false
		}
		button := -1
		switch {
		case n > 3 && b[1] == '[' && b[2] == '<': // SGR: the button's number, then where
			button = 0
			for _, c := range b[3:n] {
				if !isDigit(c) {
					break
				}
				button = (button*10 + int(c-'0')) & 0xff
			}
		case n == 6 && b[1] == '[' && b[2] == 'M':
			button = int(b[3]) - 32
		}
		if button >= 0 && button&(32|3) != 32|3 { // 32: moved; 3: no button
			return true
		}
		b = b[n:]
	}
	return false
}

// replyLen is the length of the one reply b starts with, or 0 when it doesn't start with one.
func replyLen(b []byte) int {
	if len(b) < 2 || b[0] != esc {
		return 0
	}
	switch b[1] {
	case 'P':
		return stringLen(b, false)
	case ']':
		return stringLen(b, true)
	case '[':
		return csiReplyLen(b)
	}
	return 0
}

// stringLen is the length of a DCS or OSC string at the start of b: bytes other than ESC (and, for OSC, BEL), ended by
// ST, or by BEL when bel is true.
func stringLen(b []byte, bel bool) int {
	for i := 2; i < len(b); i++ {
		switch {
		case bel && b[i] == 0x07:
			return i + 1
		case b[i] == esc:
			if i+1 < len(b) && b[i+1] == '\\' {
				return i + 2
			}
			return 0
		}
	}
	return 0
}

// csiReplyLen is the length of a CSI reply at the start of b, which begins ESC [.
func csiReplyLen(b []byte) int {
	i := 2
	if i >= len(b) {
		return 0
	}
	switch b[i] {
	case 'I', 'O':
		return i + 1
	case 'M':
		if len(b) < i+4 {
			return 0
		}
		return i + 4
	}
	prefix := byte(0)
	if b[i] == '?' || b[i] == '>' || b[i] == '<' {
		prefix = b[i]
		i++
	}
	start := i
	for i < len(b) && (isDigit(b[i]) || b[i] == ';') {
		i++
	}
	params := b[start:i]
	if i >= len(b) {
		return 0
	}
	final := b[i]
	end := i + 1
	switch {
	case final == 'c': // device attributes: optional ? or >
		if prefix == '<' {
			return 0
		}
		return end
	case final == '$': // mode report: optional ?, then $y
		if prefix == '>' || prefix == '<' || end >= len(b) || b[end] != 'y' {
			return 0
		}
		return end + 1
	case final == 'u': // kitty keyboard flags: ? required
		if prefix != '?' {
			return 0
		}
		return end
	case final == 'R': // cursor position: optional ?, two numbers
		if prefix == '>' || prefix == '<' || !cursorPosition(params) {
			return 0
		}
		return end
	case final == 'n': // status report
		if prefix != 0 {
			return 0
		}
		return end
	case final == 't': // window report: at least one digit or ;
		if prefix != 0 || len(params) == 0 {
			return 0
		}
		return end
	case final == 'M' || final == 'm': // SGR mouse
		if prefix != '<' {
			return 0
		}
		return end
	}
	return 0
}

// cursorPosition says whether params is digits ; digits.
func cursorPosition(params []byte) bool {
	row, col, ok := cut(params)
	return ok && allDigits(row) && allDigits(col)
}

func cut(b []byte) (before, after []byte, ok bool) {
	for i, c := range b {
		if c == ';' {
			return b[:i], b[i+1:], true
		}
	}
	return b, nil, false
}

func allDigits(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if !isDigit(c) {
			return false
		}
	}
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
