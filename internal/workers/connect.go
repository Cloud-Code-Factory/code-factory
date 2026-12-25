package workers

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Adding a worker by its address (ADR 0007): its host key is read and shown to the operator (ReadHostKey), and once they
// confirm it, a first connection held to that key says whether the machine takes the operator's key and is one
// code-factory runs on (Connector.Try). Nothing is saved before both.

// ConnectProblem is why a machine couldn't be added by its address.
type ConnectProblem string

const (
	NoAnswer       ConnectProblem = "no-answer"        // nothing answered at its address and port
	KeyRefused     ConnectProblem = "key-refused"      // it took none of the operator's keys
	HostKeyChanged ConnectProblem = "host-key-changed" // it has another host key than the one confirmed
	Unsupported    ConnectProblem = "unsupported"      // an OS or CPU code-factory doesn't run on
	ConnectFailed  ConnectProblem = "failed"           // anything else
)

// ConnectError is a ConnectProblem as the operator reads it.
type ConnectError struct {
	Problem ConnectProblem
	Msg     string
	// Commands are what the operator runs on the Mac to fix it, in order: with KeyRefused.
	Commands []string
}

func (e ConnectError) Error() string { return e.Msg }

// hostKeyTimeout bounds reading a machine's host key.
const hostKeyTimeout = 10 * time.Second

// hostKeyAlgorithms are the host keys asked for, the first the machine has being the one it shows: ssh's own order.
var hostKeyAlgorithms = []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}

// ReadHostKey is the host key the machine at a shows, as config.HostKey gives it, and its fingerprint as ssh-keygen -l
// prints it. The connection ends there: the machine is sent no user name and no key. The error is a ConnectError.
func ReadHostKey(ctx context.Context, a config.WorkerAddress) (key, fingerprint string, err error) {
	ctx, cancel := context.WithTimeout(ctx, hostKeyTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(a.Host, strconv.Itoa(port(a))))
	if err != nil {
		return "", "", ConnectError{Problem: NoAnswer, Msg: noAnswer(a, err)}
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	errRead := errors.New("read")
	var shown ssh.PublicKey
	_, _, _, err = ssh.NewClientConn(conn, a.Host, &ssh.ClientConfig{HostKeyAlgorithms: hostKeyAlgorithms,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			shown = k
			return errRead // ends the connection before anything of the operator's is sent
		}})
	if shown == nil {
		return "", "", ConnectError{Problem: ConnectFailed, Msg: fmt.Sprintf("Something answers at %s, but it showed no SSH host key (%v). "+
			"Check the port, and that it is the machine's SSH server.", place(a), err)}
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(shown))), ssh.FingerprintSHA256(shown), nil
}

func port(a config.WorkerAddress) int {
	if a.Port == 0 {
		return 22
	}
	return a.Port
}

// place is a's address and port in a sentence.
func place(a config.WorkerAddress) string { return fmt.Sprintf("%s, port %d", a.Host, port(a)) }

// noAnswer says why err kept the machine at a from answering.
func noAnswer(a config.WorkerAddress, err error) string {
	var dns *net.DNSError
	var why string
	switch {
	case errors.As(err, &dns) && !dns.IsTimeout:
		return fmt.Sprintf("No answer: the address %s couldn't be found. Check its spelling, or give the machine's IP address.", a.Host)
	case errors.Is(err, syscall.ECONNREFUSED):
		why = "the connection was refused. Check the port, and that SSH is on there (on a Mac, Remote Login)."
	default:
		why = "nothing came back. Check the address, and that the machine is on and on your network."
	}
	msg := fmt.Sprintf("No answer at %s: %s", place(a), why)
	if errors.Is(err, syscall.EHOSTUNREACH) && runtime.GOOS == "darwin" && onLocalNetwork(a.Host) {
		msg += " " + LocalNetworkNote
	}
	return msg
}

// connectingDir is where, in code-factory's folder, a machine that isn't a worker yet has its ssh config and confirmed
// host key, each in a folder with its name: the first connection uses them, and the commands that put the operator's key
// on the machine. They go once it is a worker, or at the next start.
const connectingDir = "connecting"

// Connector makes the first connection to a machine added by its address.
type Connector struct {
	SSH SSH // its Bin and Path
	// Dir is code-factory's folder, and Include the operator's ssh config file, as for WriteSSHConfig.
	Dir, Include string
}

// Clear removes what machines that never became workers left (connectingDir).
func (c Connector) Clear() error { return os.RemoveAll(filepath.Join(c.Dir, connectingDir)) }

// Done removes what the machine name had while it was being added.
func (c Connector) Done(name string) error {
	return os.RemoveAll(filepath.Join(c.Dir, connectingDir, name))
}

// connectScript prints what Try reads.
const connectScript = `echo "os $(uname -s)"
echo "arch $(uname -m)"
echo "cpus $(getconf _NPROCESSORS_ONLN 2>/dev/null)"
`

// connectTimeout bounds the first connection.
const connectTimeout = 30 * time.Second

