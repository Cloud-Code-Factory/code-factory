package nodejs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Cloud-Code-Factory/code-factory/plugin"
)

// fakeNode puts a node that does what script says in dir.
func fakeNode(t *testing.T, dir, script string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "node")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// machine is a temporary home, with nothing installed in it, and the environment of a session there.
type machine struct {
	home string
	path []string
	more []string
}

func newMachine(t *testing.T) *machine {
	home := t.TempDir()
	return &machine{home: home, path: []string{filepath.Join(home, "bin")}}
}

func (m *machine) env() []string {
	return append([]string{"HOME=" + m.home, "PATH=" + strings.Join(m.path, ":"), "HOMEBREW_PREFIX=" + filepath.Join(m.home, "brew")}, m.more...)
}

func (m *machine) nvm(t *testing.T, version string) string {
	t.Helper()
	return fakeNode(t, filepath.Join(m.home, ".nvm", "versions", "node", version, "bin"), "echo "+version)
}

func TestForScriptsTakesTheFirstNewEnough(t *testing.T) {
	min := "v" + plugin.NodeMinimum()
	for name, c := range map[string]struct {
		make func(t *testing.T, m *machine) string // sets the machine up, and returns the node wanted
		ok   bool
		says string
	}{
		"the first on PATH": {func(t *testing.T, m *machine) string {
			m.nvm(t, "v99.0.0")
			return fakeNode(t, m.path[0], "echo "+min)
		}, true, min},
		"later on PATH, before nvm's": {func(t *testing.T, m *machine) string {
			fakeNode(t, m.path[0], "echo v25.2.0")
			m.nvm(t, "v99.0.0")
			m.path = append(m.path, filepath.Join(m.home, "later"))
			return fakeNode(t, m.path[1], "echo "+min)
		}, true, min},
		"Homebrew's, before nvm's": {func(t *testing.T, m *machine) string {
			fakeNode(t, m.path[0], "echo v25.2.0")
			m.nvm(t, "v99.0.0")
			return fakeNode(t, filepath.Join(m.home, "brew", "bin"), "echo "+min)
		}, true, min},
		"nvm's newest": {func(t *testing.T, m *machine) string {
			fakeNode(t, m.path[0], "echo v25.2.0")
			m.nvm(t, "v25.2.0")
			m.nvm(t, "v99.9.0")
			return m.nvm(t, "v99.10.0")
		}, true, "v99.10.0"},
		"nvm's, where NVM_DIR says": {func(t *testing.T, m *machine) string {
			m.more = []string{"NVM_DIR=" + filepath.Join(m.home, "elsewhere")}
			return fakeNode(t, filepath.Join(m.home, "elsewhere", "versions", "node", min, "bin"), "echo "+min)
		}, true, min},
		"past one that doesn't run": {func(t *testing.T, m *machine) string {
			fakeNode(t, m.path[0], "exit 1")
			return m.nvm(t, "v99.0.0")
		}, true, "v99.0.0"},
		"none new enough: the first there": {func(t *testing.T, m *machine) string {
			m.nvm(t, "v24.0.0")
			return fakeNode(t, m.path[0], "echo v25.2.0")
		}, false, "v25.2.0"},
		"one that doesn't run, alone": {func(t *testing.T, m *machine) string {
			return fakeNode(t, m.path[0], "echo v99.0.0; exit 1")
		}, false, ""},
		"none at all": {func(*testing.T, *machine) string { return "" }, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			want := c.make(t, m)
			got := ForScripts(context.Background(), m.env(), "")
			if got.Path != want || got.OK != c.ok || got.Version != c.says {
				t.Errorf("%+v, want %s (%v, %q)", got, want, c.ok, c.says)
			}
		})
	}
}

// A folder of PATH that isn't absolute would be the repo's own: nothing in it runs.
func TestARelativeFolderOnPATHIsLeftOut(t *testing.T) {
	m := newMachine(t)
	repo := t.TempDir()
	fakeNode(t, filepath.Join(repo, "tools"), "touch ran; echo v99.0.0")
	fakeNode(t, repo, "touch ran; echo v99.0.0")
	m.path = []string{"tools", "", "."}
	if got := ForScripts(context.Background(), m.env(), repo); got.Path != "" {
		t.Errorf("found %+v", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "ran")); err == nil {
		t.Error("the repo's node ran")
	}
}

