package machine

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/testharness"
)

// gitHub is a github.com of the test's own, which the Mac's git reaches over HTTPS through a proxy its global git config
// names: it serves acme/widgets to anyone signed in, as gh's credential helper signs in.
type gitHub struct {
	repo      string // acme/widgets' bare repo there
	gitconfig string // the Mac's global git config
	broken    string // while this file is there, gh repo clone fails halfway
	calls     string // each gh repo clone, a line
}

// ownCloneMac is the Mac's rig with a repo that has no folder in the config, and the gitHub it is on. The global git
// config sends GitHub's HTTPS addresses over SSH, as many people's does, and there is no SSH here.
func ownCloneMac(t *testing.T) (rig, gitHub) {
	t.Helper()
	r := macRig(t)
	r.repo.Folder = ""
	backend := strings.TrimSpace(git(t, t.TempDir(), "--exec-path")) + "/git-http-backend"
	if _, err := os.Stat(backend); err != nil {
		t.Skip("no git-http-backend")
	}
	root, tools := t.TempDir(), t.TempDir()
	gh := gitHub{repo: filepath.Join(root, "acme", "widgets.git"), gitconfig: filepath.Join(r.home, ".gitconfig"),
		broken: filepath.Join(tools, "broken"), calls: filepath.Join(tools, "calls")}
	git(t, root, "clone", "-q", "--bare", testharness.GitRepo(t), gh.repo)

	serve := &cgi.Handler{Path: backend, Root: "/", Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=octocat"}}
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, pass, _ := req.BasicAuth(); pass != "gh-token" {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		serve.ServeHTTP(w, req)
	}))
	t.Cleanup(site.Close)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodConnect || req.Host != "github.com:443" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		to, err := net.Dial("tcp", site.Listener.Addr().String())
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		from, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			to.Close()
			return
		}
		var both sync.WaitGroup
		both.Go(func() { _, _ = io.Copy(to, from); to.Close() })
		both.Go(func() { _, _ = io.Copy(from, to); from.Close() })
		both.Wait()
	}))
	t.Cleanup(proxy.Close)
	if err := os.WriteFile(gh.gitconfig, []byte("[user]\n\tname = t\n\temail = t@example.com\n"+
		"[http]\n\tproxy = "+proxy.URL+"\n\tsslVerify = false\n"+
		"[url \"git@github.com:\"]\n\tinsteadOf = https://github.com/\n\tpushInsteadOf = https://github.com/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// As the real one: a GitHub address is cloned over its own scheme, whatever git_protocol says, and git's own flags
	// come after --.
	script := `#!/bin/sh
if [ "$1 $2" = "auth git-credential" ]; then
	[ "$3" = get ] && printf 'username=octocat\npassword=gh-token\n'
	exit 0
fi
[ "$1 $2 $5" = "repo clone --" ] || { echo "fake gh doesn't know: $*" >&2; exit 1; }
url=$3 dir=$4
shift 5
echo "$url" >> '` + gh.calls + `'
if [ -e '` + gh.broken + `' ]; then
	mkdir -p "$dir/.git/objects"; echo half > "$dir/.git/objects/half"
	echo "error: RPC failed" >&2; echo "fatal: early EOF" >&2; exit 128
fi
[ "$url" = https://github.com/acme/widgets ] || { echo "GraphQL: Could not resolve to a Repository" >&2; exit 1; }
exec git clone "$@" "$url.git" "$dir"
`
	if err := os.WriteFile(filepath.Join(tools, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", r.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r.home, ".config"))
	for _, v := range []string{"no_proxy", "NO_PROXY", "https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY"} {
		t.Setenv(v, "")
	}
	return r, gh
}

// clones is how many times gh was asked for a clone.
func (g gitHub) clones(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(g.calls)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

func (g gitHub) tip(t *testing.T) string { return git(t, g.repo, "rev-parse", "refs/heads/main") }

// place is where the rig's repo has its own clone.
func place(r rig) string { return filepath.Join(r.home, "code-factory", "acme", "widgets") }

// beside is what is in the folder the clone is in.
func beside(t *testing.T, r rig) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Dir(place(r)))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

func begin(t *testing.T, r rig, kind Kind) (*Start, error) {
	t.Helper()
	s, err := r.machine.Begin(context.Background(), What{Kind: kind, Repo: r.repo})
	if err == nil {
		t.Cleanup(s.Done)
	}
	return s, err
}

// A start of any kind in a repo with no folder clones it to ~/code-factory/<owner>/<repo>, before a job's sign-in check,
// which runs in it; the next one uses that clone, fetched, and a clone deleted by hand is made again.
func TestAStartOnTheMacMakesTheReposOwnClone(t *testing.T) {
	for name, kind := range map[string]Kind{"shell": Shell, "claude": Claude, "job": Job} {
		t.Run(name, func(t *testing.T) {
			r, gh := ownCloneMac(t)
			s, err := begin(t, r, kind)
			if err != nil {
				t.Fatal(err)
			}
			if dir, err := s.Checkout(context.Background()); err != nil || dir != place(r) {
				t.Errorf("checkout %q %v, want %s", dir, err, place(r))
			}
			if got := beside(t, r); len(got) != 1 || got[0] != "widgets" {
				t.Errorf("beside the clone: %q", got)
			}
			wt := madeFrom(t, r.machine, r, kind)
			if want := filepath.Join(place(r), ".claude", "worktrees", "widgets-3"); wt.Path != want || wt.Base != gh.tip(t) || wt.Notice != "" {
				t.Errorf("worktree %+v, want %s from %s", wt, want, gh.tip(t))
			}
			if n := gh.clones(t); n != 1 {
				t.Errorf("%d clones for two starts", n)
			}
			if err := os.RemoveAll(place(r)); err != nil {
				t.Fatal(err)
			}
			if _, err := begin(t, r, kind); err != nil {
				t.Fatal(err)
			}
			if head := git(t, place(r), "rev-parse", "HEAD"); head != gh.tip(t) || gh.clones(t) != 2 {
				t.Errorf("made again at %s, by %d clones", head, gh.clones(t))
			}
		})
	}
}

// The clone's git fetches and pushes over HTTPS with gh's sign-in, by the clone's own config: the global one, which sends
// GitHub over SSH, stays as it was.
func TestTheOwnCloneFetchesAndPushesWithGhsSignIn(t *testing.T) {
	r, gh := ownCloneMac(t)
	before, err := os.ReadFile(gh.gitconfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := begin(t, r, Shell); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	git(t, other, "clone", "-q", gh.repo, ".")
	merged := commit(t, other, "merged on GitHub")
	git(t, other, "push", "-q", "origin", "HEAD:main")

	wt := madeFrom(t, r.machine, r, Claude)
	if wt.Base != merged || wt.Notice != "" {
		t.Errorf("the worktree starts at %s (%q), not the fetched %s", wt.Base, wt.Notice, merged)
	}
	mine := commit(t, wt.Path, "a job's")
	git(t, wt.Path, "push", "-q", "-u", "origin", "HEAD")
	if got := git(t, gh.repo, "rev-parse", "refs/heads/"+wt.Branch); got != mine {
		t.Errorf("pushed %s, want %s", got, mine)
	}
	for _, args := range [][]string{{"remote", "get-url", "origin"}, {"remote", "get-url", "--push", "origin"}} {
		if u := git(t, wt.Path, args...); u != "https://github.com/acme/widgets.git" {
			t.Errorf("git %v: %s", args, u)
		}
	}
	if after, err := os.ReadFile(gh.gitconfig); err != nil || string(after) != string(before) {
		t.Errorf("the global git config changed: %v\n%s", err, after)
	}
}

// A clone that fails refuses the start with what gh and git said, and leaves nothing; the next start clears up what one
// that was cut off left, and makes it.
func TestAFailedOwnCloneLeavesNothingBehind(t *testing.T) {
	r, gh := ownCloneMac(t)
	if err := os.WriteFile(gh.broken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []Kind{Shell, Claude, Job} {
		_, err := begin(t, r, kind)
		var cf CloneFailed
		if !errors.As(err, &cf) || err.Error() != "the clone on this Mac failed: error: RPC failed; fatal: early EOF" {
			t.Errorf("kind %d: %v", kind, err)
		}
		if got := beside(t, r); len(got) != 0 {
			t.Errorf("kind %d left %q", kind, got)
		}
	}
	if err := os.Remove(gh.broken); err != nil {
		t.Fatal(err)
	}
	// A clone cut off by the Mac going down, beside another repo whose name starts the same.
	owner := filepath.Dir(place(r))
	for _, d := range []string{cloningPrefix("widgets") + "123/widgets/.git", "widgets-too"} {
		if err := os.MkdirAll(filepath.Join(owner, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := begin(t, r, Shell); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(beside(t, r), " "); got != "widgets widgets-too" {
		t.Errorf("beside the clone: %q", got)
	}
}

// A checkout of the same repo already at the clone's place is used as it is, however it reaches GitHub.
func TestAnOwnClonesPlaceWithACheckoutOfTheRepoIsUsedAsItIs(t *testing.T) {
	for _, origin := range []string{"git@github.com:acme/widgets.git", "https://github.com/Acme/Widgets"} {
		r, gh := ownCloneMac(t)
		if err := os.MkdirAll(filepath.Dir(place(r)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(testharness.GitRepo(t), place(r)); err != nil {
			t.Fatal(err)
		}
		git(t, place(r), "remote", "add", "origin", origin)
		conf, _ := os.ReadFile(filepath.Join(place(r), ".git", "config"))
		if _, err := begin(t, r, Shell); err != nil {
			t.Fatalf("%s: %v", origin, err)
		}
		if after, _ := os.ReadFile(filepath.Join(place(r), ".git", "config")); string(after) != string(conf) || gh.clones(t) != 0 {
			t.Errorf("%s: %d clones, config now\n%s", origin, gh.clones(t), after)
		}
	}
}

// Anything else at the clone's place refuses the start, naming the place, and stays as it was.
func TestAnythingElseAtAnOwnClonesPlaceIsRefused(t *testing.T) {
	folder := func(t *testing.T, at string) {
		if err := os.MkdirAll(at, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, put := range map[string]func(t *testing.T, at string){
		"files": func(t *testing.T, at string) {
			folder(t, at)
			if err := os.WriteFile(filepath.Join(at, "notes.txt"), []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"an empty folder": folder,
		"a file": func(t *testing.T, at string) {
			folder(t, filepath.Dir(at))
			if err := os.WriteFile(at, []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a link to nothing": func(t *testing.T, at string) {
			folder(t, filepath.Dir(at))
			if err := os.Symlink("/nowhere/at/all", at); err != nil {
				t.Fatal(err)
			}
		},
		"another repo": func(t *testing.T, at string) {
			folder(t, at)
			git(t, at, "init", "-q")
			git(t, at, "remote", "add", "origin", "https://github.com/acme/gadgets.git")
		},
		"a checkout with no remote": func(t *testing.T, at string) {
			folder(t, at)
			git(t, at, "init", "-q")
		},
		"a folder inside a checkout of the repo": func(t *testing.T, at string) {
			folder(t, at)
			git(t, filepath.Dir(at), "init", "-q")
			git(t, filepath.Dir(at), "remote", "add", "origin", "https://github.com/acme/widgets.git")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, gh := ownCloneMac(t)
			put(t, place(r))
			before := tree(t, filepath.Dir(place(r)))
			for _, kind := range []Kind{Shell, Claude, Job} {
				_, err := begin(t, r, kind)
				if !errors.As(err, new(CloneBlocked)) || !strings.Contains(err.Error(), place(r)) {
					t.Errorf("kind %d: %v", kind, err)
				}
			}
			if after := tree(t, filepath.Dir(place(r))); after != before || gh.clones(t) != 0 {
				t.Errorf("%d clones; it was\n%sand is\n%s", gh.clones(t), before, after)
			}
		})
	}
}

// tree lists everything under dir, with what is in each file.
func tree(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("/bin/sh", "-c", `cd "$1" && find . | sort && find . -type f | sort | xargs cat`, "sh", dir).Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// Two starts at once in one repo leave one good clone.
func TestTwoStartsAtOnceMakeOneClone(t *testing.T) {
	r, gh := ownCloneMac(t)
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			s, err := r.machine.Begin(context.Background(), What{Kind: Shell, Repo: r.repo})
			if err != nil {
				t.Error(err)
				return
			}
			s.Done()
		})
	}
	both.Wait()
	if n := gh.clones(t); n != 1 {
		t.Errorf("%d clones", n)
	}
}

// A repo with its own clone starts on a worker with none made on the Mac.
func TestAStartOnAWorkerMakesNoCloneOnTheMac(t *testing.T) {
	r := workerRig(t)
	macHome := t.TempDir()
	t.Setenv("HOME", macHome)
	r.repo = config.Repo{Name: "acme/widgets"}
	madeFrom(t, r.machine, r, Claude)
	if es, err := os.ReadDir(macHome); err != nil || len(es) != 0 {
		t.Errorf("in the Mac's home: %v %v", es, err)
	}
}