// Try connects to the machine at a as the worker name would be, held to a's host key, with the operator's own keys and
// agent and no prompt, over a connection of its own that nothing else shares. It answers the OS, CPU and CPUs found; an
// error the operator can do something about is a ConnectError. name and a were checked (config.CheckWorkerName,
// CheckTarget).
func (c Connector) Try(ctx context.Context, name string, a config.WorkerAddress) (Readiness, error) {
	dir := filepath.Join(c.Dir, connectingDir, name)
	entry, _ := hostEntry(config.Worker{Alias: name, Address: &a}, dir)
	path, err := WriteSSHConfig(dir, c.Include, entry)
	if err != nil {
		return Readiness{}, err
	}
	s := SSH{Bin: c.SSH.Bin, Path: c.SSH.Path, Config: path}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	out, err := s.run(ctx, name, nil, func(ctx context.Context) *exec.Cmd { return s.cmd(ctx, name, connectScript, false, "") })
	if err != nil {
		return Readiness{}, s.connectError(ctx, name, a, err)
	}
	var r Readiness
	var osName, arch string
	for line := range strings.Lines(string(out)) {
		key, val, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch key {
		case "os":
			osName = val
		case "arch":
			arch = val
		case "cpus":
			r.CPUs, _ = strconv.Atoi(val)
		}
	}
	if r.OS = goOS(osName); r.OS == "" {
		return r, ConnectError{Problem: Unsupported, Msg: fmt.Sprintf("%s runs %s. Workers run macOS or Linux, so it wasn't added.", a.Host, orUnknown(osName))}
	}
	if r.Arch = goArch(arch); r.Arch == "" {
		return r, ConnectError{Problem: Unsupported, Msg: fmt.Sprintf("%s has the CPU %s. Workers have an amd64 or arm64 CPU, so it wasn't added.", a.Host, orUnknown(arch))}
	}
	return r, nil
}

// connectError is err, from the first connection to a, as a ConnectError.
func (s SSH) connectError(ctx context.Context, name string, a config.WorkerAddress, err error) error {
	if !IsUnreachable(err) {
		return ConnectError{Problem: ConnectFailed, Msg: fmt.Sprintf("%s let Code Factory in, but couldn't run a command: %v", a.Host, err)}
	}
	said := strings.TrimPrefix(err.Error(), "ssh "+name+": ")
	switch {
	case hostKeyChanged(said):
		return ConnectError{Problem: HostKeyChanged, Msg: fmt.Sprintf("The host key at %s isn't the one you confirmed%s. "+
			"Another machine may be answering there, so nothing was sent.", place(a), nowShows(said))}
	case strings.Contains(said, "Permission denied") || strings.Contains(said, "Too many authentication failures"):
		return ConnectError{Problem: KeyRefused, Commands: s.keyCommands(name),
			Msg: fmt.Sprintf("%s refused your SSH key for the user %s.", a.Host, a.User)}
	case strings.Contains(said, "connect to host") || strings.Contains(said, "Could not resolve hostname") || strings.HasSuffix(said, "no answer in time"):
		return ConnectError{Problem: NoAnswer, Msg: fmt.Sprintf("No answer at %s: %s", place(a), said)}
	}
	return ConnectError{Problem: ConnectFailed, Msg: fmt.Sprintf("Couldn't connect to %s: %s", place(a), said)}
}

// hostKeyChanged says whether ssh, checking strictly, said it found another host key than the one it was given, one of
// another type included.
func hostKeyChanged(said string) bool {
	return strings.Contains(said, "Host key verification failed") || strings.Contains(said, "REMOTE HOST IDENTIFICATION HAS CHANGED") ||
		strings.Contains(said, "no matching host key type found")
}

var fingerprint = regexp.MustCompile(`SHA256:[A-Za-z0-9+/]{43}`)

// nowShows is the fingerprint of the key the host has now, where ssh said it.
func nowShows(said string) string {
	if f := fingerprint.FindString(said); f != "" {
		return " (it is now " + f + ")"
	}
	return ""
}

// keyCommands are the commands that put the operator's key on the machine name, whose Host entry is in s.Config: an
// ssh-copy-id, which asks for the machine's password in the operator's terminal, after what makes the key when they have
// none. ssh-copy-id takes -F, so it is held to the confirmed host key.
func (s SSH) keyCommands(name string) []string {
	copyID := "ssh-copy-id -F " + shellWord(s.Config)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	files, only := s.identities(ctx, name)
	// The agent's keys first: ssh offers them with no passphrase to ask for, and ssh-copy-id copies them by itself.
	if !only && exec.CommandContext(ctx, "ssh-add", "-L").Run() == nil {
		return []string{copyID + " " + name}
	}
	exists := func(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }
	for _, f := range files {
		if exists(f) && exists(f+".pub") {
			return []string{copyID + " -i " + shellWord(f+".pub") + " " + name}
		}
	}
	for _, f := range files {
		if exists(f) { // a key whose public half is gone: ssh-keygen -t would offer to overwrite it
			pub := shellWord(f + ".pub")
			return []string{"ssh-keygen -y -f " + shellWord(f) + " > " + pub, copyID + " -i " + pub + " " + name}
		}
	}
	return []string{"ssh-keygen -t ed25519", copyID + " " + name}
}

// identities are the key files ssh offers name, there or not, and whether it offers no others (IdentitiesOnly).
func (s SSH) identities(ctx context.Context, name string) (files []string, only bool) {
	out, err := exec.CommandContext(ctx, s.bin(), "-F", s.Config, "-G", "--", name).Output()
	if err != nil {
		return nil, false
	}
	home, _ := os.UserHomeDir()
	for line := range strings.Lines(string(out)) {
		key, val, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch key {
		case "identityfile":
			if rest, ok := strings.CutPrefix(val, "~/"); ok {
				val = filepath.Join(home, rest)
			}
			if filepath.IsAbs(val) && !slices.Contains(files, val) {
				files = append(files, val)
			}
		case "identitiesonly":
			only = val == "yes"
		}
	}
	return files, only
}
