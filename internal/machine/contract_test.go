package machine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testenv"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
	cfplugin "github.com/Cloud-Code-Factory/code-factory/plugin"
)

// The contract test (ADR 0010): the same cases against both adapters of the inner seam, the Mac's on a temp folder
// and a worker's through the test harness's fake ssh. It is what lets a step's behaviour be tested on the Mac only.

// rig is one machine to run the contract against: the machine, the repo it starts in, and the commit a worktree
// there must start from.
type rig struct {
	name    string
	machine Machine
	repo    config.Repo
	base    func(t *testing.T) string // the commit a new worktree starts from
	down    func(bool)                // makes the machine unreachable, or reachable again; nil: it never is
	reach   *workers.Reach
	tmux    *tmux.Tmux // the machine's tmux server, reached from here
	trips   func() int // how many round trips the machine has taken so far; nil: none are counted (the Mac)
	home    string     // the machine's home folder, as this test reaches it
	origin  string     // the repo its clone is of; "" on the Mac, whose checkout has no origin
	tools   string     // a folder on the worker's PATH, before its own tools; "" on the Mac
	// claude is the fake claude's folder (FAKE_CLAUDE_DIR), where its runs are recorded, and hooks the Mac's hook
	// listener's posts (each "<path> <Authorization>"); nil on a worker.
	claude string
	hooks  func() []string
	// breakWindows makes opening a window on the machine fail, or work again.
	breakWindows func(bool)
}

// fakeClaude is the harness's fake claude and its folder, which the test's environment names (FAKE_CLAUDE_DIR), with a
// forbidden variable set in that environment for a window to leave out, and no color terminal type or locale, as an app
// opened from Finder has none.
func fakeClaude(t *testing.T) (bin, dir string) {
	bin = filepath.Join(filepath.Dir(testharness.Binary(t)), "claude")
	dir = t.TempDir()
	t.Setenv("FAKE_CLAUDE_DIR", dir)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	for _, k := range []string{"COLORTERM", "LC_ALL", "LC_CTYPE", "LANG"} {
		t.Setenv(k, "")
	}
	return bin, dir
}

// breakableTmux is a tmux in a folder of its own that fails to open a window while the file broken is there.
func breakableTmux(t *testing.T) (dir, broken string) {
	dir = t.TempDir()
	broken = filepath.Join(dir, "broken")
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("no tmux")
	}
	script := "#!/bin/sh\nif [ -e '" + broken + "' ]; then for a in \"$@\"; do [ \"$a\" = respawn-pane ] && { echo 'tmux broken by the test' >&2; exit 1; }; done; fi\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir, broken
}

func breaker(broken string) func(bool) {
	return func(on bool) {
		if on {
			_ = os.WriteFile(broken, nil, 0o600)
		} else {
			_ = os.Remove(broken)
		}
	}
}

// tmuxSocket is a tmux server of the test's own, killed when it ends.
func tmuxSocket(t *testing.T) string {
	testenv.RequireTmux(t)
	sock := fmt.Sprintf("cf-machine-%d-%d", os.Getpid(), sockets.Add(1))
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	return sock
}

var sockets atomic.Int64

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func macRig(t *testing.T) rig {
	folder := testharness.GitRepo(t)
	own := filepath.Join(t.TempDir(), "code-factory")
	tmuxDir, broken := breakableTmux(t)
	sock := tmuxSocket(t)
	tm := &tmux.Tmux{Bin: filepath.Join(tmuxDir, "tmux"), Socket: sock}
	home := t.TempDir()
	claude, claudeDir := fakeClaude(t)
	var mu sync.Mutex
	var posts []string
	hooks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		posts = append(posts, r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
	}))
	t.Cleanup(hooks.Close)
	env := append(os.Environ(), "HOME="+home)
	return rig{name: "mac", repo: config.Repo{Name: "acme/widgets", Folder: folder}, tmux: &tmux.Tmux{Bin: "tmux", Socket: sock}, home: home,
		machine: Machines{Dir: own, Home: home, Tmux: tm, Env: env, Claude: claude, Self: testharness.Binary(t),
			PluginDir: t.TempDir(), HookBase: hooks.URL}.For(""),
		base:   func(t *testing.T) string { return git(t, folder, "rev-parse", "HEAD") },
		claude: claudeDir, breakWindows: breaker(broken),
		hooks: func() []string {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(posts)
		}}
}

