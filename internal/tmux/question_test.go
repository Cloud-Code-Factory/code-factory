package tmux

import (
	"context"
	"strings"
	"testing"
)

// under is the bottom of Claude Code's screen, width wide, as captured: the input box holding input, with the session's
// name in the rule above it, and a two-line status line.
func under(width int, input string) string {
	name := " code-factory-claude-adca ─"
	return strings.Repeat("─", width-len([]rune(name))) + name + "\n❯ " + input + "\n" + strings.Repeat("─", width) + "\n" +
		"  code-factory (term-adca)  code-factory/term-adca 📡 RC\n  ⏵⏵ auto mode on (shift+tab to cycle)                   \n"
}

const finished = "\n\n✻ Cooked for 22s · done 5:58 AM                                           \n\n"

func TestLastMessageAsks(t *testing.T) {
	box := under(79, "")
	long := strings.Repeat("  and more of a long message, which began above the top of the screen\n", 12)
	for name, c := range map[string]struct {
		screen string
		want   Asks
	}{
		"one line":            {"❯ fix it\n\n⏺ Fixed. Want me to open a pull request?" + finished + box, AsksYes},
		"the bullet on Linux": {"● Want me to open a pull request?" + finished + box, AsksYes},
		"no finished line":    {"⏺ Want me to open a pull request?\n\n" + box, AsksYes},
		// A real screen: the message is longer than the pane, and Claude Code suggests a reply in the box.
		"wrapped, its start off the screen": {"  merge. Tagging v0.6.0 comes after that.                                      \n\n" +
			"  Want me to make this test fix, push it to a new branch, open a pull request,\n" +
			"  and start a Release workflow dry run on that branch?" + finished + under(79, "yes, make the fix and open the PR"), AsksYes},
		"a long message": {long + "\n  Shall I go on?" + finished + box, AsksYes},
		"a narrow pane": {"  dry run.\n\n  Want me to push\n  it to a new\n  branch, and open\n  a pull request?\n\n" +
			"✻ Cogitated for 1m\n  23s · done 9:06 PM\n\n" + under(30, "yes, make the fix\n  and open the PR"), AsksYes},
		"after a list":                       {"⏺ Two ways:\n\n  1. Now\n  2. Later\n\n  Which one?" + finished + box, AsksYes},
		"the last list item":                 {"  1. Rename it, or\n     leave it as it is?" + finished + box, AsksYes},
		"a quote":                            {"⏺ It asks “Really?”" + finished + box, AsksYes},
		"a straight quote":                   {"⏺ It asks \"Really?\"" + finished + box, AsksYes},
		"a bracket":                          {"⏺ I left it (or should it go?)" + finished + box, AsksYes},
		"Markdown marks":                     {"⏺ **Shall I `merge it?`**" + finished + box, AsksYes},
		"a permission's words":               {"⏺ Do you want to proceed?" + finished + box, AsksYes},
		"your half-written answer":           {"⏺ Which one?" + finished + under(79, "the first, but not\n  the second"), AsksYes},
		"a call named first":                 {"⏺ parse() is unused. Shall I\n  remove it?" + finished + box, AsksYes},
		"a call named first, a bracket last": {"⏺ parse() is unused. Shall I\n  remove it (and its test?)" + finished + box, AsksYes},
		"a recap and a survey below": {"⏺ Which one?" + finished + "※ recap: Fixing the flag; next you pick a name.\n  (disable recaps in /config)\n\n" +
			"● How is Claude doing this session? (optional)\n  1: Bad    2: Fine   3: Good   0: Dismiss\n\n" + box, AsksYes},

		"a survey wrapped below": {"⏺ Which one?" + finished + "● How is Claude doing this\n  session? (optional)\n  1: Bad  2: Fine\n  3: Good  0: Dismiss\n\n" + box, AsksYes},
		"an older turn's shells": {"⏺ On it.\n\n✻ Worked for 3s · 1 shell still running\n\n❯ serve it\n\n⏺ Which port?\n\n" + box, AsksYes},

		"shells running, above a long answer": {"⏺ Which one?\n\n✻ Worked for 3s · done 11:15 AM · 2 shells\n  still running\n\n" +
			under(79, "the first"+strings.Repeat("\n  and more", 30)), AsksNo},
		"a monitor running":      {"⏺ Which one?\n\n✻ Baked for 0s · done 4:33 PM · 1 shell, 1 monitor still running\n\n" + box, AsksNo},
		"a statement":            {"⏺ Done." + finished + box, AsksNo},
		"a question earlier":     {"⏺ Why did it fail?\n\n  A limit. I raised it." + finished + box, AsksNo},
		"in the same paragraph":  {"⏺ Which one? Let me know." + finished + box, AsksNo},
		"a fresh session":        {" ▐▛███▜▌   Claude Code v2.1.0\n▝▜█████▛▘  Opus\n  ▘▘ ▝▝    What next?\n\n" + under(79, "Try \"how does x work?\""), AsksNo},
		"after /clear":           {"❯ /clear\n  ⎿  (no content)\n\n" + box, AsksNo},
		"what you sent":          {"⏺ Done." + finished + "❯ why is\n  that?\n\n" + box, AsksNo},
		"what you sent, timed":   {"⏺ Which one?" + finished + "❯ wait for 5m\n  ⎿  Interrupted by user\n\n" + box, AsksNo},
		"a call with brackets":   {"⏺ Bash(echo $(date) why?)\n\n" + box, AsksNo},
		"a call's open bracket":  {"⏺ Bash(grep '(why?')\n\n" + box, AsksNo},
		"what is in the box":     {"⏺ Done." + finished + under(79, "why is that?"), AsksNo},
		"a tool's output":        {"⏺ Bash(cat faq)\n  ⎿  Intro\n\n     Is it safe?" + finished + box, AsksNo},
		"its first line":         {"  Ran 1 shell command\n  ⎿  Is it safe?" + finished + box, AsksNo},
		"a tool call":            {"⏺ Bash(grep why?)\n\n" + box, AsksNo},
		"a command's output":     {"❯ /ask\n  ⎿  Is it safe?\n\n" + box, AsksNo},
		"a recap's question":     {"⏺ Done." + finished + "※ recap: Fixed it. Next: merge it?\n\n" + box, AsksNo},
		"a tip":                  {"⏺ Done." + finished + "  Tip: did you know?\n\n" + box, AsksNo},
		"a spinner with no time": {"⏺ Which one?\n\n✶ Beaming…\n\n" + box, AsksNo},
		"no bullet":              {"Which one?" + finished + box, AsksNo},

		"no input box":        {"⏺ Which one?" + finished + "> \n", AsksUnseen},
		"nothing above it":    {box, AsksUnseen},
		"only finished shown": {finished + box, AsksUnseen},
		"a list item cut off": {"     leave it as it is?" + finished + box, AsksUnseen},
		// A tool's output, or a list item's second paragraph.
		"an indented paragraph": {"     Intro\n\n     Is it safe?" + finished + box, AsksUnseen},
		"scrolled up":           {long + "\n  Shall I go on?\n\n" + box, AsksUnseen},
	} {
		if got := lastMessageAsks(c.screen); got != c.want {
			t.Errorf("%s: %v, want %v\n%s", name, got, c.want, c.screen)
		}
	}
}

