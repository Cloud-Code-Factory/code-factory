// Package grant is a job's GitHub access on a cloud worker (ADR 0013), the worker's side: the code-factory
// binary copied there runs the job's gh shim (`code-factory gh …`) and git credential helper (`code-factory
// git-credential …`). Each gets a GitHub token by exchanging the job's grant at Code Factory Cloud (cloud.Exchange)
// whenever the cached one has under Refresh left, so the job's access lasts as long as it does, with no call back to
// the Mac.
//
// The job's files on the worker are in its own owner-only folder, Folder(job): the grant (FileName), placed there by
// the Mac over stdin, the cached token (CacheName), and the shim (bin/gh). The grant and the tokens never go on a
// command line or into a log: gh gets its token in its environment (GH_TOKEN), git on its helper's stdout.
package grant

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
)

const (
	// FileName is the grant's file in the job's folder, and CacheName the cached token's.
	FileName  = "grant.json"
	CacheName = "token.json"
	// Env names the job's grant file in its window's environment: the shim and the helper read it.
	Env = "CODE_FACTORY_GRANT"
	// Refresh is how much life a cached token must have left to be used.
	Refresh = 10 * time.Minute
)

// Folder is the job's folder on the worker, under its home.
func Folder(job string) string { return path.Join(".code-factory", "grants", job) }

// File is a job's grant as the Mac places it on the worker: Code Factory Cloud's address, where the worker exchanges
// it, the grant itself, and the job's repo (owner/name).
type File struct {
	Address string `json:"address"`
	Grant   string `json:"grant"`
	Repo    string `json:"repo"`
}

// Marshal is f as its file holds it.
func (f File) Marshal() ([]byte, error) { return json.Marshal(f) }

func read(file string) (File, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return File{}, fmt.Errorf("this job's grant: %w", err)
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil || f.Address == "" || f.Grant == "" {
		return File{}, errors.New("this job's grant file isn't one Code Factory wrote")
	}
	return f, nil
}

// Token is a GitHub token for the job whose grant is file: the cached one while it has Refresh or more left at now,
// and otherwise a new one from the token exchange, cached owner-only beside the grant.
func Token(ctx context.Context, file string, now time.Time) (string, error) {
	cache := filepath.Join(filepath.Dir(file), CacheName)
	var t cloud.GitHubToken
	if b, err := os.ReadFile(cache); err == nil && json.Unmarshal(b, &t) == nil && t.Token != "" && t.Expires.Sub(now) >= Refresh {
		return t.Token, nil
	}
	f, err := read(file)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t, err = cloud.Exchange(ctx, nil, f.Address, f.Grant)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.%d", cache, os.Getpid())
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, cache); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return t.Token, nil
}

// forget drops the cached token, so the next Token exchanges again.
func forget(file string) { _ = os.Remove(filepath.Join(filepath.Dir(file), CacheName)) }

// Credential is the git credential helper for the job whose grant is file, for op (get, store or erase), reading
// git's request on in: for github.com, get answers the job's token; erase, which git sends once a token is turned
// down, drops the cached one. When no token can be had it says why on errw and tells git to stop (quit), so git
// never falls back to a prompt in the job's window.
func Credential(file, op string, in io.Reader, out, errw io.Writer, now func() time.Time) int {
	attrs := map[string]string{}
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		if sc.Text() == "" {
			break
		}
		k, v, _ := strings.Cut(sc.Text(), "=")
		attrs[k] = v
	}
	if attrs["host"] != "github.com" || attrs["protocol"] != "" && attrs["protocol"] != "https" {
		return 0
	}
	switch op {
	case "get":
		tok, err := Token(context.Background(), file, now())
		if err != nil {
			fmt.Fprintln(errw, "code-factory: no GitHub access for this job:", err)
			fmt.Fprintln(out, "quit=1")
			return 0
		}
		fmt.Fprintf(out, "username=x-access-token\npassword=%s\n", tok)
	case "erase":
		forget(file)
	}
	return 0
}

// Gh is the job's gh: the real gh on PATH (env's), past the shim's own folder, run with the job's token as GH_TOKEN
// in place of this process. It returns only when it can't: having said why on errw, with gh's exit status for a
// failure (1).
func Gh(file string, args, env []string, errw io.Writer) int {
	shim := filepath.Join(filepath.Dir(file), "bin")
	real := ""
	for _, dir := range filepath.SplitList(envValue(env, "PATH")) {
		if dir == "" || filepath.Clean(dir) == filepath.Clean(shim) {
			continue
		}
		p := filepath.Join(dir, "gh")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			real = p
			break
		}
	}
	if real == "" {
		fmt.Fprintln(errw, "code-factory: gh isn't installed on this worker")
		return 1
	}
	tok, err := Token(context.Background(), file, time.Now())
	if err != nil {
		fmt.Fprintln(errw, "gh: no GitHub access for this job:", err)
		return 1
	}
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if k != "GH_TOKEN" && k != "GITHUB_TOKEN" {
			out = append(out, kv)
		}
	}
	err = syscall.Exec(real, append([]string{"gh"}, args...), append(out, "GH_TOKEN="+tok))
	fmt.Fprintln(errw, "code-factory: running gh:", err)
	return 1
}

func envValue(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v
		}
	}
	return ""
}