func TestForRepo(t *testing.T) {
	const notInstalled = "which isn't installed in nvm"
	for name, c := range map[string]struct {
		nvmrc, want, notice string // want is the version whose folder is given, "" none
	}{
		"in full":               {"26.15.1\n", "v26.15.1", ""},
		"with v":                {"v26.15.1", "v26.15.1", ""},
		"a major":               {"v26", "v26.15.1", ""},
		"a major and minor":     {"26.9", "v26.9.3", ""},
		"an older one":          {"22", "v22.1.0", ""},
		"a comment, Windows":    {"# ours\r\n\r\n26.15.1 # pinned\r\n", "v26.15.1", ""},
		"not installed":         {"24.1.0", "", "asks for Node 24.1.0, " + notInstalled},
		"26.1 isn't 26.15":      {"26.1", "", "asks for Node 26.1, " + notInstalled},
		"without its node":      {"23", "", "asks for Node 23, " + notInstalled},
		"an alias":              {"lts/*", "", `asks for "lts/*"`},
		"shell":                 {"$(touch ran)26; touch ran", "", `asks for "$(touch ran)26; touch ran"`},
		"a path":                {"../../../outside", "", `asks for "../../../outside"`},
		"a version with a path": {"26.15.1/../../../../outside", "", "asks for"},
		"two lines":             {"26.15.1\n22.1.0\n", "", "names no version"},
		"empty":                 {"\n", "", "names no version"},
		"a long line":           {strings.Repeat("9", 300), "", "asks for"},
		"very long":             {strings.Repeat("26.15.1 ", 100000), "", "couldn't be read"},
		"control characters":    {"\x1b[31m26", "", `asks for "\x1b[31m26"`},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			for _, v := range []string{"v22.1.0", "v25.2.0", "v26.9.3", "v26.15.1", "v26.9.1"} {
				m.nvm(t, v)
			}
			if err := os.MkdirAll(filepath.Join(m.home, ".nvm/versions/node/v23.0.0"), 0o700); err != nil {
				t.Fatal(err)
			}
			fakeNode(t, filepath.Join(m.home, "outside", "bin"), "echo v26.15.1")
			repo := t.TempDir()
			if err := os.WriteFile(filepath.Join(repo, ".nvmrc"), []byte(c.nvmrc), 0o600); err != nil {
				t.Fatal(err)
			}
			bin, notice := ForRepo(repo, m.env())
			want := ""
			if c.want != "" {
				want = filepath.Join(m.home, ".nvm/versions/node", c.want, "bin")
			}
			if bin != want {
				t.Errorf("bin %q, want %q", bin, want)
			}
			if (notice == "") != (c.notice == "") || !strings.Contains(notice, c.notice) || len(notice) > 300 {
				t.Errorf("notice %q, want %q in it", notice, c.notice)
			}
		})
	}
}

func TestForRepoWithoutAnNvmrc(t *testing.T) {
	m := newMachine(t)
	m.nvm(t, "v26.15.1")
	if bin, notice := ForRepo(t.TempDir(), m.env()); bin != "" || notice != "" {
		t.Errorf("%q, %q", bin, notice)
	}
}

// What stands at .nvmrc is the repo's: a link out of the repo isn't followed, so nothing of the target is shown, and one
// that would block isn't waited on.
func TestAnNvmrcThatIsntAFileOfTheRepos(t *testing.T) {
	m := newMachine(t)
	m.nvm(t, "v26.15.1")
	secret := filepath.Join(m.home, "secret")
	if err := os.WriteFile(secret, []byte("26.15.1"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, put := range map[string]func(at string) error{
		"a link out": func(at string) error { return os.Symlink(secret, at) },
		"a pipe":     func(at string) error { return syscall.Mkfifo(at, 0o600) },
		"a folder":   func(at string) error { return os.Mkdir(at, 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			if err := put(filepath.Join(repo, ".nvmrc")); err != nil {
				t.Fatal(err)
			}
			bin, notice := ForRepo(repo, m.env())
			if bin != "" || !strings.Contains(notice, "couldn't be read") {
				t.Errorf("%q, %q", bin, notice)
			}
		})
	}
}
