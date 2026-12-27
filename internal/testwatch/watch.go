// Package testwatch ends what a test binary started once the binary is gone, however it went (Start), and removes the
// folders of make test-go runs that are gone (SweepFolders).
//
// A test's cleanups end its consoles and tmux servers, but a binary that is killed, interrupted or timed out runs none
// of them, and what it leaves goes on polling and logging until the disk is full.
package testwatch

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// markEnv is in the environment of everything a watched test binary starts, naming the binary: tmux servers and
// programs that left their parent have it too, and it is there whatever became of their sockets and folders.
const markEnv = "CODE_FACTORY_TEST_BINARY"

// watcherArg, as its first argument, makes a test binary the watcher of the mark that is its second.
const watcherArg = "code-factory-test-watcher"

// grace is how long a process has between being asked to end and being killed: tmux removes its socket as it ends.
const grace = time.Second

// A test binary run as a watcher (Start) is only that: it never gets to its tests.
func init() {
	if len(os.Args) == 3 && os.Args[1] == watcherArg {
		watch(os.Args[2])
		os.Exit(0)
	}
}

var (
	once     sync.Once
	startErr error
	watcher  int
	// held is the end of the watcher's pipe that only this process has: the system closes it when this process ends.
	held *os.File
)

// Start starts this test binary's watcher, once: a process that, when the binary has ended, ends everything the binary
// started from now on that still runs, then exits. A test calls it before it starts a console or a tmux server
// (testenv.RequireTmux does).
func Start() error {
	once.Do(func() { startErr = start() })
	return startErr
}

// Pid is the watcher's process, 0 before Start.
func Pid() int { return watcher }

func start() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	mark := strconv.Itoa(os.Getpid()) + "-" + hex.EncodeToString(id)
	r, w, err := os.Pipe() // closed in every program started from here, so none holds the watcher back
	if err != nil {
		return err
	}
	defer r.Close()
	// Its stdout and stderr are /dev/null, as go test waits for whatever has the binary's own. The session of its own
	// keeps Ctrl-C, and a terminal that closes, from it.
	cmd := exec.Command(self, watcherArg, mark)
	cmd.Dir = "/"
	cmd.Stdin = r
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		w.Close()
		return err
	}
	held, watcher = w, cmd.Process.Pid
	return os.Setenv(markEnv, mark)
}

// watch waits for the test binary to end, then ends what it left.
func watch(mark string) {
	signal.Ignore(syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	_, _ = io.Copy(io.Discard, os.Stdin)
	end(mark)
}

// process is one of this user's processes, as it is listed.
type process struct {
	pid, ppid int
	start     string // when it started: with pid, it names one process though pids are used again
	// args is its arguments and its environment as it was started with, each after a NUL and the last before one. The
	// environment is missing for macOS's own programs (sh, sleep), which don't show it.
	args []byte
}

func (p process) has(word string) bool { return bytes.Contains(p.args, []byte("\x00"+word+"\x00")) }

// end asks every process of mark's to end, and kills those still there after grace, until none is left. It gives up
// after 30 s.
func end(mark string) {
	known := map[int]string{}
	asked := map[int]time.Time{}
	// Two looks in a row that find nothing: a process can start another as it is looked for.
	for quiet, deadline := 0, time.Now().Add(30*time.Second); quiet < 2 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		all, err := processes()
		if err != nil {
			continue
		}
		left := marked(all, mark, known)
		if len(left) == 0 {
			quiet++
			continue
		}
		quiet = 0
		for _, p := range left {
			at, again := asked[p.pid]
			switch {
			case !again:
				asked[p.pid] = time.Now()
				_ = syscall.Kill(p.pid, syscall.SIGTERM)
			case time.Since(at) > grace:
				_ = syscall.Kill(p.pid, syscall.SIGKILL)
			}
		}
	}
}

// marked is the processes in all that are mark's: those with it in their environment, those known from an earlier
// look, and, as macOS doesn't show every program's environment, all that these started and all in a session one of
// them leads, as a tmux pane's shell does. It adds them to known. Watchers are never among them: each ends by itself.
func marked(all []process, mark string, known map[int]string) []process {
	in := map[int]bool{}
	var left []process
	for more := true; more; {
		more = false
		for _, p := range all {
			if in[p.pid] || p.pid == os.Getpid() || p.has(watcherArg) {
				continue
			}
			ours := known[p.pid] == p.start || p.has(markEnv+"="+mark) || in[p.ppid]
			if !ours {
				sid, err := unix.Getsid(p.pid)
				ours = err == nil && in[sid]
			}
			if ours {
				in[p.pid], more = true, true
				known[p.pid] = p.start
				left = append(left, p)
			}
		}
	}
	return left
}

// Running says whether pid is a running process of this user's. One that has ended and waits for its parent to notice
// isn't.
func Running(pid int) bool {
	all, err := processes()
	if err != nil {
		return syscall.Kill(pid, 0) == nil
	}
	for _, p := range all {
		if p.pid == pid {
			return true
		}
	}
	return false
}

// startOf is when the process pid started, and "" when there is none. An error means it can't be told.
func startOf(pid int) (string, error) {
	if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
		return "", nil
	}
	return started(pid)
}

func trimmed(b []byte) string { return strings.TrimSpace(string(b)) }
