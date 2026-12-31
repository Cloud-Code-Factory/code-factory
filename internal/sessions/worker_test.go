package sessions

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// On a worker the launch takes the worker's own environment, less the forbidden variables, with the account's config
// folder set over it, expanded there.
func TestALaunchOnAWorkerTakesTheWorkersEnvironment(t *testing.T) {
	t.Setenv("HOME", "/home/cf")
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	t.Setenv("CLAUDE_CONFIG_DIR", "/not/the/account")
	env := launched(t, Launch{Argv: []string{"/bin/true"}, OwnEnv: true, Env: []string{"CLAUDE_CONFIG_DIR=$HOME/.claude-work"}})
	for _, want := range []string{"HOME=/home/cf", "PATH=/usr/bin:/bin", "CLAUDE_CONFIG_DIR=/home/cf/.claude-work"} {
		if !slices.Contains(env, want) {
			t.Errorf("no %s in %q", want, env)
		}
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "ANTHROPIC_") || strings.HasPrefix(kv, "CLAUDE_CODE_") || kv == "CLAUDE_CONFIG_DIR=/not/the/account" {
			t.Errorf("the launch kept %s", kv)
		}
	}
}

// On a worker the locale is decided from the worker's own environment: kept when it has one, filled in when it hasn't.
func TestALaunchOnAWorkerTakesTheWorkersLocale(t *testing.T) {
	l := Launch{Argv: []string{"/bin/true"}, OwnEnv: true}
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LANG", "")
	if got, want := localeOf(launched(t, l)), []string{"LANG=" + utf8Locale(runtime.GOOS)}; !slices.Equal(got, want) {
		t.Errorf("without a locale: %q, want %q", got, want)
	}
	t.Setenv("LANG", "de_DE.UTF-8")
	if got := localeOf(launched(t, l)); !slices.Contains(got, "LANG=de_DE.UTF-8") || slices.Contains(got, "LANG="+utf8Locale(runtime.GOOS)) {
		t.Errorf("with a locale: %q, want LANG=de_DE.UTF-8 kept", got)
	}
}

// A worker's hooks append each event as one line of JSON to the job's spool.
func TestSpoolAppendsEachHookAsOneLine(t *testing.T) {
	file := filepath.Join(t.TempDir(), "spool", "job.jsonl")
	for _, in := range []string{"{\n \"hook_event_name\": \"Stop\"\n}", `{"hook_event_name":"Notification"}`} {
		if err := AppendSpool(file, strings.NewReader(in)); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(file)
	if got := string(b); got != "{\"hook_event_name\":\"Stop\"}\n{\"hook_event_name\":\"Notification\"}\n" {
		t.Errorf("spool: %q", got)
	}
	if err := AppendSpool(file, strings.NewReader("not json")); err == nil {
		t.Error("a line that isn't JSON was spooled")
	}
}

// UnsetForbidden, which a worker's readiness check runs before its sign-in check, takes out exactly the variables
// forbidden names: a name it misses, or one it takes out wrongly, is caught here.
func TestUnsetForbiddenAgreesWithForbidden(t *testing.T) {
	names := []string{"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDECODE", "CLAUDE_ENV_FILE",
		"CLAUDE_PID", "CLAUDE_EFFORT", "CLAUDE_CONFIG_DIR", HookTokenVar, "AWS_BEARER_TOKEN_BEDROCK", "CLOUD_ML_REGION",
		"CLAUDE_KEEP", "XANTHROPIC_KEEP", "AWS_REGION", "MY_CLAUDECODE"}
	env := []string{"PATH=" + os.Getenv("PATH")}
	for _, n := range names {
		env = append(env, n+"=x")
	}
	cmd := exec.Command("/bin/sh", "-c", UnsetForbidden()+"env")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	left := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		k, _, _ := strings.Cut(l, "=")
		left[k] = true
	}
	for _, n := range names {
		if left[n] == forbidden(n) {
			t.Errorf("%s: left %v, forbidden %v", n, left[n], forbidden(n))
		}
	}
}
