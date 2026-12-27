package testwatch

import (
	"bytes"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// zombie is a process's state (SZOMB) once it has ended and its parent hasn't noticed.
const zombie = 5

// processes is this user's running processes, with their args if those are asked for.
func processes(withArgs bool) ([]process, error) {
	infos, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, err
	}
	var all []process
	for _, k := range infos {
		if k.Proc.P_stat == zombie {
			continue
		}
		p := process{pid: int(k.Proc.P_pid), ppid: int(k.Eproc.Ppid), start: startTime(&k), dir: workingFolder(int(k.Proc.P_pid))}
		// How many arguments there are, the program's path, then the arguments and the environment.
		if withArgs {
			p.args, _ = unix.SysctlRaw("kern.procargs2", p.pid)
		}
		all = append(all, p)
	}
	return all, nil
}

func startTime(k *unix.KinfoProc) string {
	return fmt.Sprintf("%d.%06d", k.Proc.P_starttime.Sec, k.Proc.P_starttime.Usec)
}

// started is when the process pid started.
func started(pid int) (string, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return "", err
	}
	return startTime(k), nil
}

// workingFolder is the process pid's working folder, "" when it can't be told: libproc's proc_pidinfo with
// PROC_PIDVNODEPATHINFO, as lsof has it. The answer is two of a vnode's details and its path, the working folder's first.
func workingFolder(pid int) string {
	const (
		pidInfo, vnodePathInfo = 2, 9 // PROC_INFO_CALL_PIDINFO, PROC_PIDVNODEPATHINFO
		details, path          = 152, 1024
	)
	var info [2 * (details + path)]byte
	n, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, pidInfo, uintptr(pid), vnodePathInfo, 0, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if errno != 0 || int(n) != len(info) {
		return ""
	}
	folder, _, _ := bytes.Cut(info[details:details+path], []byte{0})
	return string(folder)
}

// place is where pids mean what they do here: all of the Mac. A Linux container's folders name another (processes_linux.go).
func place() (string, error) { return "mac", nil }
