package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Cloud-Code-Factory/code-factory/internal/refusals"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
)

type blankTerminal struct {
	ID      string `json:"id"`
	Repo    string `json:"repo"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Created string `json:"created"`
}

type terminalsState struct {
	Repos []struct {
		Name      string      `json:"name"`
		Queue     []queueItem `json:"queue"`
		SlotsHeld int         `json:"slotsHeld"`
	} `json:"repos"`
	Jobs           []job           `json:"jobs"`
	Terminals      []blankTerminal `json:"terminals"`
	UnknownWindows []struct {
		Name string `json:"name"`
	} `json:"unknownWindows"`
}

func openBlank(t *testing.T, s *testharness.Server, repo, kind string) blankTerminal {
	t.Helper()
	code, b := s.Post("/api/terminal", `{"repo":"`+repo+`","kind":"`+kind+`"}`)
	if code != http.StatusOK {
		t.Fatalf("open %s terminal: %d %s", kind, code, b)
	}
	var out struct {
		Terminal blankTerminal `json:"terminal"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out.Terminal
}

func terminalsNow(t *testing.T, s *testharness.Server) terminalsState {
	t.Helper()
	var st terminalsState
	s.GetJSON("/api/state", &st)
	return st
}

// awaitTmuxRead gives the server the time to read tmux in the background again, for a state that mustn't change with it.
func awaitTmuxRead() { time.Sleep(4 * testharness.ScreenCheck) }

// paneDir is the current folder of the pane in the window named name.
func paneDir(t *testing.T, s *testharness.Server, name string) string {
	t.Helper()
	w, ok := jobWindow(t, s, name)
	if !ok {
		t.Fatalf("no window %s", name)
	}
	out, err := s.Tmux.Run(context.Background(), "display-message", "-p", "-t", w.Pane, "#{pane_current_path}")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := filepath.EvalSymlinks(strings.TrimSpace(out))
	return d
}

