package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/logtest"
	"github.com/Cloud-Code-Factory/code-factory/internal/menubar"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
)

func TestInAppBundle(t *testing.T) {
	for self, want := range map[string]bool{
		"/Applications/Code Factory.app/Contents/MacOS/code-factory": true,
		"/repo/bin/code-factory":           false,
		"/tmp/Contents/MacOS/code-factory": false,
		"/x.app/MacOS/code-factory":        false,
	} {
		if got := inAppBundle(self); got != want {
			t.Errorf("inAppBundle(%q) = %v, want %v", self, got, want)
		}
	}
}

func TestPluginDirWritesOutTheEmbeddedPlugin(t *testing.T) {
	dir := t.TempDir()
	got, err := pluginDir("", dir, "v9.9.9")
	if want := filepath.Join(dir, "plugin", "v9.9.9"); err != nil || got != want {
		t.Fatalf("pluginDir = %q, %v; want %q", got, err, want)
	}
	if _, err := os.Stat(filepath.Join(got, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatal(err)
	}
}

func TestPluginDirVersionWithASlash(t *testing.T) {
	dir := t.TempDir()
	got, err := pluginDir("", dir, "release/1.0")
	if want := filepath.Join(dir, "plugin", "release-1.0"); err != nil || got != want {
		t.Fatalf("pluginDir = %q, %v; want %q", got, err, want)
	}
}

func TestPluginDirDevBuildRelativeStateDir(t *testing.T) {
	base := t.TempDir()
	t.Chdir(base)
	got, err := pluginDir("", "state", "dev")
	if err != nil {
		t.Fatal(err)
	}
	// Absolute, so a job's recorded folder matches whatever folder a later start runs from; named by its contents.
	if dir, name := filepath.Split(got); !filepath.IsAbs(got) || !strings.HasPrefix(name, "dev-") ||
		filepath.Clean(dir) != filepath.Join(base, "state", "plugin") {
		t.Fatalf("pluginDir = %q", got)
	}
}

func TestPluginDirFlag(t *testing.T) {
	plugin := filepath.Join(t.TempDir(), "plugin")
	if err := os.MkdirAll(filepath.Join(plugin, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugin, ".claude-plugin", "plugin.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	got, err := pluginDir(plugin, dir, "v1")
	if err != nil || got != plugin {
		t.Fatalf("pluginDir = %q, %v; want %q", got, err, plugin)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugin")); err == nil {
		t.Error("the embedded plugin was written out despite -plugin")
	}
	bad := filepath.Join(t.TempDir(), "nothing")
	if _, err := pluginDir(bad, dir, "v1"); err == nil || !strings.Contains(err.Error(), "no Code Factory plugin at "+bad) {
		t.Fatalf("pluginDir(a bad path) = %v", err)
	}
}

func TestLivePluginDirs(t *testing.T) {
	jobs := []state.Job{
		{Status: state.Working, PluginDir: "/s/plugin/v1"},
		{Status: state.Merged, PluginDir: "/s/plugin/v2"},
		{Status: state.AwaitingMerge, PluginDir: "/s/plugin/v3"},
		{Status: state.Working},
	}
	got := livePluginDirs(jobs, []state.Terminal{{PluginDir: "/s/plugin/v4"}, {}})
	if want := []string{"/s/plugin/v1", "/s/plugin/v3", "/s/plugin/v4"}; !slices.Equal(got, want) {
		t.Fatalf("livePluginDirs = %q", got)
	}
}

func TestMarked(t *testing.T) {
	got, err := marked("welcome!\n"+pathMark+"/opt/homebrew/bin:/usr/bin"+pathMark+"\nbye", pathMark)
	if err != nil || got != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("marked = %q, %v", got, err)
	}
	for _, out := range []string{"", "no marks", pathMark + pathMark, pathMark + "/bin"} {
		if _, err := marked(out, pathMark); err == nil {
			t.Errorf("marked(%q): no error", out)
		}
	}
}

// The app takes nvm's folder from the login shell with the PATH, exported or not.
func TestLoginEnv(t *testing.T) {
	for set, want := range map[string]string{"NVM_DIR=/Users/me/.config/nvm": "/Users/me/.config/nvm", "unset NVM_DIR": "", "NVM_DIR=nvm": ""} {
		shell := filepath.Join(t.TempDir(), "shell")
		if err := os.WriteFile(shell, []byte("#!/bin/sh\necho welcome\nPATH=/a:/b\n"+set+"\neval \"$2\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		path, nvmDir, err := loginEnv(shell)
		if err != nil || path != "/a:/b" || nvmDir != want {
			t.Errorf("%s: PATH %q, NVM_DIR %q, %v; want NVM_DIR %q", set, path, nvmDir, err, want)
		}
	}
}

func TestWithDefaults(t *testing.T) {
	got := withDefaults("/Users/me/.local/bin:/usr/bin")
	want := "/Users/me/.local/bin:/usr/bin:/opt/homebrew/bin:/usr/local/bin:/bin:/usr/sbin:/sbin"
	if got != want {
		t.Fatalf("withDefaults = %q, want %q", got, want)
	}
}

// Startup logs the port, the config file, the repos and the jobs it found; a clean shutdown logs one line; the
// console's token is in neither.
func TestStartAndStopAreLogged(t *testing.T) {
	logs := logtest.Capture(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"repos":[{"name":"acme/widgets","folder":"`+dir+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plugin, err := filepath.Abs(filepath.Join("..", "..", "plugin"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := start(options{dir: filepath.Join(dir, "state"), cfgPath: cfg, listen: "127.0.0.1:0", plugin: plugin,
		tmuxSocket: fmt.Sprintf("cf-main-test-%d", os.Getpid()), screenCheck: time.Hour, refresh: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := srv.serve(ctx); err != nil {
		t.Fatal(err)
	}

	up := logs.Find("Code Factory started")
	if len(up) != 1 {
		t.Fatalf("started lines: %v", logs.All())
	}
	port := strings.TrimPrefix(strings.SplitN(srv.url, "/", 4)[2], "127.0.0.1")
	if a := up[0].Attrs; ":"+a["port"] != port || a["config"] != cfg || a["config_status"] != "loaded" || a["repos"] != "1" {
		t.Errorf("started line = %v (url %s)", up[0], srv.url)
	}
	if openOnStart(true, srv.config) {
		t.Errorf("config %q: the console would open with a config loaded", srv.config)
	}
	if rc := logs.Find("the restart check"); len(rc) != 1 || rc[0].Attrs["jobs"] != "0" || rc[0].Attrs["recovered"] != "0" ||
		rc[0].Attrs["failed"] != "0" {
		t.Errorf("restart check lines: %v", logs.All())
	}
	if got := logs.Find("Code Factory stopped"); len(got) != 1 {
		t.Errorf("stopped lines: %v", logs.All())
	}
	_, token, _ := strings.Cut(srv.url, "#token=")
	if token == "" || logs.Contains(token) {
		t.Errorf("the token %q is in the log, or the link has none: %v", token, logs.All())
	}
}

// With no config file, code-factory says it started on setup, and the restart check waits for a config.
func TestStartWithNoConfigLogsNoRestartCheck(t *testing.T) {
	logs := logtest.Capture(t)
	dir := t.TempDir()
	plugin, err := filepath.Abs(filepath.Join("..", "..", "plugin"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := start(options{dir: filepath.Join(dir, "state"), cfgPath: filepath.Join(dir, "config.json"),
		listen: "127.0.0.1:0", plugin: plugin, tmuxSocket: fmt.Sprintf("cf-main-test-%d", os.Getpid()),
		screenCheck: time.Hour, refresh: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := srv.serve(ctx); err != nil {
		t.Fatal(err)
	}
	if up := logs.Find("Code Factory started"); len(up) != 1 || up[0].Attrs["config_status"] != "missing" {
		t.Errorf("started lines: %v", logs.All())
	}
	if rc := logs.Find("the restart check"); len(rc) != 0 {
		t.Errorf("a restart check before a config loaded: %v", logs.All())
	}
	if !openOnStart(true, srv.config) {
		t.Errorf("config %q: Code Factory.app wouldn't open the console on the setup wizard", srv.config)
	}
}

// Code Factory.app opens the console by itself only while the config file is missing (the setup wizard is due): not
// with a config loaded, not with one that failed to load (the setup screen), and never from a terminal.
func TestOpenOnStart(t *testing.T) {
	for _, c := range []struct {
		app    bool
		config string
		want   bool
	}{
		{true, server.ConfigMissing, true},
		{true, server.ConfigLoaded, false},
		{true, server.ConfigInvalid, false},
		{false, server.ConfigMissing, false},
		{false, server.ConfigLoaded, false},
	} {
		if got := openOnStart(c.app, c.config); got != c.want {
			t.Errorf("openOnStart(%v, %q) = %v, want %v", c.app, c.config, got, c.want)
		}
	}
}

// A config that fails to load starts on the setup screen, and the app doesn't open the console for it.
func TestStartWithInvalidConfigDoesNotOpen(t *testing.T) {
	logtest.Capture(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	plugin, err := filepath.Abs(filepath.Join("..", "..", "plugin"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := start(options{dir: filepath.Join(dir, "state"), cfgPath: cfg, listen: "127.0.0.1:0", plugin: plugin,
		tmuxSocket: fmt.Sprintf("cf-main-test-%d", os.Getpid()), screenCheck: time.Hour, refresh: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := srv.serve(ctx); err != nil {
		t.Fatal(err)
	}
	if srv.config != server.ConfigInvalid || openOnStart(true, srv.config) {
		t.Errorf("config %q: the console would open on the setup screen", srv.config)
	}
}

// The log is slog's text handler, and the log package's lines (libraries') land in it too.
func TestLogTo(t *testing.T) {
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	var b strings.Builder
	logTo(&b)
	slog.Info("job status", "job", "widgets-spec-3", "to", "working")
	slog.Debug("not shown")
	log.Printf("from a library")
	out := b.String()
	if !strings.Contains(out, `level=INFO msg="job status" job=widgets-spec-3 to=working`) ||
		!strings.Contains(out, `msg="from a library"`) || strings.Contains(out, "not shown") {
		t.Fatalf("log:\n%s", out)
	}
}

// Jobs' launch and status line commands never name a path inside brew's Caskroom, which an upgrade deletes: the app's
// binary, or the cask's PATH link, stays as it is.
func TestStableSelf(t *testing.T) {
	for self, want := range map[string]string{
		"/opt/homebrew/Caskroom/code-factory/0.1.0/Code Factory.app/Contents/MacOS/code-factory": "/Applications/Code Factory.app/Contents/MacOS/code-factory",
		"/Applications/Code Factory.app/Contents/MacOS/code-factory":                             "/Applications/Code Factory.app/Contents/MacOS/code-factory",
		"/opt/homebrew/bin/code-factory":                                                         "/opt/homebrew/bin/code-factory",
		"/Users/me/src/code-factory/bin/code-factory":                                            "/Users/me/src/code-factory/bin/code-factory",
	} {
		if got := stableSelf(self); got != want {
			t.Errorf("stableSelf(%q) = %q, want %q", self, got, want)
		}
	}
}

// The menu bar lists the jobs and the Claude terminals waiting on you together, the longest waiting first.
func TestTheMenuListsWaitingTerminalsWithJobs(t *testing.T) {
	at := func(min int) time.Time { return time.Date(2026, 12, 17, 12, min, 0, 0, time.UTC) }
	got := menuWaiting([]state.Job{
		{Name: "w-spec-3", Repo: "acme/w", Status: state.NeedsYou, Waiting: "a prompt", Since: at(2)},
		{Name: "w-spec-4", Repo: "acme/w", Status: state.Working, Since: at(0)},
		{Name: "w-spec-5", Repo: "acme/w", Status: state.MergeStuck, Waiting: "checks", Since: at(0), Dismissed: true},
	}, []state.Terminal{
		{Name: "w-triage-9", Repo: "acme/w", Kind: state.TermClaude, Waiting: "a question", WaitKind: "screen", WaitSince: at(1)},
	})
	want := []menubar.Waiting{
		{Name: "w-triage-9", Repo: "acme/w", Why: "a question", Terminal: true},
		{Name: "w-spec-3", Repo: "acme/w", Why: "a prompt"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("menu: %+v, want %+v", got, want)
	}
}
