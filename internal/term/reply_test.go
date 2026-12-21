package term

import "testing"

// A binary frame is the terminal's answer to tmux, for the pty, only when it is nothing but replies; anything else is
// keys for the pane.
func TestTerminalReply(t *testing.T) {
	replies := map[string]string{
		"device attributes":             "\x1b[?62;22c",
		"secondary device attributes":   "\x1b[>0;276;0c",
		"plain device attributes":       "\x1b[c",
		"mode report":                   "\x1b[?2026;2$y",
		"ansi mode report":              "\x1b[4;1$y",
		"kitty keyboard flags":          "\x1b[?0u",
		"cursor position":               "\x1b[12;40R",
		"private cursor position":       "\x1b[?12;40R",
		"status report":                 "\x1b[0n",
		"status report with no number":  "\x1b[n",
		"window report":                 "\x1b[8;30;100t",
		"focus in":                      "\x1b[I",
		"focus out":                     "\x1b[O",
		"dcs string":                    "\x1bP1+r544e=787465726d\x1b\\",
		"osc ended by bel":              "\x1b]11;rgb:0000/0000/0000\x07",
		"osc ended by st":               "\x1b]10;rgb:ffff/ffff/ffff\x1b\\",
		"sgr mouse press":               "\x1b[<0;10;5M",
		"sgr mouse release":             "\x1b[<0;10;5m",
		"x10 mouse":                     "\x1b[M !!",
		"x10 mouse with a newline byte": "\x1b[M\n!!",
		"several back to back":          "\x1b[I\x1b[?62c\x1b[1;1R\x1b]11;rgb:0/0/0\x07",
	}
	for name, s := range replies {
		if !isReply([]byte(s)) {
			t.Errorf("%s %q: want a reply", name, s)
		}
	}
	keys := map[string]string{
		"empty":                          "",
		"text":                           "hello",
		"a space":                        " ",
		"lone escape":                    "\x1b",
		"cursor up":                      "\x1b[A",
		"cursor up, ss3":                 "\x1bOA",
		"home":                           "\x1b[H",
		"page up":                        "\x1b[5~",
		"bracketed paste":                "\x1b[200~pasted\x1b[201~",
		"a reply then text":              "\x1b[I hello",
		"text then a reply":              "a\x1b[I",
		"a reply then a space":           "\x1b[?62c ",
		"a reply then a key":             "\x1b[O\x1b[A",
		"cursor position, one number":    "\x1b[12R",
		"cursor position, no numbers":    "\x1b[R",
		"window report with no number":   "\x1b[t",
		"kitty flags without ?":          "\x1b[0u",
		"dcs never ended":                "\x1bP1+r54",
		"osc never ended":                "\x1b]11;rgb",
		"osc with an escape inside":      "\x1b]11;\x1bx\x07",
		"x10 mouse, too short":           "\x1b[M !",
		"sgr mouse without its ending":   "\x1b[<0;10;5",
		"device attributes with letters": "\x1b[?6x2c",
	}
	for name, s := range keys {
		if isReply([]byte(s)) {
			t.Errorf("%s %q: want keys, not a reply", name, s)
		}
	}
}