// A blank shell opens in a tmux window of its own in the repo's checkout, and is listed apart from the jobs. It is
// no job: nothing in GitHub changes, no worktree or branch is made, no slot is held, and its window isn't unknown.
func TestBlankShellOpensInTheReposFolder(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	branches := func() string {
		out, err := exec.Command("git", "-C", folder, "branch", "--list").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := branches()
	bt := openBlank(t, s, "acme/widgets", "shell")
	if bt.ID == "" || bt.Repo != "acme/widgets" || bt.Kind != "shell" || bt.Name == "" || bt.Created == "" {
		t.Fatalf("terminal: %+v", bt)
	}
	s.WaitFor("the shell to settle in the folder", func() bool { return paneDir(t, s, bt.Name) == folder })

	st := terminalsNow(t, s)
	if len(st.Terminals) != 1 || st.Terminals[0].ID != bt.ID {
		t.Errorf("terminals: %+v", st.Terminals)
	}
	if len(st.Jobs) != 0 {
		t.Errorf("a blank terminal is listed as a job: %+v", st.Jobs)
	}
	if len(st.UnknownWindows) != 0 {
		t.Errorf("unknown windows: %+v", st.UnknownWindows)
	}
	if st.Repos[0].SlotsHeld != 0 || len(st.Repos[0].Queue) != 1 {
		t.Errorf("the repo's slots or queue changed: %+v", st.Repos[0])
	}
	if w := ghWrites(s); len(w) != 0 {
		t.Errorf("gh writes: %q", w)
	}
	if _, err := os.Stat(filepath.Join(folder, ".claude", "worktrees")); !os.IsNotExist(err) {
		t.Errorf("a worktree was made: %v", err)
	}
	if after := branches(); after != before {
		t.Errorf("branches changed: %q to %q", before, after)
	}

	// Several per repo.
	other := openBlank(t, s, "acme/widgets", "shell")
	if other.ID == bt.ID {
		t.Errorf("same id twice: %s", bt.ID)
	}
	if n := len(terminalsNow(t, s).Terminals); n != 2 {
		t.Errorf("%d terminals, want 2", n)
	}
}

// A blank Claude runs the claude binary with no prompt, Remote Control on under its window name, in a worktree of its own, on the repo's account and without
// the forbidden variables or job hooks.
func TestBlankClaudeRunsClaudeWithNoPromptOnTheReposAccount(t *testing.T) {
	testharness.Parallel(t)
	work := t.TempDir()
	folder := testharness.GitRepo(t)
	s, _ := widgets(t, testharness.Options{
		Accounts: []testharness.Account{{Name: "work", ConfigDir: work}},
		Repos:    []testharness.Repo{{Name: "acme/widgets", Folder: folder, Account: "work"}},
	})
	bt := openBlank(t, s, "acme/widgets", "claude")
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	run := s.ClaudeRuns()[0]
	if want := []string{"-n", bt.Name, "--remote-control", bt.Name, "--model", "opus",
		"--append-system-prompt", sessions.BuiltInInstructions}; !slices.Equal(run.Args, want) {
		t.Errorf("claude's arguments: %q, want %q", run.Args, want)
	}
	if d, _ := filepath.EvalSymlinks(run.Dir); d != termWorktree(folder, bt) {
		t.Errorf("claude ran in %s, want %s", run.Dir, termWorktree(folder, bt))
	}
	if run.Env["CLAUDE_CONFIG_DIR"] != work {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want %q", run.Env["CLAUDE_CONFIG_DIR"], work)
	}
	for k := range testharness.Forbidden {
		if _, ok := run.Env[k]; ok && k != "CLAUDE_CONFIG_DIR" {
			t.Errorf("claude saw %s", k)
		}
	}
	if len(s.AuthChecks()) != 0 {
		t.Errorf("a sign-in check ran: %+v", s.AuthChecks())
	}
	if w := ghWrites(s); len(w) != 0 {
		t.Errorf("gh writes: %q", w)
	}
}

// Close kills the terminal's window and takes it off the list; a terminal whose process exited drops off by itself.
func TestBlankTerminalsCloseAndDropOffWhenTheyExit(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	a := openBlank(t, s, "acme/widgets", "shell")
	b := openBlank(t, s, "acme/widgets", "claude")
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })

	if code, body := s.Post("/api/terminal/close", `{"id":"`+a.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, body)
	}
	if _, ok := jobWindow(t, s, a.Name); ok {
		t.Error("the closed terminal's window is still there")
	}
	st := terminalsNow(t, s)
	if len(st.Terminals) != 1 || st.Terminals[0].ID != b.ID {
		t.Errorf("terminals after Close: %+v", st.Terminals)
	}
	if code, body := s.Post("/api/terminal/close", `{"id":"`+a.ID+`"}`); code != http.StatusNotFound {
		t.Errorf("closing it again: %d %s", code, body)
	}

	s.TypeInto(b.Name, "!exit")
	s.WaitFor("the exited terminal to drop off", func() bool { return len(terminalsNow(t, s).Terminals) == 0 })
	if st := terminalsNow(t, s); len(st.UnknownWindows) != 0 {
		t.Errorf("its window is left as an unknown one: %+v", st.UnknownWindows)
	}
}

// After a restart, a blank terminal still running is listed again, and its window isn't an unknown one.
func TestBlankTerminalsOutliveARestart(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "shell")
	s.Restart()
	st := terminalsNow(t, s)
	if len(st.Terminals) != 1 || st.Terminals[0].ID != bt.ID {
		t.Errorf("terminals after restart: %+v", st.Terminals)
	}
	if len(st.UnknownWindows) != 0 {
		t.Errorf("unknown windows after restart: %+v", st.UnknownWindows)
	}
	if w, ok := jobWindow(t, s, bt.Name); !ok || w.Dead {
		t.Errorf("its window after restart: %+v %v", w, ok)
	}
}

// A repo whose folder is missing, an unknown repo, or a kind that isn't shell or claude is refused, and nothing opens.
func TestBlankTerminalRefusals(t *testing.T) {
	testharness.Parallel(t)
	missing := "/nonexistent/acme/widgets" // a fixed folder: the console's tests show the refusal naming it
	s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: missing}}})
	for body, want := range map[string]int{
		`{"repo":"acme/widgets","kind":"shell"}`:  http.StatusConflict,
		`{"repo":"acme/widgets","kind":"claude"}`: http.StatusConflict,
		`{"repo":"acme/nope","kind":"shell"}`:     http.StatusNotFound,
		`{"repo":"acme/widgets","kind":"vim"}`:    http.StatusBadRequest,
	} {
		code, b := s.Post("/api/terminal", body)
		if code != want {
			t.Errorf("%s: %d %s, want %d", body, code, b, want)
		}
		if code == http.StatusConflict && !strings.Contains(string(b), missing) {
			t.Errorf("%s: the refusal doesn't name the folder: %s", body, b)
		}
		if body == `{"repo":"acme/widgets","kind":"shell"}` {
			refusals.Check(t, "terminalFolderMissing", code, b)
		}
	}
	ws, _ := s.Tmux.Windows(context.Background(), "code-factory")
	if slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.Name != "home" }) {
		t.Errorf("windows: %+v", ws)
	}
	if len(terminalsNow(t, s).Terminals) != 0 || len(s.ClaudeRuns()) != 0 {
		t.Error("something opened")
	}
}

