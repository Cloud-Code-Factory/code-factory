//go:build unix

package sessions

import "syscall"

// execve becomes the command; a variable so a test can see what RunLaunch would exec.
var execve = func(bin string, argv, env []string) error { return syscall.Exec(bin, argv, env) }
