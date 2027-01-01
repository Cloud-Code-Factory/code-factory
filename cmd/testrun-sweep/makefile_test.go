package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// tree is a small copy of the repo: its Makefile and scripts/test-files.sh, a Go module and a few test files, with
// stand-ins on PATH that record what go, npm, npx and node are given. Only go list is the real one.
type tree struct {
	t        *testing.T
	dir, bin string
	log      string
}

const stub = `#!/bin/sh
name=${0##*/}
case "$name $1" in
"go list") exec "$REAL_GO" "$@" ;;
"go env") echo "${STUB_CGO-0}"; exit ;;
"go test") case "$*" in *" -count=1 "*" errors") echo "$STUB_RACE"; [ -z "$STUB_RACE" ]; exit ;; esac ;;
esac
echo "$(basename "$PWD"): $name $*" >>"$STUB_LOG"
if [ "$name $1" = "go test" ]; then
	echo "TMUX=${TMUX-none} TMUX_PANE=${TMUX_PANE-none} own=$([ -n "$TMPDIR" ] && [ "$TMPDIR" = "$TMUX_TMPDIR" ] && echo yes)" >>"$STUB_LOG"
	echo "CODE_FACTORY_GRANT=${CODE_FACTORY_GRANT-none} GIT_CONFIG_COUNT=${GIT_CONFIG_COUNT-none}" >>"$STUB_LOG"
	case $PATH in
	"$GIVEN_PATH") echo "PATH as given" ;;
	"${GIVEN_PATH#/job/bin:}") echo "PATH without the gh shim" ;;
	*) echo "PATH=$PATH, given $GIVEN_PATH" ;;
	esac >>"$STUB_LOG"
fi
`

func newTree(t *testing.T) *tree {
	t.Helper()
	tr := &tree{t: t, dir: filepath.Join(t.TempDir(), "tree")}
	tr.bin = filepath.Join(filepath.Dir(tr.dir), "bin")
	tr.log = filepath.Join(filepath.Dir(tr.dir), "log")
	write := func(path, content string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"Makefile", "scripts/test-files.sh"} {
		b, err := os.ReadFile(filepath.Join("..", "..", f))
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(tr.dir, f), string(b), 0o755)
	}
	for f, content := range map[string]string{
		"go.mod":                             "module example.com/m\n\ngo 1.21\n",
		"internal/a/a.go":                    "package a\n",
		"internal/a/a_test.go":               "package a\n",
		"internal/b/b.go":                    "package b\n",
		"internal/b/b_test.go":               "package b_test\n",
		"internal/none/none.go":              "package none\n",
		"internal/empty/README":              "",
		"web/package-lock.json":              "",
		"web/src/Only.tsx":                   "",
		"web/src/Queue.test.tsx":             "",
		"web/src/QueueSections.test.tsx":     "",
		"web/src/deep/hash.test.ts":          "",
		"plugin/package-lock.json":           "",
		"plugin/scripts/gate.test.ts":        "",
		"plugin/scripts/merge-pr.test.ts":    "",
		"plugin/tests/guard.test.mjs":        "",
		"plugin/tests/merge-skill.test.mjs":  "",
		"web/node_modules/x/index.test.js":   "",
		"plugin/node_modules/x/gate.test.js": "",
	} {
		write(filepath.Join(tr.dir, f), content, 0o644)
	}
	// Older than node_modules, so make has nothing to install.
	for _, p := range []string{"web", "plugin"} {
		lock := filepath.Join(tr.dir, p, "package-lock.json")
		info, err := os.Stat(lock)
		if err != nil {
			t.Fatal(err)
		}
		old := info.ModTime().Add(-1e12)
		if err := os.Chtimes(lock, old, old); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []string{"go", "npm", "npx", "node"} {
		write(filepath.Join(tr.bin, c), stub, 0o755)
	}
	for _, c := range []string{"tmux", "docker"} {
		write(filepath.Join(tr.bin, c), "#!/bin/sh\nexit 0\n", 0o755)
	}
	return tr
}

