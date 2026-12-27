package testwatch

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// processes is this user's running processes, with their args if those are asked for.
func processes(withArgs bool) ([]process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var all []process
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join("/proc", e.Name())
		fi, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
			continue
		}
		f, err := stat(pid)
		if err != nil || f[0] == "Z" || f[0] == "X" {
			continue
		}
		p := process{pid: pid, start: f[19]}
		p.ppid, _ = strconv.Atoi(f[1])
		if cwd, err := os.Readlink(filepath.Join(dir, "cwd")); err == nil {
			p.dir = strings.TrimSuffix(cwd, " (deleted)")
		}
		if withArgs {
			args, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
			env, _ := os.ReadFile(filepath.Join(dir, "environ"))
			p.args = append(append([]byte{0}, args...), env...)
		}
		all = append(all, p)
	}
	return all, nil
}

// stat is the fields of /proc/<pid>/stat after the program's name, which can hold spaces: its state, its parent, and
// so on.
func stat(pid int) ([]string, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return nil, err
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 20 {
		return nil, fmt.Errorf("/proc/%d/stat: %q", pid, s)
	}
	return f, nil
}

// started is when the process pid started: the boot, and the time since it.
func started(pid int) (string, error) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	f, err := stat(pid)
	if err != nil {
		return "", err
	}
	return trimmed(boot) + ":" + f[19], nil
}

// place is where pids mean what they do here: the PID namespace. A container's processes are in one of its own.
func place() (string, error) { return os.Readlink("/proc/self/ns/pid") }
