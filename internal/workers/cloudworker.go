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
