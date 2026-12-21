// Package workerbin finds code-factory's own binary built for a worker's OS and CPU (ADR 0007), at this binary's
// version, so it can be copied to the worker before a job's session starts there.
//
// Where the builds are:
//   - macOS: the running binary itself. The release's app is universal (arm64 and amd64), so it serves either Mac; a
//     binary built for one CPU (make build, make app) serves only that one.
//   - Linux (amd64, arm64): built alongside the app and shipped in it, at
//     Code Factory.app/Contents/Resources/workers/linux-<arch>/code-factory (packaging/workers.sh). A terminal build
//     (make build) has them beside it, at bin/workers/linux-<arch>/code-factory.
//
// They're built together from one checkout at one version, so a build found beside the running binary is at its
// version. Each one found is checked for its OS and CPU (its ELF or Mach-O header) before it's offered.
package workerbin

import (
	"debug/elf"
	"debug/macho"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Supported are the OS/arch pairs a worker can be: GOOS/GOARCH.
var Supported = []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"}

// Path is the path of code-factory's binary for goos/goarch (Go's names: darwin or linux, amd64 or arm64), at the
// running binary's version, or an error saying it has none.
func Path(goos, goarch string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	// brew links the app's binary onto PATH: the builds are found beside the binary it links to.
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	return locate(self, goos, goarch)
}

// locate is Path for the running binary self.
func locate(self, goos, goarch string) (string, error) {
	platform := goos + "/" + goarch
	if !slices.Contains(Supported, platform) {
		return "", fmt.Errorf("%s isn't a supported worker platform (%v)", platform, Supported)
	}
	dir := filepath.Dir(self)
	name := filepath.Join("workers", goos+"-"+goarch, "code-factory")
	for _, p := range []string{
		self,
		filepath.Join(filepath.Dir(dir), "Resources", name), // in Code Factory.app
		filepath.Join(dir, name),                            // beside a terminal build
	} {
		if builtFor(p, goos, goarch) {
			return p, nil
		}
	}
	return "", fmt.Errorf("this Code Factory has no build for %s", platform)
}

// builtFor is whether the executable at path runs on goos/goarch: an ELF file for that CPU on Linux, a Mach-O file
// for that CPU (alone or among a universal binary's) on macOS.
func builtFor(path, goos, goarch string) bool {
	switch goos {
	case "linux":
		f, err := elf.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		want := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[goarch]
		return f.Class == elf.ELFCLASS64 && f.Machine == want
	case "darwin":
		want := map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64}[goarch]
		if fat, err := macho.OpenFat(path); err == nil {
			defer fat.Close()
			return slices.ContainsFunc(fat.Arches, func(a macho.FatArch) bool { return a.Cpu == want })
		}
		f, err := macho.Open(path)
		if err != nil {
			return false
		}
		defer f.Close()
		return f.Cpu == want
	}
	return false
}
