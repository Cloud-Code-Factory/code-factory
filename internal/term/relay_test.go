package term

import (
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// relayFiles gives cmd, a TestRelayPTY with CF_RELAY_LEAVES=1, the two pipes its relay ends by, as files 3 and 4: one
// that says the test is over once its other end closes, and one the relay holds open until it is gone. When the test
// ends it closes the first and waits for the second, so no relay outlives it.
func relayFiles(t *testing.T) (files []*os.File) {
	t.Helper()
	over, end, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	gone, alive, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, f := range []*os.File{over, end, alive} {
			_ = f.Close()
		}
		_ = gone.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := gone.Read(make([]byte, 1)); err != io.EOF {
			t.Errorf("a relay is still running after the test: %v", err)
		}
		_ = gone.Close()
	})
	return []*os.File{over, alive}
}

// inheritedRelayFiles is relayFiles' in the process given them, kept from the programs it starts.
func inheritedRelayFiles() []*os.File {
	syscall.CloseOnExec(3)
	syscall.CloseOnExec(4)
	return []*os.File{os.NewFile(3, "over"), os.NewFile(4, "alive")}
}

// relayLeaving runs this process again, with env added, in a session of its own on this one's terminal: killed, this one
// leaves it running, as a worker's sshd keeps a session's programs when the connection drops without a word. It ends
// with the test (relayFiles).
func relayLeaving(env string) {
	cmd := exec.Command(os.Args[0], os.Args[1:]...)
	cmd.Env = append(os.Environ(), env)
	cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
	cmd.ExtraFiles = inheritedRelayFiles()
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
