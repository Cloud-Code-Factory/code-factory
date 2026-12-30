//go:build unix

package sessions

import (
	"runtime"
	"syscall"
)

// execve becomes the command; a variable so a test can see what RunLaunch would exec.
var execve = func(bin string, argv, env []string) error { return syscall.Exec(bin, argv, env) }

// lowerPriority sets the nice value of what the caller then becomes (execve, on the same goroutine). On Linux the nice
// value is the calling thread's, and the process keeps that of the thread that called exec, so the goroutine stays on
// its thread from here on. On macOS it is the process's.
func lowerPriority(nice int) error {
	runtime.LockOSThread()
	return syscall.Setpriority(syscall.PRIO_PROCESS, 0, nice)
}