// An idle screen shows a turn that ended by its finished line, until something is typed under it or Claude writes again.
func TestATurnThatEndedShowsItsFinishedLine(t *testing.T) {
	const done = "✻ Worked for 3s · done 11:15 AM\n\n"
	box := strings.Repeat("─", 40) + "\n❯ \n" + strings.Repeat("─", 40) + "\n  status"
	for screen, want := range map[string]bool{
		"⏺ Done.\n\n" + done + box:                                     true,
		"⏺ Done.\n\n" + done + "※ recap: Fixed it.\n\n" + box:          true,
		"⏺ Done.\n\n" + done + "❯ /code-factory:merge\n\n" + box:       false,
		"⏺ Done.\n\n" + done + "⏺ Reading the pull request.\n\n" + box: false,
		"❯ wait for 5m\n\n" + box:                                      false,
		"  Worked for 3s\n\n" + box:                                    false,
		"Welcome\n\n" + box:                                            false,
		done:                                                           false,
	} {
		if got := turnEnded(screen); got != want {
			t.Errorf("%v, want %v:\n%s", got, want, screen)
		}
	}
}

// A session on a plain-text question reads idle, so it still takes typed text; background shells mean it isn't waiting.
func TestASessionOnAPlainQuestionStillTakesText(t *testing.T) {
	draw := func(clause string) string {
		return "printf '%s\\n' '⏺ Want me to open a pull request?' '' '✻ Worked for 3s · done 11:15 AM" + clause + "' '' '────' '❯ yes' '────' '  status'; exec cat"
	}
	tm, panes := privateTmux(t, [2]string{"asks", draw("")}, [2]string{"shells", draw(" · 2 shells still running")})
	ctx := context.Background()
	waitFor(t, "the screens drawn", func() bool {
		a, _ := tm.Capture(ctx, panes["asks"], 0)
		b, _ := tm.Capture(ctx, panes["shells"], 0)
		return strings.Contains(a, "  status") && strings.Contains(b, "  status")
	})
	if got := tm.PaneTurn(ctx, panes["asks"]); got != (Turn{State: StateIdle, Asks: AsksYes, Ended: true}) {
		t.Errorf("on a question: %+v", got)
	}
	if got := tm.PaneTurn(ctx, panes["shells"]); got != (Turn{State: StateIdle, Asks: AsksNo, Running: true, Ended: true}) {
		t.Errorf("with shells running: %+v", got)
	}
	if err := tm.TypeLine(ctx, panes["asks"], "go ahead"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the line sent", func() bool {
		s, _ := tm.Capture(ctx, panes["asks"], 0)
		return strings.Count(s, "go ahead") == 2
	})
}
