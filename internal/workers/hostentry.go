package workers

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/Cloud-Code-Factory/code-factory/internal/config"
)

// workerKnownHosts, with .<alias>, is where the confirmed host key of a worker added by its address is kept, in
// code-factory's folder.
const workerKnownHosts = "worker_known_hosts"

// HostEntry is a worker's Host entry in code-factory's ssh config file: a cloud worker's, or that of one added by its
// address.
type HostEntry struct {
	Alias, HostName, User string
	Port                  int // 0: 22
	// Key is the cloud-worker key's path, offered only with the certificate beside it (cloudCertPath). "" is a worker added
	// by its address: the operator's own keys and agent, as their ssh config has them, and the connection made to HostName
	// itself.
	Key        string
	KnownHosts string // its known hosts file's path
	// HostKeys are the only keys its host may have, each as config.HostKey gives it: WriteSSHConfig writes them to
	// KnownHosts. None: the first connection takes its key.
	HostKeys []string
}

// HostEntriesOf are the Host entries of the config's workers that aren't in the operator's ssh config, with the
// cloud-worker key and known hosts in dir.
func HostEntriesOf(cfg *config.Config, dir string) []HostEntry {
	var out []HostEntry
	for _, w := range cfg.WorkerList() {
		if e, ok := hostEntry(w, dir); ok {
			out = append(out, e)
		}
	}
	return out
}

func hostEntry(w config.Worker, dir string) (HostEntry, bool) {
	switch {
	case w.Cloud != nil:
		c, known := w.Cloud, cloudKnownHosts
		if len(c.HostKeys) > 0 {
			known += "." + w.Alias
		}
		return HostEntry{Alias: w.Alias, HostName: c.Host, User: c.User, Port: c.Port,
			Key: filepath.Join(dir, CloudKeyName), KnownHosts: filepath.Join(dir, known), HostKeys: c.HostKeys}, true
	case w.Address != nil:
		a := w.Address
		return HostEntry{Alias: w.Alias, HostName: a.Host, User: a.User, Port: a.Port,
			KnownHosts: filepath.Join(dir, workerKnownHosts+"."+w.Alias), HostKeys: []string{a.HostKey}}, true
	}
	return HostEntry{}, false
}

