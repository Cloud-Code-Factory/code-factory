package workers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
)

// A cloud worker lets this Mac in only with an OpenSSH certificate that carries a short-lived token from Code Factory
// Cloud (ADR 0013). The certificate is made here, signed by the cloud-worker key itself, and kept beside it. One does for
// every cloud worker of the account. It is renewed halfway through the token's life.

const (
	// cloudKex is the only key exchange a cloud worker's connection may use: a post-quantum one, which OpenSSH has from
	// 9.9. The host takes older ones too, so it is this end that insists.
	cloudKex = "mlkem768x25519-sha256"
	// cloudCertSpare is how long before its token ends a certificate counts as expired.
	cloudCertSpare = 5 * time.Second
	// cloudCertEvery is how often Watch looks at the certificate: so soon after the Mac wakes is one past halfway renewed.
	cloudCertEvery = 10 * time.Second
	// cloudCertTimeout bounds getting one.
	cloudCertTimeout = 20 * time.Second
	// After a failed try the next waits cloudCertRetry, doubled each time up to cloudCertRetryMax, or up to
	// cloudCertRetryNone while there is no certificate to go on with.
	cloudCertRetry     = 15 * time.Second
	cloudCertRetryNone = time.Minute
	cloudCertRetryMax  = 15 * time.Minute
)

// WhyOldSSH is why cloud workers can't be reached with an ssh that lacks cloudKex.
const WhyOldSSH = "this Mac's ssh is too old for cloud workers, which need its post-quantum key exchange (" + cloudKex +
	", in OpenSSH 9.9 and later): update macOS, then start Code Factory again"

// cloudCertKey is a link to the cloud-worker key at key, under the name whose .pub is the certificate (cloudCertPath).
func cloudCertKey(key string) string { return key + "-cert" }

// cloudCertPath is where the certificate for the cloud-worker key at key is.
func cloudCertPath(key string) string { return cloudCertKey(key) + ".pub" }

// linkCloudCertKey makes cloudCertKey, unless it is there. It is put in place in one step: the app and the CLI may both be
// making it.
func linkCloudCertKey(key string) error {
	link, to := cloudCertKey(key), filepath.Base(key)
	if has, err := os.Readlink(link); err == nil && has == to {
		return nil
	}
	made := fmt.Sprintf("%s.%d", link, os.Getpid())
	if err := os.Remove(made); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Symlink(to, made); err != nil {
		return err
	}
	return os.Rename(made, link)
}

// fileID names the contents of the file at path; "none" when it can't be read.
func fileID(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "none"
	}
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum[:8])
}

// cloudKexIn is whether each ssh binary asked has cloudKex, by its name; one that couldn't be asked is asked again.
var cloudKexIn sync.Map

// errOldSSH is WhyOldSSH, as cloudKexWith gives it.
var errOldSSH = errors.New(WhyOldSSH)

// cloudKexWith is nil when bin, "" for ssh on PATH, has cloudKex: errOldSSH when it lacks it, another error when it couldn't
// be asked, which may pass.
func cloudKexWith(bin string) error {
	bin = SSH{Bin: bin}.bin()
	if has, ok := cloudKexIn.Load(bin); ok {
		if has.(bool) {
			return nil
		}
		return errOldSSH
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-Q", "kex").Output()
	if err != nil {
		return fmt.Errorf("this Mac's ssh couldn't be asked whether it has cloud workers' key exchange, %s: %w", cloudKex, err)
	}
	has := slices.Contains(strings.Fields(string(out)), cloudKex)
	cloudKexIn.Store(bin, has)
	if !has {
		return errOldSSH
	}
	return nil
}

// CloudCerts gets, keeps and renews the certificate cloud workers are reached with. Its fields are set before its first
// use; it is safe for concurrent use.
type CloudCerts struct {
	Dir string // code-factory's folder, which has the key and the certificate
	// Client is Code Factory Cloud's client now; it returns nil when there is none here.
	Client func() *cloud.Client
	// Workers are the aliases of the config's cloud workers.
	Workers func() []string
	// WriteConfig writes code-factory's ssh config again, so that its cloud workers' entries name the certificate there is.
	WriteConfig func() error
	// SSH reaches the workers: its shared connections are moved off when the certificate changes.
	SSH *SSH
	// Every is how often Watch looks; 0: cloudCertEvery. Now is the clock; nil: the wall clock.
	Every time.Duration
	Now   func() time.Time

	mu        sync.Mutex // held while one is got: one at a time
	last      certTry
	lastMu    sync.Mutex     // guards last, for Why
	ending    sync.WaitGroup // the old shared connections being ended
	unwritten bool           // the ssh config doesn't name the certificate yet; guarded by mu

	replaced time.Time  // when a certificate last took the place of one a host closed on; guarded by mu
	openMu   sync.Mutex // guards opening and closed, never held for long
	opening  map[string]*opening
	closed   map[string]closure // by alias, as opening is
}

// certTry is the last try to get a certificate, when it failed: the zero one is a try that worked, or none.
type certTry struct {
	err    error
	refuse string // why cloud workers can't be used at all, "" when the failure may pass
	signIn string // the sign-in it was made with: it says nothing of another
	at     time.Time
	wait   time.Duration
}

// cloudCert is the certificate on disk.
type cloudCert struct {
	obtained, expires time.Time
	signIn            string
}

// halfway is when to renew it.
func (c cloudCert) halfway() time.Time { return c.obtained.Add(c.expires.Sub(c.obtained) / 2) }

func (c *CloudCerts) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now().Round(0) // the wall clock: the monotonic one stops while a Mac sleeps
}