// The browser terminal attaches to a blank terminal's window (GET /api/term?terminal=<id>).
func TestBrowserTerminalOnABlankTerminal(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "claude")
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?cols=100&rows=30&terminal="
	dial := func(id string) (*websocket.Conn, *http.Response, error) {
		h := http.Header{"Origin": {s.URL}}
		return websocket.Dial(ctx, url+id, &websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	}
	c, _, err := dial(bt.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if err := c.Write(ctx, websocket.MessageBinary, []byte("hello-blank\r")); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "got: hello-blank") {
		_, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("reading: %v (got %q)", err, seen.String())
		}
		seen.Write(data)
	}
	if code, status := closedWith(t, s, "terminal=nope"); code != 4000 {
		t.Errorf("no such terminal: closed with %d, refused with %d; want 4000", code, status)
	}
}

// A blank shell whose command exits, with a zero or a non-zero code, takes its window with it: the browser terminal
// on it closes as ended (CloseEnded, 4000), and the server's state stops listing it, as after Close.
func TestBlankTerminalClosesWhenItsCommandExits(t *testing.T) {
	testharness.Parallel(t)
	for _, exit := range []string{"exit", "exit 3"} {
		t.Run(exit, func(t *testing.T) {
			s, _ := widgets(t, testharness.Options{})
			bt := openBlank(t, s, "acme/widgets", "shell")
			keep := openBlank(t, s, "acme/widgets", "shell")
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?cols=100&rows=30&terminal=" + bt.ID
			c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}},
				Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseNow()
			if err := c.Write(ctx, websocket.MessageBinary, []byte(exit+"\r")); err != nil {
				t.Fatal(err)
			}
			for {
				_, _, err := c.Read(ctx)
				if err == nil {
					continue
				}
				if code := websocket.CloseStatus(err); code != 4000 {
					t.Fatalf("the terminal closed with %v (%v), want 4000", code, err)
				}
				break
			}
			if _, ok := jobWindow(t, s, bt.Name); ok {
				t.Error("its window is still there")
			}
			st := terminalsNow(t, s)
			if len(st.Terminals) != 1 || st.Terminals[0].ID != keep.ID {
				t.Errorf("terminals: %+v", st.Terminals)
			}
			if len(st.UnknownWindows) != 0 {
				t.Errorf("unknown windows: %+v", st.UnknownWindows)
			}
		})
	}
}

// A blank terminal's record owns its window only while the window's id matches and the window carries the terminal's
// id in its @code-factory-terminal option: once the tmux server that held it exits, a later one can give the id to
// another window (a job's, which has no such option). Such a record is stale: the state drops it, the browser terminal
// won't attach to it, and Close takes it off the list without killing the window that now has the id.
func TestBlankTerminalWhoseWindowIdNowNamesAnotherWindow(t *testing.T) {
	testharness.Parallel(t)
	for _, step := range []string{"state", "attach", "close"} {
		t.Run(step, func(t *testing.T) {
			s, _ := widgets(t, testharness.Options{})
			bt := openBlank(t, s, "acme/widgets", "shell")
			w, ok := jobWindow(t, s, bt.Name)
			if !ok {
				t.Fatal("no window for the terminal")
			}
			// The id now belongs to another window, as when a new tmux server reuses it: a job's, without the
			// terminal's option and with its own name.
			if _, err := s.Tmux.Run(context.Background(), "set-option", "-w", "-u", "-t", w.ID, tmux.TerminalOption, ";",
				"rename-window", "-t", w.ID, "someone-elses"); err != nil {
				t.Fatal(err)
			}
			switch step {
			case "state":
				s.WaitFor("the stale record to go, and the window that has the id now to be listed as unknown", func() bool {
					st := terminalsNow(t, s)
					return len(st.Terminals) == 0 && len(st.UnknownWindows) == 1 && st.UnknownWindows[0].Name == "someone-elses"
				})
			case "attach":
				if code, status := closedWith(t, s, "terminal="+bt.ID); code != 4000 {
					t.Errorf("attaching to the stale record: closed with %d, refused with %d; want 4000", code, status)
				}
			case "close":
				if code, body := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
					t.Fatalf("close: %d %s", code, body)
				}
				if st := terminalsNow(t, s); len(st.Terminals) != 0 {
					t.Errorf("the record is still listed: %+v", st.Terminals)
				}
			}
			if got, ok := jobWindow(t, s, "someone-elses"); !ok || got.ID != w.ID {
				t.Errorf("the window that has the id now was killed: %+v %v", got, ok)
			}
		})
	}
}