// make runs make as from the tmux pane of a job on a cloud worker, with its GitHub access (machine.grantEnv). It returns what
// make printed, the commands it ran, and whether it passed.
func (tr *tree) make(env []string, args ...string) (out, ran string, passed bool) {
	tr.t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		tr.t.Fatal(err)
	}
	cmd := exec.Command("make", args...)
	cmd.Dir = tr.dir
	// This test may itself run under make, with options of its own.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains([]string{"MAKEFLAGS", "MAKEOVERRIDES", "MFLAGS", "MAKELEVEL", "PKG", "FILE", "TEST_PKG",
			"TEST_FILE", "GO_TEST_LOAD", "GOFLAGS"}, name)
	})
	// The job's gh shim first, and an empty entry, which is to stay as it is.
	path := "/job/bin:" + tr.bin + "::" + os.Getenv("PATH")
	cmd.Env = append(cmd.Env, "PATH="+path, "GIVEN_PATH="+path, "REAL_GO="+goBin,
		"STUB_LOG="+tr.log, "TMUX=/live,1,0", "TMUX_PANE=%1",
		"CODE_FACTORY_GRANT=/job/grant.json", "GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=credential.https://github.com.helper", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=credential.https://github.com.helper", "GIT_CONFIG_VALUE_1=!false")
	cmd.Env = append(cmd.Env, env...)
	b, err := cmd.CombinedOutput()
	log, _ := os.ReadFile(tr.log)
	return string(b), strings.TrimSpace(string(log)), err == nil
}

// goRun is what make test-go runs for these packages: the isolated vet and test, between its two sweeps. The first
// sweep's arguments, a folder and a PID, are left out (sweepArgs).
func goRun(pkgs string) string {
	return "tree: go run ./cmd/testrun-sweep\ntree: go vet " + pkgs + "\ntree: go test -count=1 -parallel 8 " + pkgs +
		"\nTMUX=none TMUX_PANE=none own=yes\nCODE_FACTORY_GRANT=none GIT_CONFIG_COUNT=none\nPATH without the gh shim\ntree: go run ./cmd/testworker-sweep"
}

func sweepArgs(ran string) string {
	lines := strings.Split(ran, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "tree: go run ./cmd/testrun-sweep ") {
			lines[i] = "tree: go run ./cmd/testrun-sweep"
		}
	}
	return strings.Join(lines, "\n")
}

func TestPartOfASuite(t *testing.T) {
	t.Parallel()
	inEnv := []string{"PKG=./internal/a", "FILE=Queue"}
	for name, c := range map[string]struct {
		env  []string
		args []string
		want string
	}{
		"every package":        {nil, []string{"test-go"}, goRun("./...")},
		"an empty PKG":         {nil, []string{"test-go", "PKG="}, goRun("./...")},
		"one package":          {nil, []string{"test-go", "PKG=./internal/a"}, goRun("./internal/a")},
		"several packages":     {nil, []string{"test-go", "PKG=./internal/a ./internal/b"}, goRun("./internal/a ./internal/b")},
		"outside a job":        {[]string{"CODE_FACTORY_GRANT="}, []string{"test-go"}, strings.Replace(goRun("./..."), "PATH without the gh shim", "PATH as given", 1)},
		"one without tests":    {nil, []string{"test-go", "PKG=./internal/a ./internal/none"}, goRun("./internal/a ./internal/none")},
		"every console test":   {nil, []string{"test-web"}, "web: npm run typecheck\nweb: npm test"},
		"console tests":        {nil, []string{"test-web", "FILE=Queue"}, "web: npm run typecheck\nweb: npm test -- src/Queue.test.tsx src/QueueSections.test.tsx"},
		"console tests, paths": {nil, []string{"test-web", "FILE=web/src/Queue.test.tsx hash"}, "web: npm run typecheck\nweb: npm test -- src/Queue.test.tsx src/deep/hash.test.ts"},
		"every plugin test":    {nil, []string{"test-plugin"}, "plugin: npm test"},
		"both plugin runners":  {nil, []string{"test-plugin", "FILE=merge"}, "plugin: npx --no -- vitest run scripts/merge-pr.test.ts\nplugin: node --test tests/merge-skill.test.mjs"},
		"only Vitest":          {nil, []string{"test-plugin", "FILE=gate"}, "plugin: npx --no -- vitest run scripts/gate.test.ts"},
		"only node --test":     {nil, []string{"test-plugin", "FILE=guard"}, "plugin: node --test tests/guard.test.mjs"},
		// Only the command line narrows a run: a PKG or FILE left in the environment can't make a full run a partial one.
		"PKG in the environment":          {inEnv, []string{"test-go"}, goRun("./...")},
		"FILE in the environment, web":    {inEnv, []string{"test-web"}, "web: npm run typecheck\nweb: npm test"},
		"FILE in the environment, plugin": {inEnv, []string{"test-plugin"}, "plugin: npm test"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, ran, passed := newTree(t).make(c.env, c.args...)
			if ran = sweepArgs(ran); !passed || ran != c.want {
				t.Errorf("make %q: passed %v, ran\n%s\nwant\n%s\nit printed\n%s", c.args, passed, ran, c.want, out)
			}
		})
	}
}

