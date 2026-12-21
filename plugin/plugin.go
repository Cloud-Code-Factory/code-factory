// Package plugin is code-factory's Claude Code plugin, embedded in the binary: its manifest, skills and scripts.
// Startup writes it out to a folder of its version under the state folder, and the jobs' sessions get that folder
// (ADR 0002).
package plugin

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// files are the plugin's folders. The tests in them are left out when it is written out (included).
//
//go:embed .claude-plugin skills scripts package.json
var files embed.FS

// packageJSON is the plugin's package.json: its engines.node is the node its scripts need (NodeMinimum). It is written
// out with the plugin, where the skills' needs-node.sh reads it.
//
//go:embed package.json
var packageJSON []byte

// source is what is written out: the embedded plugin, or other contents in a test.
var source fs.FS = files

// Dev is the version of a build that -ldflags gave none: its plugin's contents change without the version changing.
const Dev = "dev"

// unversioned says whether a version doesn't pin its plugin's contents: a Dev build's, and a build from a dirty tree
// (git describe's -dirty). Such a build's folder is named by a hash of the contents as well (dev-<hash>), so a rebuild
// with other contents gets a new folder rather than changing the one a live job runs with.
func unversioned(version string) bool { return version == Dev || strings.HasSuffix(version, "-dirty") }

// tmpPrefix starts the temporary folders a write-out fills before renaming them into place: never a version's name.
const tmpPrefix = ".tmp-"

// manifest is the file that makes a folder a plugin.
const manifest = ".claude-plugin/plugin.json"

// included says whether the embedded file or folder at name is written out: not tests, their data, or Go files.
func included(name string, dir bool) bool {
	base := path.Base(name)
	if dir {
		return base != "testdata" && base != "tests" && base != "node_modules"
	}
	return !strings.HasSuffix(base, ".test.ts") && !strings.HasSuffix(base, ".test.mjs") && !strings.HasSuffix(base, ".go")
}

// Root is the folder the versions are written to: <stateDir>/plugin.
func Root(stateDir string) string { return filepath.Join(stateDir, "plugin") }

// WriteOut writes the embedded plugin to <stateDir>/plugin/<version> and returns that folder, as an absolute path.
// A Dev or dirty build's folder is <version>-<hash of the contents>. A folder already complete is left alone: running
// jobs use it. The write goes to a temporary folder beside it, renamed into place once complete, so a crash part-way
// never leaves a plugin a later start would trust.
func WriteOut(stateDir, version string) (string, error) {
	dst, err := Folder(stateDir, version)
	if err != nil {
		return "", err
	}
	root, name := filepath.Dir(dst), filepath.Base(dst)
	if complete(dst) {
		return dst, nil
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(root, tmpPrefix+name+"-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp) // gone once renamed; what's left of a failed write otherwise
	if err := os.Chmod(tmp, 0o755); err != nil {
		return "", err
	}
	if err := write(tmp); err != nil {
		return "", err
	}
	// What's at dst is a half-written folder: move it aside, then put this one there.
	if _, err := os.Lstat(dst); err == nil {
		old, err := os.MkdirTemp(root, tmpPrefix+"old-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(old)
		if err := os.Rename(dst, filepath.Join(old, name)); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		if complete(dst) { // another code-factory starting at the same moment wrote it first
			return dst, nil
		}
		return "", err
	}
	return dst, nil
}

// Folder is the absolute path of the folder WriteOut writes a version's plugin to: <stateDir>/plugin/<version>, or
// <stateDir>/plugin/<version>-<hash of the contents> for a Dev or dirty build.
func Folder(stateDir, version string) (string, error) {
	if version == "" || version == "." || version == ".." || strings.ContainsAny(version, `/\`) ||
		strings.HasPrefix(version, tmpPrefix) {
		return "", fmt.Errorf("plugin: %q isn't a version", version)
	}
	name := version
	if unversioned(version) {
		h, err := contentHash()
		if err != nil {
			return "", err
		}
		name = version + "-" + h
	}
	stateDir, err := filepath.Abs(stateDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(Root(stateDir), name), nil
}

// complete says whether dir is a written plugin: a temporary folder is never renamed to a version's name unfinished.
func complete(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(manifest)))
	return err == nil && info.Mode().IsRegular()
}

// walk calls fn for each file and folder of source that is written out, skipping what included leaves out.
func walk(fn func(name string, d fs.DirEntry) error) error {
	return fs.WalkDir(source, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if !included(name, d.IsDir()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		return fn(name, d)
	})
}

// contentHash is a short hash of what is written out: each file's name, mode and contents, in WalkDir's fixed order.
func contentHash() (string, error) {
	h := sha256.New()
	err := walk(func(name string, d fs.DirEntry) error {
		if d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%o\x00%d\x00", name, fileMode(name), len(b))
		h.Write(b)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// fileMode is the mode a file is written with. Scripts are executable, as the plugin runs them.
func fileMode(name string) os.FileMode {
	if strings.HasPrefix(name, "scripts/") && path.Ext(name) != ".md" {
		return 0o755
	}
	return 0o644
}

// write copies the embedded plugin into dir. Scripts are executable, as the plugin runs them.
func write(dir string) error {
	return walk(func(name string, d fs.DirEntry) error {
		out := filepath.Join(dir, filepath.FromSlash(name))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		b, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		return os.WriteFile(out, b, fileMode(name))
	})
}

// Clean deletes the other versions' folders under <stateDir>/plugin, and temporary folders left by an interrupted
// write. It keeps current (this version's) and every folder in inUse: the plugin folders live jobs' sessions run with.
// Paths are compared absolute and cleaned, so a relative state folder still keeps a live job's folder.
func Clean(stateDir, current string, inUse []string) error {
	stateDir, err := filepath.Abs(stateDir)
	if err != nil {
		return err
	}
	root := Root(stateDir)
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var keep []string
	for _, p := range append([]string{current}, inUse...) {
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			keep = append(keep, abs) // Abs cleans
		}
	}
	var errs []error
	for _, e := range entries {
		p := filepath.Join(root, e.Name())
		if slices.Contains(keep, p) {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
