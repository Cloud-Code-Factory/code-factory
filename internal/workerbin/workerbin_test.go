package workerbin

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// built caches a tiny Go program built for each OS/arch, so each is built once per test run.
var (
	builtMu  sync.Mutex
	built    = map[string]string{}
	buildDir string
)

// program is a small Go executable for goos/goarch: a stand-in for code-factory's own build for that platform.
func program(t *testing.T, goos, goarch string) string {
	t.Helper()
	builtMu.Lock()
	defer builtMu.Unlock()
	key := goos + "-" + goarch
	if p, ok := built[key]; ok {
		return p
	}
	if buildDir == "" {
		d, err := os.MkdirTemp("", "workerbin-test")
		if err != nil {
			t.Fatal(err)
		}
		buildDir = d
		if err := os.WriteFile(filepath.Join(d, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "go.mod"), []byte("module hello\n\ngo 1.21\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(buildDir, key)
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = buildDir
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0", "GOFLAGS=")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building %s: %v\n%s", key, err, b)
	}
	built[key] = out
	return out
}

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

// install copies src to path, making its folders.
func install(t *testing.T, src, path string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

// app lays out Code Factory.app under a temp folder with self as its binary, and returns the binary's path.
func app(t *testing.T, self string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "Code Factory.app", "Contents", "MacOS", "code-factory")
	install(t, self, exe)
	return exe
}

func TestTheAppFindsTheLinuxBuildsItShips(t *testing.T) {
	exe := app(t, program(t, "darwin", "arm64"))
	res := filepath.Join(filepath.Dir(filepath.Dir(exe)), "Resources", "workers")
	for _, arch := range []string{"amd64", "arm64"} {
		want := filepath.Join(res, "linux-"+arch, "code-factory")
		install(t, program(t, "linux", arch), want)
		got, err := locate(exe, "linux", arch)
		if err != nil {
			t.Fatalf("linux/%s: %v", arch, err)
		}
		if got != want {
			t.Errorf("linux/%s: got %s, want %s", arch, got, want)
		}
	}
}

func TestATerminalBuildFindsTheLinuxBuildsBesideIt(t *testing.T) {
	bin := t.TempDir()
	exe := filepath.Join(bin, "code-factory")
	install(t, program(t, "darwin", "arm64"), exe)
	want := filepath.Join(bin, "workers", "linux-amd64", "code-factory")
	install(t, program(t, "linux", "amd64"), want)
	got, err := locate(exe, "linux", "amd64")
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %s", got, err, want)
	}
}

func TestADarwinWorkerGetsTheRunningBinaryWhenItIsBuiltForThatCPU(t *testing.T) {
	exe := app(t, program(t, "darwin", "amd64"))
	got, err := locate(exe, "darwin", "amd64")
	if err != nil || got != exe {
		t.Fatalf("got %q, %v; want %s", got, err, exe)
	}
	if _, err := locate(exe, "darwin", "arm64"); err == nil {
		t.Error("an amd64-only binary was offered for darwin/arm64")
	}
}

func TestTheUniversalAppServesBothMacCPUs(t *testing.T) {
	if _, err := exec.LookPath("lipo"); err != nil {
		t.Skip("no lipo (not macOS)")
	}
	fat := filepath.Join(t.TempDir(), "universal")
	if b, err := exec.Command("lipo", "-create", "-output", fat, program(t, "darwin", "arm64"), program(t, "darwin", "amd64")).CombinedOutput(); err != nil {
		t.Fatalf("lipo: %v\n%s", err, b)
	}
	exe := app(t, fat)
	for _, arch := range []string{"amd64", "arm64"} {
		got, err := locate(exe, "darwin", arch)
		if err != nil || got != exe {
			t.Errorf("darwin/%s: got %q, %v; want %s", arch, got, err, exe)
		}
	}
}

func TestALinuxBuildIsCheckedForItsCPU(t *testing.T) {
	exe := app(t, program(t, "darwin", "arm64"))
	// The arm64 folder holds an amd64 build: it isn't offered as arm64.
	install(t, program(t, "linux", "amd64"), filepath.Join(filepath.Dir(filepath.Dir(exe)), "Resources", "workers", "linux-arm64", "code-factory"))
	if got, err := locate(exe, "linux", "arm64"); err == nil {
		t.Fatalf("got %s for linux/arm64 from an amd64 build", got)
	}
}

func TestAMissingBuildSaysWhichOne(t *testing.T) {
	exe := app(t, program(t, "darwin", "arm64"))
	_, err := locate(exe, "linux", "arm64")
	if err == nil || !strings.Contains(err.Error(), "linux/arm64") {
		t.Fatalf("got %v, want an error naming linux/arm64", err)
	}
}

func TestUnsupportedPlatformsAreRefused(t *testing.T) {
	exe := app(t, program(t, "darwin", "arm64"))
	for _, p := range [][2]string{{"windows", "amd64"}, {"linux", "386"}} {
		if _, err := locate(exe, p[0], p[1]); err == nil || !strings.Contains(err.Error(), "supported") {
			t.Errorf("%s/%s: got %v, want an unsupported error", p[0], p[1], err)
		}
	}
}

func TestPathFollowsTheBrewLinkToTheApp(t *testing.T) {
	// Path resolves the running binary's symlinks (brew links the app's binary onto PATH): here, the test binary
	// itself, which is built for the Mac.
	got, err := Path(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	self, _ = filepath.EvalSymlinks(self)
	if got != self {
		t.Fatalf("got %s, want the running binary %s", got, self)
	}
}
