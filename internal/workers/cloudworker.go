package workers

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// Cloud workers (ADR 0013): workers Code Factory Cloud runs for the operator, reached over SSH like any other
// worker, with a key of code-factory's own and a Host entry in code-factory's own ssh config file.

const (
	// CloudKeyName is the cloud-worker SSH key in code-factory's folder: made once, owner-only, with no passphrase,
	// so BatchMode connections never wait on one. Its public half (CloudKeyName.pub) is what Code Factory Cloud gets.
	CloudKeyName = "cloud_worker_key"
	// cloudKnownHosts is where cloud workers' host keys are kept, in code-factory's folder: the first connection to a
	// cloud worker takes its key (accept-new), and later ones must match it. One whose host keys Code Factory Cloud names
	// has a file of its own instead, cloudKnownHosts.<alias>, holding just those.
	cloudKnownHosts = "cloud_known_hosts"
)

// cloudKeyMu makes CloudKey one at a time: two adds at once on a Mac with no key yet would otherwise race, the
// loser finding the winner's key before its public half was written.
var cloudKeyMu sync.Mutex

// CloudKey is the public half of the cloud-worker key in dir, one authorized_keys line, making the key first when
// there is none.
func CloudKey(dir string) (string, error) {
	cloudKeyMu.Lock()
	defer cloudKeyMu.Unlock()
	path := filepath.Join(dir, CloudKeyName)
	if pub, err := os.ReadFile(path + ".pub"); err == nil {
		if _, err := os.Stat(path); err == nil {
			return strings.TrimSpace(string(pub)), nil
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	pubKey, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	block, err := ssh.MarshalPrivateKey(key, "code-factory cloud workers")
	if err != nil {
		return "", err
	}
	sshPub, err := ssh.NewPublicKey(pubKey)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " code-factory cloud workers"
	// O_EXCL: another code-factory on this folder making one at once makes one key; the loser reads the winner's.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		pub, rerr := os.ReadFile(path + ".pub")
		if rerr != nil {
			return "", fmt.Errorf("the cloud-worker key %s has no public half beside it: remove it to make a new one", path)
		}
		return strings.TrimSpace(string(pub)), nil
	}
	if err != nil {
		return "", err
	}
	if err := pem.Encode(f, block); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	if err := os.WriteFile(path+".pub", []byte(line+"\n"), 0o600); err != nil {
		os.Remove(path)
		return "", err
	}
	return line, nil
}

// CloudHost is a cloud worker's Host entry in code-factory's ssh config file.
type CloudHost struct {
	Alias, HostName, User string
	Port                  int    // 0: 22
	Key                   string // the cloud-worker key's path
	KnownHosts            string // its known hosts file's path
	// HostKeys are the only keys its host may have, each as config.HostKey gives it: WriteSSHConfig writes them to
	// KnownHosts. None: the first connection takes its key.
	HostKeys []string
}

// CloudHostsOf are the config's cloud workers' Host entries, with the cloud-worker key and known hosts in dir.
func CloudHostsOf(cfg *config.Config, dir string) []CloudHost {
	var out []CloudHost
	for _, w := range cfg.WorkerList() {
		if c := w.Cloud; c != nil {
			known := cloudKnownHosts
			if len(c.HostKeys) > 0 {
				known += "." + w.Alias
			}
			out = append(out, CloudHost{Alias: w.Alias, HostName: c.Host, User: c.User, Port: c.Port,
				Key: filepath.Join(dir, CloudKeyName), KnownHosts: filepath.Join(dir, known), HostKeys: c.HostKeys})
		}
	}
	return out
}

// entry is h's Host block. Its words were checked when the config took them (config.CheckCloudWorkerName and its
// host and user); the paths are checked as an Include's are.
func (h CloudHost) entry() (string, error) {
	for _, p := range []string{h.Key, h.KnownHosts} {
		if err := checkInclude(p); err != nil {
			return "", err
		}
	}
	if strings.ContainsAny(h.Alias+h.HostName+h.User, " \t\r\n\"*?!") {
		return "", fmt.Errorf("can't write cloud worker %q in an ssh config", h.Alias)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Host %s\n  HostName %s\n  User %s\n", h.Alias, h.HostName, h.User)
	// Always given: an included Host * Port would otherwise apply.
	port := h.Port
	if port == 0 {
		port = 22
	}
	fmt.Fprintf(&b, "  Port %d\n", port)
	fmt.Fprintf(&b, "  IdentityFile \"%s\"\n  IdentitiesOnly yes\n  UserKnownHostsFile \"%s\"\n", h.Key, h.KnownHosts)
	if len(h.HostKeys) == 0 {
		b.WriteString("  StrictHostKeyChecking accept-new\n")
		return b.String(), nil
	}
	// Its own file is the only word on its keys: not the system's file, a command, DNS, or the host itself, which could
	// add keys to the file once connected (UpdateHostKeys). Each is given, or an included Host * could turn it on.
	fmt.Fprintf(&b, "  HostKeyAlias %s\n  GlobalKnownHostsFile none\n  KnownHostsCommand none\n  VerifyHostKeyDNS no\n"+
		"  UpdateHostKeys no\n  StrictHostKeyChecking yes\n", h.hostKeyAlias())
	return b.String(), nil
}

// hostKeyAlias is the name h's host keys are kept under: the worker's, whatever its host and port are.
func (h CloudHost) hostKeyAlias() string { return "code-factory-" + h.Alias }

// writeHostKeys writes the known hosts file of a worker whose host keys are named.
func (h CloudHost) writeHostKeys() error {
	if len(h.HostKeys) == 0 {
		return nil
	}
	var b strings.Builder
	for _, k := range h.HostKeys {
		key, err := config.HostKey(k)
		if err != nil {
			return fmt.Errorf("cloud worker %s: %w", h.Alias, err)
		}
		fmt.Fprintf(&b, "%s %s\n", h.hostKeyAlias(), key)
	}
	return replaceFile(h.KnownHosts, b.String())
}
