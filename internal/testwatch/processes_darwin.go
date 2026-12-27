package testwatch

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// zombie is a process's state (SZOMB) once it has ended and its parent hasn't noticed.
const zombie = 5

// processes is this user's running processes.
func processes() ([]process, error) {
	infos, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, err
	}
	var all []process
	for _, k := range infos {
		if k.Proc.P_stat == zombie {
			continue
		}
		p := process{pid: int(k.Proc.P_pid), ppid: int(k.Eproc.Ppid), start: startTime(&k)}
		// How many arguments there are, the program's path, then the arguments and the environment.
		p.args, _ = unix.SysctlRaw("kern.procargs2", p.pid)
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
