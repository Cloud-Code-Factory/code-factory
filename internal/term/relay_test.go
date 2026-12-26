package term

import (
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/creack/pty"
)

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