// A blank terminal's window renamed by hand (prefix + ",", rename-window, allow-rename) is still its own: the option
// that marks it doesn't change with the name. It stays listed (not as an unknown window), the browser terminal
// attaches to it, and Close kills it.
func TestRenamedBlankTerminalWindowIsStillItsOwn(t *testing.T) {
	testharness.Parallel(t)
	for _, step := range []string{"state", "attach", "close"} {
		t.Run(step, func(t *testing.T) {
			s, _ := widgets(t, testharness.Options{})
			bt := openBlank(t, s, "acme/widgets", "shell")
			w, ok := jobWindow(t, s, bt.Name)
			if !ok {
				t.Fatal("no window for the terminal")
			}
			if _, err := s.Tmux.Run(context.Background(), "rename-window", "-t", w.ID, "renamed by hand"); err != nil {
				t.Fatal(err)
			}
			switch step {
			case "state":
				awaitTmuxRead()
				st := terminalsNow(t, s)
				if len(st.Terminals) != 1 || st.Terminals[0].ID != bt.ID {
					t.Errorf("terminals: %+v", st.Terminals)
				}
				if len(st.UnknownWindows) != 0 {
					t.Errorf("unknown windows: %+v", st.UnknownWindows)
				}
			case "attach":
				if code := dialBlank(t, s, bt.ID); code != http.StatusSwitchingProtocols {
					t.Errorf("attaching to the renamed terminal: %d", code)
				}
			case "close":
				if code, body := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
					t.Fatalf("close: %d %s", code, body)
				}
				if _, ok := jobWindow(t, s, "renamed by hand"); ok {
					t.Error("its window is still there")
				}
				if st := terminalsNow(t, s); len(st.Terminals) != 0 || len(st.UnknownWindows) != 0 {
					t.Errorf("after Close: %+v %+v", st.Terminals, st.UnknownWindows)
				}
			}
		})
	}
}

// A blank terminal's window opened before code-factory marked them (no @code-factory-terminal option) is still its
// own while its name is the terminal's; renamed, it can't be told from another window, and the record drops.
func TestBlankTerminalWindowWithoutTheOption(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "shell")
	w, ok := jobWindow(t, s, bt.Name)
	if !ok {
		t.Fatal("no window for the terminal")
	}
	if _, err := s.Tmux.Run(context.Background(), "set-option", "-w", "-u", "-t", w.ID, tmux.TerminalOption); err != nil {
		t.Fatal(err)
	}
	awaitTmuxRead()
	if st := terminalsNow(t, s); len(st.Terminals) != 1 || len(st.UnknownWindows) != 0 {
		t.Errorf("by its name: %+v %+v", st.Terminals, st.UnknownWindows)
	}
	if _, err := s.Tmux.Run(context.Background(), "rename-window", "-t", w.ID, "renamed"); err != nil {
		t.Fatal(err)
	}
	s.WaitFor("the renamed one to come off the list", func() bool { return len(terminalsNow(t, s).Terminals) == 0 })
}