// workerRig is the fake worker cf-test, whose gh clones acme/widgets from a source repo of its own and fails for
// any other repo, as gh does for one it can't find.
func workerRig(t *testing.T) rig {
	bin, home := testharness.FakeSSH(t)
	src := testharness.GitRepo(t)
	tools := t.TempDir()
	gh := `#!/bin/sh
[ "$1 $2" = "auth status" ] && exit 0
[ "$1 $2" = "repo clone" ] || { echo "fake gh: only repo clone and auth status" >&2; exit 1; }
case "$3" in
acme/widgets) git clone -q '` + src + `' "$4" ;;
*) echo "GraphQL: Could not resolve to a Repository with the name '$3'." >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(tools, "gh"), []byte(gh), 0o700); err != nil {
		t.Fatal(err)
	}
	// Ready: gh signed in, node at the plugin's engines.node, and the account's claude signed in with its setup done.
	node := "#!/bin/sh\n[ \"$1\" = --version ] && echo v" + cfplugin.NodeMinimum() + "\n"
	if err := os.WriteFile(filepath.Join(tools, "node"), []byte(node), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(testharness.Onboarded), 0o600); err != nil {
		t.Fatal(err)
	}
	_, claudeDir := fakeClaude(t)
	tmuxDir, broken := breakableTmux(t)
	path := strings.Join([]string{tmuxDir, tools, filepath.Dir(testharness.Binary(t))}, string(os.PathListSeparator))
	reach := &workers.Reach{}
	ssh := &workers.SSH{Bin: bin, Path: path, ControlDir: filepath.Join(t.TempDir(), "ctl")}
	down := filepath.Join(home, "..", "down")
	sock := tmuxSocket(t)
	self := testharness.Binary(t)
	return rig{name: "worker", reach: reach, home: home, origin: src, tools: tools, claude: claudeDir, breakWindows: breaker(broken),
		machine: Machines{SSH: ssh, Reach: reach, WorkerSocket: sock, PluginDir: t.TempDir(), Home: t.TempDir(),
			WorkerBin: func(string, string) (string, error) { return self, nil }}.For("cf-test"),
		tmux: &tmux.Tmux{Bin: "tmux", Socket: sock},
		trips: func() int {
			b, _ := os.ReadFile(filepath.Join(home, "..", "ssh.log"))
			return strings.Count(string(b), "/bin/sh -c 'PATH=") // each command over ssh starts so (workers.SSH.Cmd)
		},
		repo: config.Repo{Name: "acme/widgets", Folder: testharness.GitRepo(t)},
		base: func(t *testing.T) string { return git(t, src, "rev-parse", "HEAD") },
		down: func(on bool) {
			if on {
				_ = os.WriteFile(down, nil, 0o600)
			} else {
				_ = os.Remove(down)
			}
		}}
}

// Each case runs on both machines. The worker's fake ssh reads its home from the environment, so none in parallel.
func contract(t *testing.T, test func(t *testing.T, r rig)) {
	for _, mk := range []func(*testing.T) rig{macRig, workerRig} {
		r := mk(t)
		t.Run(r.name, func(t *testing.T) { test(t, r) })
	}
}

// A script's output, exit status and input come through, and a failing script is a failure, not a machine that
// can't be reached.
func TestContractAScriptsOutputStatusAndInputComeThrough(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		out, err := r.machine.a.run(ctx, `cat; echo out`, strings.NewReader("in\n"))
		if err != nil || string(out) != "in\nout\n" {
			t.Errorf("run: %q %v", out, err)
		}
		out, err = r.machine.a.run(ctx, `echo partial; echo why >&2; exit 3`, nil)
		if err == nil || !strings.Contains(err.Error(), "exit status 3") || !strings.Contains(err.Error(), "why") {
			t.Errorf("a failing script: %v", err)
		}
		if errors.Is(err, ErrUnreachable) {
			t.Errorf("a failing script read as a machine that can't be reached: %v", err)
		}
		if string(out) != "partial\n" {
			t.Errorf("a failing script's output: %q", out)
		}
	})
}

// A machine that can't be reached is told apart from a failing script, and noted as not answering; once it answers
// again, that is noted too.
func TestContractAMachineThatCantBeReached(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		if r.down == nil {
			return // the Mac is always reached
		}
		ctx := context.Background()
		r.down(true)
		_, err := r.machine.a.run(ctx, `true`, nil)
		if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "can't be reached") {
			t.Errorf("a machine that can't be reached: %v", err)
		}
		if _, _, down := r.reach.Down("cf-test"); !down {
			t.Error("not noted as not answering")
		}
		r.down(false)
		if _, err := r.machine.a.run(ctx, `true`, nil); err != nil {
			t.Fatal(err)
		}
		if _, _, down := r.reach.Down("cf-test"); down {
			t.Error("still noted as not answering once it answered")
		}
	})
}

// A machine's folders are absolute.
func TestContractFoldersAreAbsolute(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		f, err := r.machine.a.folders(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsAbs(f.Own) {
			t.Errorf("code-factory's own folder %q isn't absolute", f.Own)
		}
	})
}

// After the repo's preparation, the checkout is absolute and the base commit resolves there; a worktree is made from
// it on the branch code-factory/<name>, its name taking -2 when the first is taken.
func TestContractAWorktreeStartsFromTheMachinesBase(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		ctx := context.Background()
		start, err := r.machine.Begin(ctx, What{Repo: r.repo})
		if err != nil {
			t.Fatal(err)
		}
		checkout, err := start.Checkout(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsAbs(checkout) {
			t.Errorf("the checkout %q isn't absolute", checkout)
		}
		want := r.base(t)
		w, err := start.Worktree(ctx, "widgets-3")
		if err != nil {
			t.Fatal(err)
		}
		if w.Base != want {
			t.Errorf("base %s, want %s", w.Base, want)
		}
		git(t, checkout, "cat-file", "-e", w.Base+"^{commit}")
		if w.Path != filepath.Join(checkout, ".claude", "worktrees", "widgets-3") || w.Name != "widgets-3" || w.Branch != "code-factory/widgets-3" {
			t.Errorf("worktree %+v in %s", w, checkout)
		}
		if br := git(t, w.Path, "branch", "--show-current"); br != w.Branch {
			t.Errorf("the worktree is on %q, want %s", br, w.Branch)
		}
		if head := git(t, w.Path, "rev-parse", "HEAD"); head != want {
			t.Errorf("the worktree starts at %s, want %s", head, want)
		}
		again, err := start.Worktree(ctx, "widgets-3")
		if err != nil {
			t.Fatal(err)
		}
		if again.Name != "widgets-3-2" || again.Branch != "code-factory/widgets-3-2" || again.Path != filepath.Join(checkout, ".claude", "worktrees", "widgets-3-2") {
			t.Errorf("a second worktree of the same name: %+v", again)
		}
	})
}

// A first clone that fails is a CloneFailed naming the machine, with the last of what gh and git said.
func TestAFailedFirstCloneSaysWhatGhSaid(t *testing.T) {
	r := workerRig(t)
	ctx := context.Background()
	start, err := r.machine.Begin(ctx, What{Repo: config.Repo{Name: "acme/gadgets"}})
	if err != nil {
		t.Fatal(err)
	}
	for what, call := range map[string]func() error{
		"worktree": func() error { _, err := start.Worktree(ctx, "gadgets-1"); return err },
		"checkout": func() error { _, err := start.Checkout(ctx); return err },
	} {
		err := call()
		var cf CloneFailed
		if !errors.As(err, &cf) {
			t.Fatalf("%s: %v", what, err)
		}
		if want := "the clone on cf-test failed: GraphQL: Could not resolve to a Repository with the name 'acme/gadgets'."; cf.Error() != want {
			t.Errorf("%s: %q, want %q", what, cf.Error(), want)
		}
	}
}

// A bounded read returns the part of a file asked for, from an offset or from its end, with the file's size; a file
// that isn't there is an empty answer of size -1, not an error. A path that isn't absolute is in the machine's home,
// and a * in its last element reads every file that matches. On a worker it is one round trip.
func TestContractABoundedReadReturnsThePartAskedFor(t *testing.T) {
	contract(t, func(t *testing.T, r rig) {
		write := func(rel, data string) {
			p := filepath.Join(r.home, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write("notes/a.txt", "0123456789")
		write("notes/a/subagents/agent-1.jsonl", "{}\n")
		write("notes/a/subagents/agent-2.jsonl", "{}\n{}\n")
		write("notes/a/subagents/other.txt", "x")
		abs := filepath.Join(r.home, "notes", "a.txt")
		before := 0
		if r.trips != nil {
			before = r.trips()
		}
		read, err := r.machine.a.read(context.Background(), []part{
			{path: "notes/a.txt", off: 2, max: 3},
			{path: "notes/a.txt", off: -4, max: 100},
			{path: "notes/a.txt", off: -100, max: 3},
			{path: "notes/a.txt", off: 8, max: 10},
			{path: "notes/a.txt", off: 20, max: 10},
			{path: abs, off: 0, max: 1},
			{path: "notes/none.txt", off: 0, max: 10},
			{path: "notes/a/subagents/*.jsonl"},
			{path: "notes/none/*.jsonl"},
		})
		if err != nil {
			t.Fatal(err)
		}
		want := []got{
			{path: "notes/a.txt", size: 10, data: []byte("234")},
			{path: "notes/a.txt", size: 10, data: []byte("6789")},
			{path: "notes/a.txt", size: 10, data: []byte("012")},
			{path: "notes/a.txt", size: 10, data: []byte("89")},
			{path: "notes/a.txt", size: 10},
			{path: abs, size: 10, data: []byte("0")},
			{path: "notes/none.txt", size: -1},
			{path: "notes/a/subagents/agent-1.jsonl", size: 3},
			{path: "notes/a/subagents/agent-2.jsonl", size: 6},
		}
		show := func(gs []got) string {
			var b strings.Builder
			for _, g := range gs {
				fmt.Fprintf(&b, "%s %d %q; ", g.path, g.size, g.data)
			}
			return b.String()
		}
		if show(read) != show(want) {
			t.Errorf("read:\n got %s\nwant %s", show(read), show(want))
		}
		if r.trips != nil {
			if n := r.trips() - before; n != 1 {
				t.Errorf("a read took %d round trips", n)
			}
		}
	})
}
