package term

import (
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/creack/pty"
)

// relayLeaving runs this process again, with env added, in a session of its own on this one's terminal: killed, this one
// leaves it running, as a worker's sshd keeps a session's programs when the connection drops without a word.
func relayLeaving(env string) {
	cmd := exec.Command(os.Args[0], os.Args[1:]...)
	cmd.Env = append(os.Environ(), env)
	cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	if err := cmd.Start(); err != nil {
		os.Exit(255)
	}
	go func() {
		for range resized {
			_ = cmd.Process.Signal(syscall.SIGWINCH)
		}
	}()
	_ = cmd.Wait()
}

// relayPTY runs script in a shell on a terminal of its own, copied to and from this process's, as ssh -tt does: the
// far terminal is given this one's size at the start and on each SIGWINCH, and its programs hear only of a change.
func relayPTY(script string) {
	cmd := exec.Command("sh", "-c", script)
	size, err := pty.GetsizeFull(os.Stdin)
	if err != nil {
		os.Exit(255)
	}
	far, err := pty.StartWithSize(cmd, size)
	if err != nil {
		os.Exit(255)
	}
	raw := exec.Command("stty", "raw", "-echo")
	raw.Stdin = os.Stdin
	_ = raw.Run()
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	go func() {
		for range resized {
			_ = pty.InheritSize(os.Stdin, far)
		}
	}()
	go func() { _, _ = io.Copy(far, os.Stdin) }()
	_, _ = io.Copy(os.Stdout, far)
	_ = cmd.Wait()
}
