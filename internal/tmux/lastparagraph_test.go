package tmux

import "testing"

func TestLastParagraph(t *testing.T) {
	const old = "⏺ NOTHING TO BUILD: old\n\n✻ Worked for 3s\n\n> look again\n\n"
	for name, c := range map[string][2]string{
		"one row":              {"⏺ Looked.\n\n  NOTHING TO BUILD: none\n\n✻ Worked for 3s\n\n> \n", "NOTHING TO BUILD: none"},
		"wrapped":              {"⏺ NOTHING TO BUILD: none\n  is ready\n\n✻ Worked for 3s\n", "NOTHING TO BUILD: none\nis ready"},
		"an older report":      {old + "⏺ All done\n\n✻ Worked for 9s\n", "All done"},
		"a message running":    {old + "⏺ Looking\n", ""},
		"the bullet on Linux":  {"● NOTHING TO BUILD: none\n\n✻ Worked for 3s\n", "NOTHING TO BUILD: none"},
		"one running on Linux": {old + "● Looking\n", ""},
		"a survey below":       {"● NOTHING TO BUILD: none\n\n✻ Worked for 3s\n\n● How is Claude doing this session? (optional)\n  1: Bad    2: Fine\n", "NOTHING TO BUILD: none"},
		"no finished line":     {"NOTHING TO BUILD: none\n", ""},
		"empty":                {"", ""},
	} {
		if got := LastParagraph(c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", name, got, c[1])
		}
	}
}
