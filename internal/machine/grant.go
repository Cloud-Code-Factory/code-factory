package machine

// A job's GitHub access on a cloud worker (ADR 0013): its grant, placed on the worker in the job's own
// owner-only folder over stdin, with a gh shim beside it. From then on the start's clone and the job's window reach
// GitHub through it: gh is the shim, and git's credential helper for github.com is code-factory's, both run by the
// binary copied there, which exchange the grant for tokens (internal/grant). When the job ends, DropGrant removes the
// folder. A blank terminal on a cloud worker gets one the same way, its id as the job.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/Cloud-Code-Factory/code-factory/internal/grant"
)

// Grant is a job's grant: Code Factory Cloud's address, where the worker exchanges it, and the secret itself.
type Grant struct {
	Address, Secret string
}

// errGrantOnMac is a grant asked for on the Mac: only a cloud worker's jobs have one.
var errGrantOnMac = errors.New("a grant is for a job on a cloud worker")

// UseGrant places g on the worker for the job job (its id), and from then on has the start's repo work and its job's
// window reach GitHub through it. The grant goes over stdin, never onto a command line.
func (s *Start) UseGrant(ctx context.Context, job string, g Grant) error {
	w, ok := s.m.a.(worker)
	if !ok {
		return errGrantOnMac
	}
	there, err := w.copyOver(ctx, path.Join(s.gated.home, ".code-factory"), s.gated.ready, nil, "")
	if err != nil {
		return err
	}
	bin := there.bin
	b, err := grant.File{Address: g.Address, Grant: g.Secret, Repo: s.what.Repo.Name}.Marshal()
	if err != nil {
		return err
	}
	dir := `"$HOME"/` + quote(grant.Folder(job))
	script := fmt.Sprintf(`umask 077; d=%s; mkdir -p "$d/bin" && chmod 700 "$d" && cat > "$d/%s.$$" && mv -f "$d/%s.$$" "$d/%s" && `+
		`printf '#!/bin/sh\nexec %%s gh "$@"\n' %s > "$d/bin/gh" && chmod 700 "$d/bin/gh"`,
		dir, grant.FileName, grant.FileName, grant.FileName, quote(quote(bin)))
	if _, err := w.run(ctx, script, bytes.NewReader(b)); err != nil {
		return s.failed("placing its grant", err)
	}
	s.grantEnv = grantEnv(job, bin)
	return nil
}

// grantEnv is the environment that has a job's gh and git reach GitHub through its grant, each value's $VARIABLES
// for the worker's shell (or the launcher) to expand: the grant's file, the shim first on PATH, code-factory's
// credential helper for github.com in place of any other, and no prompt from git.
func grantEnv(job, bin string) []string {
	dir := "$HOME/" + grant.Folder(job)
	return []string{
		grant.Env + "=" + dir + "/" + grant.FileName,
		"PATH=" + dir + "/bin:$PATH",
		"GIT_CONFIG_COUNT=2",
		"GIT_CONFIG_KEY_0=credential.https://github.com.helper", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=credential.https://github.com.helper", "GIT_CONFIG_VALUE_1=!" + quote(bin) + " git-credential",
		"GIT_TERMINAL_PROMPT=0",
	}
}

// shellExports is env as sh lines that set and export each variable, its value's $VARIABLES expanded.
func shellExports(env []string) string {
	var b strings.Builder
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		fmt.Fprintf(&b, "%s=\"%s\"; export %s\n", k, v, k)
	}
	return b.String()
}

// DropGrant removes the job's grant folder from the machine: its grant, its cached token and its shim. One already
// gone is no error.
func (m Machine) DropGrant(ctx context.Context, job string) error {
	if _, ok := m.a.(worker); !ok {
		return nil
	}
	if job == "" || strings.ContainsAny(job, "/.") {
		return fmt.Errorf("no grant folder for job %q", job)
	}
	ctx, cancel := context.WithTimeout(ctx, endLimit)
	defer cancel()
	if _, err := m.a.run(ctx, `rm -rf "$HOME"/`+quote(grant.Folder(job)), nil); err != nil {
		return m.failed("removing its grant", err)
	}
	return nil
}
