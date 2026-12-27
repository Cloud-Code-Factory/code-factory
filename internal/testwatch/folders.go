package testwatch

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// recordFile, in a run's folder, says which process the run is: its pid and when it started.
const recordFile = "run"

// Record writes in folder that it belongs to the run of the process pid, for SweepFolders.
func Record(folder string, pid int) error {
	start, err := startOf(pid)
	if err != nil {
		return err
	}
	if start == "" {
		return syscall.ESRCH
	}
	return os.WriteFile(filepath.Join(folder, recordFile), []byte(strconv.Itoa(pid)+" "+start+"\n"), 0o600)
}

// SweepFolders removes the run folders matching pattern whose run is gone: the process its record names has ended, and
// no other has the folder as its TMPDIR (a go test can outlive the shell it ran from). A folder with no record is kept,
// as is one whose run may be alive.
func SweepFolders(pattern string) error {
	folders, err := filepath.Glob(pattern)
	if err != nil {
		return err
	}
	var dead []string
	for _, folder := range folders {
		fi, err := os.Lstat(folder)
		if err != nil || !fi.IsDir() {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
			continue
		}
		if over(folder) {
			dead = append(dead, folder)
		}
	}
	if len(dead) == 0 {
		return nil
	}
	all, err := processes()
	if err != nil {
		return err
	}
	for _, folder := range dead {
		used := false
		for _, p := range all {
			used = used || p.has("TMPDIR="+folder)
		}
		if !used {
			remove(folder)
		}
	}
	return nil
}

// remove removes folder, its record last: one that can't be removed whole keeps it, for a later sweep to try again.
func remove(folder string) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() == recordFile {
			continue
		}
		if err := os.RemoveAll(filepath.Join(folder, e.Name())); err != nil {
			return
		}
	}
	_ = os.RemoveAll(folder)
}

// over says whether the process folder's record names has surely ended.
func over(folder string) bool {
	b, err := os.ReadFile(filepath.Join(folder, recordFile))
	if err != nil {
		return false
	}
	name, was, ok := strings.Cut(trimmed(b), " ")
	pid, err := strconv.Atoi(name)
	if !ok || err != nil || pid <= 0 || was == "" {
		return false
	}
	now, err := startOf(pid)
	return err == nil && now != was
}