// An unmarked window with a triage terminal's id and name may be a later terminal's of the same name: Close takes the
// terminal off the list and leaves the window alone.
func TestATriageTerminalsWindowWithoutTheOptionIsLeftAlone(t *testing.T) {
	testharness.Parallel(t)
	s, _ := widgets(t, testharness.Options{})
	tt := startTriage(t, s, "9")
	w, ok := jobWindow(t, s, tt.Name)
	if !ok {
		t.Fatal("no window for the terminal")
	}
	if _, err := s.Tmux.Run(context.Background(), "set-option", "-w", "-u", "-t", w.ID, tmux.TerminalOption); err != nil {
		t.Fatal(err)
	}
	// 404: a state read in between already took it off the list.
	if code, b := s.Post("/api/terminal/close", `{"id":"`+tt.ID+`"}`); code != http.StatusOK && code != http.StatusNotFound {
		t.Fatalf("close: %d %s", code, b)
	}
	s.WaitFor("no terminal, and its window unowned", func() bool {
		st := terminalsNow(t, s)
		return len(st.Terminals) == 0 && len(st.UnknownWindows) == 1
	})
	if got, ok := jobWindow(t, s, tt.Name); !ok || got.ID != w.ID {
		t.Errorf("the unmarked window was killed: %+v", got)
	}
}

// dialBlank opens the browser terminal on blank terminal id and gives the HTTP status of the upgrade.
func dialBlank(t *testing.T, s *testharness.Server, id string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/api/term?cols=100&rows=30&terminal=" + id
	c, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {s.URL}},
		Subprotocols: []string{"code-factory.v1", "token." + s.Token}})
	if err == nil {
		c.CloseNow()
	}
	if resp == nil {
		t.Fatalf("dialing: %v", err)
	}
	return resp.StatusCode
}

// termWorktree is where blank Claude terminal bt's worktree is: <repo>/.claude/worktrees/term-<id4>.
func termWorktree(folder string, bt blankTerminal) string {
	return filepath.Join(folder, ".claude", "worktrees", "term-"+bt.ID[:4])
}

// git runs git in dir and gives its trimmed output; "" and false when it fails.
func git(t *testing.T, dir string, args ...string) (string, bool) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err == nil
}

// A blank Claude opens in a worktree of its own, <repo>/.claude/worktrees/term-<id4>, on the branch
// code-factory/term-<id4>, which starts at the checkout's HEAD in a repo with no origin. Two in one repo get different ones.
func TestBlankClaudeOpensInAWorktreeOfItsOwn(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	git(t, folder, "commit", "-q", "--allow-empty", "-m", "second")
	git(t, folder, "checkout", "-q", "-b", "feature")
	git(t, folder, "commit", "-q", "--allow-empty", "-m", "on feature")
	head, _ := git(t, folder, "rev-parse", "HEAD")

	a := openBlank(t, s, "acme/widgets", "claude")
	b := openBlank(t, s, "acme/widgets", "claude")
	s.WaitFor("both to start", func() bool { return len(s.ClaudeRuns()) == 2 })
	dirs := map[string]bool{}
	for _, r := range s.ClaudeRuns() {
		d, _ := filepath.EvalSymlinks(r.Dir)
		dirs[d] = true
	}
	for _, bt := range []blankTerminal{a, b} {
		wt := termWorktree(folder, bt)
		if !dirs[wt] {
			t.Errorf("no claude ran in %s: %v", wt, dirs)
		}
		if br, _ := git(t, wt, "branch", "--show-current"); br != "code-factory/term-"+bt.ID[:4] {
			t.Errorf("%s is on %q", wt, br)
		}
		if tip, _ := git(t, wt, "rev-parse", "HEAD"); tip != head {
			t.Errorf("%s starts at %s, want the checkout's HEAD %s", wt, tip, head)
		}
	}
	if termWorktree(folder, a) == termWorktree(folder, b) {
		t.Errorf("both in %s", termWorktree(folder, a))
	}
	if cur, _ := git(t, folder, "branch", "--show-current"); cur != "feature" {
		t.Errorf("the checkout's branch is now %q", cur)
	}
}