// entry is h's Host block. Its words were checked when the config took them (config.CheckCloudWorkerName,
// config.CheckWorkerName, and its host and user); the paths are checked as an Include's are.
func (h HostEntry) entry() (string, error) {
	for _, p := range []string{h.Key, h.KnownHosts} {
		if err := checkInclude(p); err != nil {
			return "", err
		}
	}
	if strings.ContainsAny(h.Alias+h.HostName+h.User, " \t\r\n\"*?!%$#") {
		return "", fmt.Errorf("can't write worker %q in an ssh config", h.Alias)
	}
	if h.Key == "" && len(h.HostKeys) == 0 {
		return "", fmt.Errorf("worker %s has no confirmed host key", h.Alias)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Host %s\n  HostName %s\n  User %s\n", h.Alias, h.HostName, h.User)
	// Always given: an included Host * Port would otherwise apply.
	port := h.Port
	if port == 0 {
		port = 22
	}
	fmt.Fprintf(&b, "  Port %d\n", port)
	if h.Key != "" {
		// PubkeyAcceptedAlgorithms: ssh offers a certificate's key by itself too, when the host refuses the certificate or
		// there is none, and the host would then ask for the key to be approved. The comment names the certificate, so a
		// renewed one has a shared connection of its own (controlPath).
		// CertificateFile is a link to the key (cloudCertKey), which ssh reads the certificate beside, as its .pub: given the
		// certificate's own file, ssh refused it as "invalid format".
		fmt.Fprintf(&b, "  IdentityFile \"%s\"\n  CertificateFile \"%s\"\n  # certificate %s\n  IdentitiesOnly yes\n"+
			"  PubkeyAcceptedAlgorithms %s\n  KexAlgorithms %s\n", h.Key, cloudCertKey(h.Key), fileID(cloudCertPath(h.Key)), ssh.CertAlgoED25519v01, cloudKex)
	} else {
		// Reached as its host key was read: at the address itself, asking for that kind of key, whatever an included
		// Host * says.
		fmt.Fprintf(&b, "  ProxyCommand none\n  CanonicalizeHostname no\n  HostKeyAlgorithms %s\n", algorithmsFor(h.HostKeys[0]))
	}
	fmt.Fprintf(&b, "  UserKnownHostsFile \"%s\"\n", h.KnownHosts)
	if len(h.HostKeys) == 0 {
		b.WriteString("  StrictHostKeyChecking accept-new\n")
		return b.String(), nil
	}
	for _, k := range h.HostKeys { // ssh skips it: for ownEntry
		fmt.Fprintf(&b, "  # %s\n", k)
	}
	// Its own file is the only word on its keys: not the system's file, a command, DNS, or the host itself, which could
	// add keys to the file once connected (UpdateHostKeys), and at a localhost address (a forwarded port) it is still
	// checked. Each is given, or an included Host * could turn it on.
	fmt.Fprintf(&b, "  HostKeyAlias %s\n  GlobalKnownHostsFile none\n  KnownHostsCommand none\n  VerifyHostKeyDNS no\n"+
		"  UpdateHostKeys no\n  NoHostAuthenticationForLocalhost no\n  StrictHostKeyChecking yes\n", h.hostKeyAlias())
	return b.String(), nil
}

// ownEntry is the text of alias's Host entry in the ssh config file at path, "" when it has none.
func ownEntry(path, alias string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "" // nor can ssh read it
	}
	_, entry, ok := strings.Cut("\n"+string(b), "\nHost "+alias+"\n")
	if !ok {
		return ""
	}
	entry, _, _ = strings.Cut(entry, "\nHost ") // WriteSSHConfig ends the last with one too
	return "Host " + alias + "\n" + entry
}

// algorithmsFor are the host key algorithms a host with key signs with: its type, but for RSA the current ones.
func algorithmsFor(key string) string {
	kind, _, _ := strings.Cut(key, " ")
	if kind == ssh.KeyAlgoRSA {
		return ssh.KeyAlgoRSASHA512 + "," + ssh.KeyAlgoRSASHA256
	}
	return kind
}

// hostKeyAlias is the name h's host keys are kept under: the worker's, whatever its host and port are.
func (h HostEntry) hostKeyAlias() string { return "code-factory-" + h.Alias }

// writeHostKeys writes the known hosts file of a worker whose host keys are named.
func (h HostEntry) writeHostKeys() error {
	if len(h.HostKeys) == 0 {
		return nil
	}
	var b strings.Builder
	for _, k := range h.HostKeys {
		key, err := config.HostKey(k)
		if err != nil {
			return fmt.Errorf("worker %s: %w", h.Alias, err)
		}
		fmt.Fprintf(&b, "%s %s\n", h.hostKeyAlias(), key)
	}
	return replaceFile(h.KnownHosts, b.String())
}

// ownKnownHosts is the name of a known hosts file of one worker's own (writeHostKeys): never the one cloud workers with no
// named key share, nor a file replaceFile is still writing, whose name goes on after another dot.
var ownKnownHosts = regexp.MustCompile(`^(` + cloudKnownHosts + `|` + workerKnownHosts + `)\.[a-z0-9-]+$`)

// dropHostKeys removes the known hosts files in dir of workers that are gone: those none of hosts has.
func dropHostKeys(dir string, hosts []HostEntry) error {
	keep := map[string]bool{}
	for _, h := range hosts {
		keep[h.KnownHosts] = true
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		path := filepath.Join(dir, f.Name())
		if ownKnownHosts.MatchString(f.Name()) && !keep[path] {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}