func (c *CloudCerts) key() string { return filepath.Join(c.Dir, CloudKeyName) }

func (c *CloudCerts) signIn() string {
	if cl := c.Client(); cl != nil {
		return cl.SignInID()
	}
	return ""
}

// current is the certificate there is, when it can still be used: for the key there is, got with this sign-in, its token
// not ended.
func (c *CloudCerts) current() (cloudCert, bool) {
	b, err := os.ReadFile(cloudCertPath(c.key()))
	if err != nil {
		return cloudCert{}, false
	}
	pub, note, _, _, err := ssh.ParseAuthorizedKey(b)
	if err != nil {
		return cloudCert{}, false
	}
	cert, ok := pub.(*ssh.Certificate)
	if !ok {
		return cloudCert{}, false
	}
	line, err := os.ReadFile(c.key() + ".pub")
	if err != nil {
		return cloudCert{}, false
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey(line)
	if err != nil || string(key.Marshal()) != string(cert.Key.Marshal()) {
		return cloudCert{}, false
	}
	var from, to int64
	var out cloudCert
	if _, err := fmt.Sscanf(note, certNote, &from, &to, &out.signIn); err != nil {
		return cloudCert{}, false
	}
	out.obtained, out.expires = time.Unix(from, 0), time.Unix(to, 0)
	return out, out.signIn == c.signIn() && c.now().Before(out.expires.Add(-cloudCertSpare))
}

// certNote is the comment after the certificate in its file. It has what the certificate itself doesn't say: when its
// token was got and ends, in Unix seconds, and with which sign-in (cloud.Client.SignInID).
const certNote = "obtained=%d expires=%d sign-in=%s"

// Ready is nil once a cloud worker may be connected to: at once while there is a certificate, else after getting one.
// Otherwise it is why not. It waits no longer than ctx; one being got then is still got, for the others.
func (c *CloudCerts) Ready(ctx context.Context, alias string) error {
	if err := cloudKexWith(c.SSH.Bin); err != nil {
		return err
	}
	if _, ok := c.current(); ok && c.hasEntry(alias) {
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- c.get(alias) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// get gets a certificate unless there is one, and has the ssh config name alias.
func (c *CloudCerts) get(alias string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.current(); !ok { // else got while this waited
		// Not the caller's context: a page that goes away meanwhile would leave its failure to the others.
		if err := c.try(context.Background()); err != nil {
			return err
		}
	}
	if !c.hasEntry(alias) {
		c.writeConfig()
		if !c.hasEntry(alias) {
			return errors.New("its entry isn't in Code Factory's ssh config: not connected to")
		}
	}
	return nil
}

// hasEntry says whether the ssh config has alias's Host entry. The app and the CLI both write that file, each leaving cloud
// workers out when its own ssh lacks cloudKex or couldn't be asked; without its entry, alias is whatever the operator's own
// ssh config makes of it.
func (c *CloudCerts) hasEntry(alias string) bool { return ownEntry(c.SSH.Config, alias) != "" }

// Why is why no cloud worker can be used now, as a cloud worker's card says it: an ssh that is too old or couldn't be asked,
// or Code Factory Cloud's refusal of a certificate; "" when neither. After a refusal, again asks for a certificate once more
// first, without the wait there is after a failed try, for when the account has been seen to be good since.
func (c *CloudCerts) Why(ctx context.Context, again bool) string {
	if err := cloudKexWith(c.SSH.Bin); err != nil {
		return err.Error()
	}
	if again && c.refused() != "" {
		ctx, cancel := context.WithTimeout(ctx, cloudCertTimeout)
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.refused() == "" {
				return // got while this waited
			}
			c.setLast(certTry{})
			_ = c.try(context.Background())
		}()
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	return c.refused()
}

// refused is why Code Factory Cloud refused this sign-in a certificate at the last try, "" when it didn't.
func (c *CloudCerts) refused() string {
	if t := c.lastTry(); t.signIn == c.signIn() {
		return t.refuse
	}
	return ""
}

// Wait waits until the shared connections a renewal moved the workers off have been ended, for a process about to exit.
func (c *CloudCerts) Wait() { c.ending.Wait() }

// Watch renews the certificate halfway through its life, until ctx ends, while there is a cloud worker. It looks at the
// wall clock every so often, so a Mac that slept past halfway, or an app started then, renews it at once.
func (c *CloudCerts) Watch(ctx context.Context) {
	every := c.Every
	if every == 0 {
		every = cloudCertEvery
	}
	for {
		c.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// look renews the certificate if it is due, unless one is being got already. With no cloud worker it removes it.
func (c *CloudCerts) look(ctx context.Context) {
	if !c.mu.TryLock() {
		return
	}
	defer c.mu.Unlock()
	aliases := c.Workers()
	if len(aliases) == 0 {
		// Nothing needs it, and nothing else would remove it once this Mac is signed out. The ssh config is left as it is: a
		// worker being removed keeps its entry there until what runs on it has ended (server.removeWorker).
		if err := os.Remove(cloudCertPath(c.key())); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Error("removing cloud workers' certificate", "error", err.Error())
		}
		return
	}
	if err := cloudKexWith(c.SSH.Bin); err != nil {
		// Entries the CLI wrote, with a newer ssh than this one, which refuses the whole file for them.
		if errors.Is(err, errOldSSH) && slices.ContainsFunc(aliases, c.hasEntry) {
			c.writeConfig()
		}
		return
	}
	if cert, ok := c.current(); ok && c.now().Before(cert.halfway()) && !c.now().Before(cert.obtained.Add(-time.Minute)) {
		// An entry is missing when the file was written by one whose ssh lacks cloudKex, or couldn't be asked.
		if c.unwritten || slices.ContainsFunc(aliases, func(a string) bool { return !c.hasEntry(a) }) {
			c.writeConfig()
		}
		return
	}
	_ = c.try(ctx)
}

func (c *CloudCerts) lastTry() certTry {
	c.lastMu.Lock()
	defer c.lastMu.Unlock()
	return c.last
}

func (c *CloudCerts) setLast(t certTry) {
	c.lastMu.Lock()
	defer c.lastMu.Unlock()
	c.last = t
}

// try gets a certificate, unless the last try failed too short a time ago: then it is that failure again. One that
// ctx's end stopped doesn't count as a failure. c.mu is held.
func (c *CloudCerts) try(ctx context.Context) error {
	limit := cloudCertRetryNone
	if _, ok := c.current(); ok {
		limit = cloudCertRetryMax
	}
	return c.tryWithin(ctx, limit)
}

// tryWithin is try with limit as the longest wait after a failed one. c.mu is held.
func (c *CloudCerts) tryWithin(ctx context.Context, limit time.Duration) error {
	now, signIn, last := c.now(), c.signIn(), c.lastTry()
	if last.err == nil || last.signIn != signIn {
		last = certTry{}
	}
	// A try ahead of the clock, which was set back since, says nothing of its age.
	if since := now.Sub(last.at); last.err != nil && since >= 0 && since < min(last.wait, limit) {
		return last.err
	}
	tctx, cancel := context.WithTimeout(ctx, cloudCertTimeout)
	defer cancel()
	err := c.renew(tctx)
	if err != nil && ctx.Err() != nil {
		return err
	}
	next := certTry{}
	if err != nil {
		next = certTry{signIn: signIn, at: now, wait: max(cloudCertRetry, 2*last.wait)}
		switch {
		case cloud.Is(err, cloud.CodeSignedOut):
			next.refuse = cloud.WhySignedOut
			if c.signIn() == "" {
				next.signIn = "" // removed with that answer; else signed in again meanwhile, of which it says nothing
			}
		case cloud.Is(err, cloud.CodeWorkersNotIncluded):
			next.refuse = cloud.WhyNotIncluded
		}
		if next.refuse != "" {
			err = errors.New(next.refuse)
			c.drop()
		}
		next.err = err
		next.wait = min(next.wait, cloudCertRetryMax)
		if last.err == nil || last.err.Error() != err.Error() {
			slog.Warn("no new certificate for cloud workers", "error", err.Error())
		}
	}
	c.setLast(next)
	return err
}

// renew gets a token, makes a certificate with it and puts it in place of the old one. c.mu is held.
func (c *CloudCerts) renew(ctx context.Context) error {
	cl := c.Client()
	if cl == nil {
		return errors.New("no Code Factory Cloud here to get cloud workers' certificate from")
	}
	pub, err := CloudKey(c.Dir)
	if err != nil {
		return fmt.Errorf("the cloud-worker key: %w", err)
	}
	b, err := os.ReadFile(c.key())
	if err != nil {
		return fmt.Errorf("the cloud-worker key: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(b)
	if err != nil {
		return fmt.Errorf("the cloud-worker key: %w", err)
	}
	signIn, now := cl.SignInID(), c.now()
	tok, err := cl.SSHToken(ctx, pub)
	if err != nil {
		return err
	}
	if !now.Before(tok.Expires.Add(-cloudCertSpare)) {
		return errors.New("Code Factory Cloud's SSH token for cloud workers has ended already: check this Mac's date and time")
	}
	cert, err := certFor(signer, tok)
	if err != nil {
		return fmt.Errorf("making cloud workers' certificate: %w", err)
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(cert))) + " " + fmt.Sprintf(certNote, now.Unix(), tok.Expires.Unix(), signIn) + "\n"
	if err := linkCloudCertKey(c.key()); err != nil {
		return fmt.Errorf("the cloud-worker key: %w", err)
	}
	err = c.replace(func() error { return replaceFile(cloudCertPath(c.key()), line) })
	if err == nil {
		slog.Info("a new certificate for cloud workers", "expires", tok.Expires.Format(time.RFC3339))
	}
	return err
}

// certFor is the user certificate for signer's key with tok in it, signed by that same key: the host goes by the token,
// so there is no authority, and the certificate has no expiry but the token's.
func certFor(signer ssh.Signer, tok cloud.SSHToken) (*ssh.Certificate, error) {
	cert := &ssh.Certificate{
		Key: signer.PublicKey(), CertType: ssh.UserCert, KeyId: "code-factory",
		ValidPrincipals: []string{tok.Principal}, ValidBefore: ssh.CertTimeInfinity,
		Permissions: ssh.Permissions{Extensions: map[string]string{
			// ssh-keygen's defaults.
			"permit-X11-forwarding": "", "permit-agent-forwarding": "", "permit-port-forwarding": "", "permit-pty": "", "permit-user-rc": "",
			tok.Extension: tok.Token,
		}},
	}
	return cert, cert.SignCert(rand.Reader, signer)
}

// drop removes the certificate. c.mu is held.
func (c *CloudCerts) drop() {
	path := cloudCertPath(c.key())
	if _, err := os.Lstat(path); err != nil {
		return
	}
	if err := c.replace(func() error { return os.Remove(path) }); err != nil {
		slog.Error("removing cloud workers' certificate", "error", err.Error())
	}
}

// replace has change put another certificate, or none, in place of the one there is, and moves the workers off the
// shared connections opened with that: what runs on one, an open terminal say, stays on it until its token ends, and new
// commands go to a new one, which the ssh config names. c.mu is held.
func (c *CloudCerts) replace(change func() error) error {
	var old []func(context.Context)
	for _, alias := range c.Workers() {
		old = append(old, c.SSH.closing(alias))
	}
	if err := change(); err != nil {
		return err
	}
	c.writeConfig()
	if c.unwritten {
		return nil // the connections there are stay the shared ones
	}
	c.ending.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for _, end := range old {
			end(ctx)
		}
	})
	return nil
}

// writeConfig writes the ssh config again; look tries again when it can't be. The certificate is used all the same: a
// connection opened from now on has it. c.mu is held.
func (c *CloudCerts) writeConfig() {
	err := c.WriteConfig()
	c.unwritten = err != nil
	if err != nil {
		slog.Error("writing Code Factory's ssh config with cloud workers' new certificate", "error", err.Error())
	}
}