// When a blank Claude ends, by Close or because claude exits, its worktree and branch go when nothing in it is
// unsaved, its own branch is still checked out and that branch has no commits of its own; otherwise both are kept.
func TestBlankClaudesWorktreeOnClose(t *testing.T) {
	testharness.Parallel(t)
	cases := map[string]struct {
		change func(t *testing.T, wt string)
		kept   bool
	}{
		"clean":          {func(*testing.T, string) {}, false},
		"unsaved change": {func(t *testing.T, wt string) { writeFile(t, wt, "new.txt", "x\n") }, true},
		"own commit": {func(t *testing.T, wt string) {
			if _, ok := git(t, wt, "commit", "-q", "--allow-empty", "-m", "mine"); !ok {
				t.Fatal("commit")
			}
		}, true},
		"other branch": {func(t *testing.T, wt string) {
			if _, ok := git(t, wt, "checkout", "-q", "-b", "elsewhere"); !ok {
				t.Fatal("checkout")
			}
		}, true},
	}
	for _, end := range []string{"close", "exit"} {
		for name, c := range cases {
			t.Run(end+"/"+name, func(t *testing.T) {
				s, folder := widgets(t, testharness.Options{})
				bt := openBlank(t, s, "acme/widgets", "claude")
				s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
				wt, branch := termWorktree(folder, bt), "code-factory/term-"+bt.ID[:4]
				c.change(t, wt)
				switch end {
				case "close":
					if code, body := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
						t.Fatalf("close: %d %s", code, body)
					}
				case "exit":
					s.TypeInto(bt.Name, "!exit")
					s.WaitFor("it to drop off", func() bool { return len(terminalsNow(t, s).Terminals) == 0 })
					s.WaitFor("its worktree to be seen to", func() bool { // it stays on the state file until then
						b, err := os.ReadFile(filepath.Join(s.Dir, "state.json"))
						return err == nil && !strings.Contains(string(b), bt.ID)
					})
				}
				_, statErr := os.Stat(wt)
				_, hasBranch := git(t, folder, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
				if c.kept && (statErr != nil || !hasBranch) {
					t.Errorf("not kept: worktree %v, branch %v", statErr, hasBranch)
				}
				if !c.kept && (!os.IsNotExist(statErr) || hasBranch) {
					t.Errorf("not removed: worktree %v, branch %v", statErr, hasBranch)
				}
				if len(terminalsNow(t, s).Terminals) != 0 {
					t.Error("still listed")
				}
			})
		}
	}
}

// A blank Claude's record from before terminals had worktrees (no worktree, branch or base) still loads, lists and
// closes, and closing it touches no worktree.
func TestBlankClaudeRecordFromBeforeWorktrees(t *testing.T) {
	testharness.Parallel(t)
	s, folder := widgets(t, testharness.Options{})
	bt := openBlank(t, s, "acme/widgets", "claude")
	s.WaitFor("claude to start", func() bool { return len(s.ClaudeRuns()) == 1 })
	s.Kill()
	path := filepath.Join(s.Dir, "state.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	for _, x := range st["terminals"].([]any) {
		for _, k := range []string{"worktree", "branch", "base"} {
			if _, ok := x.(map[string]any)[k]; !ok {
				t.Fatalf("the record has no %s: %v", k, x)
			}
			delete(x.(map[string]any), k)
		}
	}
	b, _ = json.Marshal(st)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Restart()
	if ts := terminalsNow(t, s).Terminals; len(ts) != 1 || ts[0].ID != bt.ID {
		t.Fatalf("terminals: %+v", ts)
	}
	if code, body := s.Post("/api/terminal/close", `{"id":"`+bt.ID+`"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, body)
	}
	if _, err := os.Stat(termWorktree(folder, bt)); err != nil {
		t.Errorf("its worktree was touched: %v", err)
	}
}

// A blank Claude whose worktree can't be made (the folder isn't a git checkout) is refused with why: no window, no
// record, no claude.
func TestBlankClaudeWithoutAWorktreeIsRefused(t *testing.T) {
	testharness.Parallel(t)
	plain := t.TempDir()
	s, _ := widgets(t, testharness.Options{Repos: []testharness.Repo{{Name: "acme/widgets", Folder: plain}}})
	code, b := s.Post("/api/terminal", `{"repo":"acme/widgets","kind":"claude"}`)
	if code != http.StatusConflict || !strings.Contains(string(b), "worktree") {
		t.Errorf("open: %d %s", code, b)
	}
	ws, _ := s.Tmux.Windows(context.Background(), "code-factory")
	if slices.ContainsFunc(ws, func(w tmux.Window) bool { return w.Name != "home" }) {
		t.Errorf("windows: %+v", ws)
	}
	if len(terminalsNow(t, s).Terminals) != 0 || len(s.ClaudeRuns()) != 0 {
		t.Error("something opened")
	}
	// A shell still opens there.
	openBlank(t, s, "acme/widgets", "shell")
}