// The race detector is left out without cgo, and where the kernel's address space isn't one it knows, as on a Raspberry
// Pi 5. Anything else wrong with it is left for the tests to fail on.
func TestRaceDetector(t *testing.T) {
	t.Parallel()
	const refused = "FATAL: ThreadSanitizer: unsupported VMA range"
	for name, c := range map[string]struct {
		cgo, says string
		race      bool
	}{
		"works":              {"1", "", true},
		"no cgo":             {"0", "", false},
		"unsupported kernel": {"1", refused, false},
		"another failure":    {"1", "gcc: not found", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, ran, passed := newTree(t).make([]string{"STUB_CGO=" + c.cgo, "STUB_RACE=" + c.says}, "test-go", "PKG=./internal/a")
			if !passed || strings.Contains(ran, "go test -count=1 -parallel 8 -race ./internal/a") != c.race {
				t.Errorf("passed %v, want -race %v; ran\n%s\nit printed\n%s", passed, c.race, ran, out)
			}
			if says := strings.Contains(out, "testing without -race"); says != (c.says == refused) {
				t.Errorf("says it tests without -race: %v; it printed\n%s", says, out)
			}
		})
	}
}

func TestNoTestsIsNotAPass(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ target, option, says string }{
		{"test-go", "PKG=./internal/none", "no tests in ./internal/none"},
		{"test-go", "PKG=./internal/nope", "internal/nope"},
		{"test-go", "PKG=./internal/a ./internal/nope", "internal/nope"},
		{"test-go", "PKG=./internal/a ./internal/empty/...", "no package matches ./internal/empty/..."},
		{"test-go", "PKG=-run X ./internal/a", "not a package: -run"},
		{"test-web", "FILE=Nope", "no test file matches Nope"},
		{"test-web", "FILE=Queue Nope", "no test file matches Nope"},
		{"test-web", "FILE=Only", "no test file matches Only"},
		{"test-web", "FILE=web/src/", "no test file matches web/src/"},
		{"test-web", "FILE=*", "no test file matches *"},
		{"test-plugin", "FILE=Nope", "no test file matches Nope"},
		// make test is the full run, so it never runs a part of one.
		{"test", "PKG=./internal/a", "make test runs everything"},
		{"test", "FILE=Queue", "make test runs everything"},
	} {
		t.Run(c.target+" "+c.option, func(t *testing.T) {
			t.Parallel()
			out, ran, passed := newTree(t).make(nil, c.target, c.option)
			if passed || ran != "" || !strings.Contains(out, c.says) {
				t.Errorf("passed %v, ran %q, want a failure that says %q and runs nothing; it printed\n%s", passed, ran, c.says, out)
			}
		})
	}
}

// Neither make nor a shell runs a part of a value.
func TestOptionsAreData(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"$(shell touch ran)", "$$(touch ran)", "$(touch ran)", "`touch ran`", "x;touch ran",
		"x';touch ran;'", `x";touch ran;"`} {
		for _, target := range []string{"test-go PKG", "test-web FILE", "test-plugin FILE"} {
			t.Run(target+"="+v, func(t *testing.T) {
				t.Parallel()
				tr := newTree(t)
				name, option, _ := strings.Cut(target, " ")
				if out, ran, passed := tr.make(nil, name, option+"="+v); passed || ran != "" {
					t.Errorf("passed %v, ran %q; it printed\n%s", passed, ran, out)
				}
				for _, d := range []string{"", "web", "plugin"} {
					if _, err := os.Stat(filepath.Join(tr.dir, d, "ran")); err == nil {
						t.Errorf("ran a part of the value in %q", d)
					}
				}
			})
		}
	}
}
