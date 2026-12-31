package machine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cfplugin "github.com/Cloud-Code-Factory/code-factory/plugin"
)

// nodeRig is the Mac with a stand-in nvm in its home: v22.1.0, v25.2.0 (its default, first on PATH as a login shell has
// it) and v26.15.1 (what the plugin's scripts need, whatever its number). None of this machine's own nodes are looked at.
func nodeRig(t *testing.T) (rig, string) {
	r := macRig(t)
	a := r.machine.a.(mac)
	nvm := filepath.Join(r.home, ".nvm", "versions", "node")
	for _, v := range []string{"v22.1.0", "v25.2.0", "v" + cfplugin.NodeMinimum()} {
		for _, tool := range []string{"node", "npm", "npx"} {
			// Asked to run one of the plugin's scripts, it says which node did.
			fakeTool(t, filepath.Join(nvm, v, "bin"), tool, `[ "$1" = --version ] && echo `+v+` || echo "ran on `+v+`"`)
		}
	}
	bin := t.TempDir() // this machine's tools a session needs, less its node
	for _, tool := range []string{"git", "sh", "cat", "sed", "head", "dirname"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	a.env = append(without(a.env, "PATH", "NVM_DIR"), "PATH="+filepath.Join(nvm, "v25.2.0", "bin")+":"+bin,
		"HOMEBREW_PREFIX="+filepath.Join(r.home, "brew"))
	plugin, err := filepath.Abs(filepath.Join("..", "..", "plugin"))
	if err != nil {
		t.Fatal(err)
	}
	a.plugin = plugin
	r.machine.a = a
	return r, nvm
}

func fakeTool(t *testing.T, dir, name, script string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

// openWith opens a session of the kind in a worktree whose .nvmrc is nvmrc ("" none), and returns what it opened and the
// environment its claude got.
func openWith(t *testing.T, r rig, kind Kind, nvmrc string) (Opened, map[string]string) {
	t.Helper()
	ctx := context.Background()
	start, err := r.machine.Begin(ctx, What{Kind: kind, Repo: r.repo, Model: "sonnet"})
	if err != nil {
		t.Fatal(err)
	}
	defer start.Done()
	wt, err := start.Worktree(ctx, "widgets-spec-3")
	if err != nil {
		t.Fatal(err)
	}
	if nvmrc != "" {
		if err := os.WriteFile(filepath.Join(wt.Path, ".nvmrc"), []byte(nvmrc), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := len(runs(t, r))
	opened, err := start.Open(ctx, Opening{Name: wt.Name, Dir: wt.Path, JobID: "job1", Terminal: "ab12cd",
		SessionID: "11111111-2222-4333-8444-555555555555", HookToken: "tok123"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the session to start", func() bool { return len(runs(t, r)) > before })
	return opened, runs(t, r)[before].Env
}

// bashTool runs command as Claude Code's Bash tool does in a session with env: after startup, what its shell's startup
// files leave, and then the file CLAUDE_ENV_FILE names. (Checked against Claude Code 2.1.358.)
func bashTool(t *testing.T, env map[string]string, startup, command string) string {
	t.Helper()
	cmd := exec.Command("/bin/bash", "-c", startup+"\n"+`[ -z "$CLAUDE_ENV_FILE" ] || . "$CLAUDE_ENV_FILE"`+"\n"+command)
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)) + " (" + err.Error() + ")"
	}
	return strings.TrimSpace(string(out))
}

func TestAJobsNodes(t *testing.T) {
	min := "v" + cfplugin.NodeMinimum()
	for name, c := range map[string]struct {
		kind        Kind
		nvmrc, repo string // the .nvmrc, and the version the repo's own commands get
		notice      string
	}{
		"pinned to one installed":     {Job, cfplugin.NodeMinimum(), min, ""},
		"pinned to an older one":      {Job, "22", "v22.1.0", ""},
		"no .nvmrc":                   {Job, "", "v25.2.0", ""},
		"pinned to one not installed": {Job, "24.3.0", "v25.2.0", "asks for Node 24.3.0, which isn't installed in nvm"},
		"hostile":                     {Job, "$(touch ran)/../..", "v25.2.0", "The repo's .nvmrc asks for"},
		"a Claude terminal":           {Claude, "22", "v25.2.0", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r, nvm := nodeRig(t)
			opened, env := openWith(t, r, c.kind, c.nvmrc)
			if !strings.Contains(opened.Notice, c.notice) || (opened.Notice == "") != (c.notice == "") {
				t.Errorf("notice %q, want %q", opened.Notice, c.notice)
			}
			startups := map[string]string{"none": ""}
			if c.repo != "v25.2.0" { // what a startup file does itself is as it was, unless the repo asks for a Node
				startups["nvm's default put first"] = `PATH="` + filepath.Join(nvm, "v25.2.0", "bin") + `:$PATH"`
				startups["nvm loaded on first use"] = `node() { echo v25.2.0; }; npm() { node; }; shopt -s expand_aliases; alias npx=node`
			}
			for what, startup := range startups {
				for _, tool := range []string{"node", "npm", "npx"} {
					if got := bashTool(t, env, startup, tool+" --version"); got != c.repo {
						t.Errorf("startup files: %s: %s --version says %q, want %s", what, tool, got, c.repo)
					}
				}
				if got := bashTool(t, env, startup, `sh "`+r.machine.a.(mac).plugin+`/scripts/needs-node.sh"`); got != "" {
					t.Errorf("startup files: %s: %s", what, got)
				}
				if got := bashTool(t, env, startup, `sh "`+r.machine.a.(mac).plugin+`/scripts/run.sh" issue-context.ts 3`); got != "ran on "+min {
					t.Errorf("startup files: %s: the plugin's script: %q, want %s", what, got, min)
				}
			}
		})
	}
}

// With no node new enough anywhere, the session's check stops on one line.
func TestAJobWithNoNodeForTheScripts(t *testing.T) {
	r, nvm := nodeRig(t)
	if err := os.RemoveAll(filepath.Join(nvm, "v"+cfplugin.NodeMinimum())); err != nil {
		t.Fatal(err)
	}
	_, env := openWith(t, r, Job, "22")
	got := bashTool(t, env, "", `sh "`+r.machine.a.(mac).plugin+`/scripts/needs-node.sh"`)
	if strings.Count(got, "\n") != 0 || !strings.HasPrefix(got, "NEEDS NODE: node >="+cfplugin.NodeMinimum()+", but this machine has v25.2.0") {
		t.Errorf("%q", got)
	}
}

// The session's own claude is the operator's, not one installed beside the repo's Node; one that is a script for Node
// keeps the default Node itself, and the Bash tool still gets the repo's.
func TestTheReposNodeLeavesClaudeAlone(t *testing.T) {
	r, nvm := nodeRig(t)
	a := r.machine.a.(mac)
	fakeTool(t, filepath.Join(nvm, "v22.1.0", "bin"), "claude", "echo the wrong claude")
	fakeTool(t, filepath.Join(nvm, "v25.2.0", "bin"), "claude", "echo native")
	a.claude = "claude"
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, ".nvmrc"), []byte("22"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := func(env []string) string {
		for _, kv := range env {
			if p, ok := strings.CutPrefix(kv, "PATH="); ok {
				return filepath.SplitList(p)[0]
			}
		}
		return ""
	}
	want := filepath.Join(nvm, "v25.2.0", "bin", "claude")
	env, claude, _ := a.withNode(context.Background(), a.env, Job, repo)
	if claude != want || first(env) != filepath.Join(nvm, "v22.1.0", "bin") {
		t.Errorf("claude %s, PATH starts with %s", claude, first(env))
	}
	if err := os.WriteFile(want, []byte("#!/usr/bin/env node\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env, claude, _ = a.withNode(context.Background(), a.env, Job, repo)
	if claude != want || first(env) != filepath.Join(nvm, "v25.2.0", "bin") {
		t.Errorf("a script for Node: claude %s, PATH starts with %s", claude, first(env))
	}
	vars := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	if got := bashTool(t, vars, "", "node --version"); got != "v22.1.0" {
		t.Errorf("a script for Node: the Bash tool's node is %s", got)
	}
}

// A job on a worker runs everything on the first node on its PATH.
func TestAWorkersJobKeepsItsNode(t *testing.T) {
	vars := []string{scriptsNodeVar, repoNodeVar, bashEnvVar}
	for _, k := range vars { // the stand-in worker has this test's environment, and a session code-factory started has these
		t.Setenv(k, "") // puts back what it was afterwards
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	r := workerRig(t)
	_, env := openWith(t, r, Job, "22")
	for _, k := range vars {
		if v, ok := env[k]; ok {
			t.Errorf("a worker's job has %s=%s", k, v)
		}
	}
}
