// Package testwatch ends what a test binary started once the binary is gone, however it went (Start), and removes the
// folders of make test-go runs that are gone (SweepFolders).
//
// A test's cleanups end its consoles and tmux servers, but a binary that is killed, interrupted or timed out runs none
// of them, and what it leaves goes on polling and logging until the disk is full.
package testwatch

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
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

// trackEvery is how often a watcher looks at what its test binary has running.
const trackEvery = 500 * time.Millisecond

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

// Folder is Start for a test of programs that lose the binary's mark and their parent on purpose: whatever has its working
// folder in dir when the binary ends is ended too.
func Folder(dir string) error {
	if err := Start(); err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	_, err = held.WriteString(real + "\n")
	return err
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

// watch waits for the test binary to end, then ends what it left. Until then it only notes what the binary has running,
// as a program can lose its parent later, and its folder: it ends nothing, as a test may be of something that should.
func watch(mark string) {
	signal.Ignore(syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	folders := make(chan string)
	go func() {
		defer close(folders)
		for in := bufio.NewScanner(os.Stdin); in.Scan(); {
			folders <- in.Text()
		}
	}()
	o := &owned{mark: mark, known: map[int]string{}}
	name, _, _ := strings.Cut(mark, "-")
	binary, _ := strconv.Atoi(name)
	var since string // when the binary started, so that its pid used again isn't taken for it
	look := time.NewTicker(trackEvery)
	defer look.Stop()
	for {
		select {
		case dir, more := <-folders:
			if !more {
				o.end()
				return
			}
			o.folders = append(o.folders, dir)
		case <-look.C:
			all, err := processes(false)
			if err != nil {
				continue
			}
			for _, p := range all {
				if p.pid == binary && (since == "" || since == p.start) {
					since = p.start
					o.in(all, binary)
				}
			}
		}
	}
}

// process is one of this user's processes, as it is listed.
type process struct {
	pid, ppid int
	start     string // when it started: with pid, it names one process though pids are used again
	// args is its arguments and its environment as it was started with, each after a NUL and the last before one. The
	// environment is missing for macOS's own programs (sh, sleep), which don't show it.
	args []byte
	dir  string // its working folder, where it can be told
}

func (p process) has(word string) bool { return bytes.Contains(p.args, []byte("\x00"+word+"\x00")) }

// owned is what one test binary started.
type owned struct {
	mark    string
	folders []string       // what works in these is the binary's too (Folder)
	known   map[int]string // the processes found so far: when each started, by pid
}

// end asks every process the binary left to end, and kills those still there after grace, until none is left. It gives up
// after 30 s.
func (o *owned) end() {
	asked := map[int]time.Time{}
	// Two looks in a row that find nothing: a process can start another as it is looked for.
	for quiet, deadline := 0, time.Now().Add(30*time.Second); quiet < 2 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		all, err := processes(true)
		if err != nil {
			continue
		}
		left := o.in(all, 0)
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

// in is the processes in all that are the binary's: those with its mark in their environment, those working in its
// folders, those known from an earlier look, and, as macOS doesn't show every program's environment, all that these
// started and all in a session one of them leads, as a tmux pane's shell does. While the binary runs, all it started is
// too: binary is its pid then, and 0 once it has ended. It adds them to known. Watchers are never among them: each ends
// by itself.
func (o *owned) in(all []process, binary int) []process {
	in := map[int]bool{}
	if binary != 0 {
		in[binary] = true
	}
	var left []process
	for more := true; more; {
		more = false
		for _, p := range all {
			if in[p.pid] || p.pid == os.Getpid() || p.has(watcherArg) {
				continue
			}
			ours := o.known[p.pid] == p.start || p.has(markEnv+"="+o.mark) || in[p.ppid] || p.worksIn(o.folders)
			if !ours {
				sid, err := unix.Getsid(p.pid)
				ours = err == nil && in[sid]
			}
			if ours {
				in[p.pid], more = true, true
				o.known[p.pid] = p.start
				left = append(left, p)
			}
		}
	}
	return left
}

// worksIn says whether p's working folder is in one of folders.
func (p process) worksIn(folders []string) bool {
	for _, f := range folders {
		if p.dir == f || strings.HasPrefix(p.dir, f+"/") {
			return true
		}
	}
	return false
}

// Running says whether pid is a running process of this user's. One that has ended and waits for its parent to notice
// isn't.
func Running(pid int) bool {
	all, err := processes(false)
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
