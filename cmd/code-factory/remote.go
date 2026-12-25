package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
)

// remoteUsage is the usage; the Relay level is in it only with cloud, while Code Factory Cloud has an address
// (config.Relay.CloudAvailable).
func remoteUsage(cloud bool) string {
	status := `  status         the remote access level on
`
	if cloud {
		status = `  status         the remote access level on, and the Relay level's status: connected, reconnecting (with the
                 last error) or down (with the reason)
  relay on|off   turn the Relay level on or off: the console at your relay hostname through Code Factory's relay,
                 with no port opened on the Mac. It needs this Mac signed in to Code Factory Cloud
                 (code-factory cloud sign-in) with an account that includes the relay
`
	}
	return `usage: code-factory remote <command> [-dir <folder>]
  setup --hostname H [--port P] [--listen-port L] [--tunnel on|off]
        [--auto-cert | --lets-encrypt | --cert FILE --key FILE]
                 set up the Internet level: its hostname, port (443 at first) and certificate (automatic at
                 first); what you leave out stays as it is. The first setup turns on LAN + Internet.
                 --listen-port is the port the Mac listens on when the router forwards P to another one
                 (0: the same as P). Behind a tunnel it is 1024 or above: 8443 when left out and P is below that
                 --tunnel on is for a tunnel on this Mac, such as cloudflared: listen on the Mac only, and take each
                 device's address from X-Forwarded-For. It prints the entry for cloudflared's config
                 --auto-cert goes back from your own files to the automatic certificate: made by Code Factory behind
                 a tunnel, Let's Encrypt otherwise. --lets-encrypt does so only without a tunnel
` + status + `  terminal on|off
                 let remote devices use the live terminal, or not
  confirm        show the remote access change waiting from the console, and apply it after a yes
  rotate         a new remote token: every device that signed in with it is signed out
  enroll         an enrollment link for the Internet level, and its QR code: one device adds a passkey with it
  passkeys       the passkeys, pending ones too
  approve <id>   let a pending passkey sign in, once its ID matches the one the device shows
  deny <id>      discard a pending passkey
  revoke <id>    remove a passkey, ending its sessions`
}

// remoteCommand is `code-factory remote <command>`: what only someone at this machine's shell (or the menu bar app)
// may do to remote access, never the page: rotate the remote token, and enroll, approve, deny, list and revoke the
// Internet level's passkeys (ADR 0005); set up the Internet level and the live terminal, and confirm a pending remote
// change from the console (ADR 0006). The CLI is trusted: its own changes apply directly, and a running code-factory
// takes them from the config file within seconds. It returns the exit code.
func remoteCommand(args []string, defaultDir string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, remoteUsage(cloudAvailable(defaultDir, "")))
		return 2
	}
	cmd, rest := args[0], args[1:]
	takesID := cmd == "approve" || cmd == "deny" || cmd == "revoke" || cmd == "terminal" || cmd == "relay"
	// The ID (terminal's on or off) may come before the flags or after them.
	var id string
	if takesID && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		id, rest = rest[0], rest[1:]
	}
	fs := flag.NewFlagSet("remote "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", defaultDir, "Code Factory's folder, where the remote token and the passkeys are")
	cfgPath := fs.String("config", "", "config file (default <dir>/config.json)")
	hostname := fs.String("hostname", "", "setup: the Internet hostname")
	port := fs.Int("port", 0, "setup: the Internet port (default 443)")
	listenPort := fs.Int("listen-port", -1, "setup: the port the Mac listens on, when the router forwards to another (0: the same as -port)")
	certFile := fs.String("cert", "", "setup: a certificate file (with -key); none: an automatic certificate")
	keyFile := fs.String("key", "", "setup: the certificate's key file")
	letsEncrypt := fs.Bool("lets-encrypt", false, "setup: Let's Encrypt in place of the certificate files set up")
	autoCert := fs.Bool("auto-cert", false, "setup: the automatic certificate in place of the certificate files set up")
	tunnel := fs.String("tunnel", "", "setup: on or off, whether the Mac is behind a tunnel running on it")
	usage := func() int {
		fmt.Fprintln(stderr, remoteUsage(cloudAvailable(*dir, *cfgPath)))
		return 2
	}
	if err := fs.Parse(rest); err != nil {
		return usage()
	}
	if takesID && id == "" && fs.NArg() == 1 {
		id = fs.Arg(0)
	} else if fs.NArg() != 0 {
		return usage()
	}
	if takesID && id == "" {
		return usage()
	}
	store := &passkey.Store{Dir: *dir}
	fail := func(what string, err error) int {
		fmt.Fprintf(stderr, "code-factory: %s: %v\n", what, err)
		return 1
	}
	if *cfgPath == "" {
		*cfgPath = filepath.Join(*dir, "config.json")
	}
	// Also with no config file yet; one that can't be read is reported as such below. Off works all the same.
	if cmd == "relay" && id == "on" && !cloudAvailable(*dir, *cfgPath) {
		if _, err := config.Load(*cfgPath); err == nil || errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stderr, "code-factory: %v\n", config.ErrCloudUnavailable)
			return 1
		}
	}
	switch cmd {
	case "setup", "terminal", "confirm", "relay", "status":
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			return fail("reading the config", err)
		}
		sw := server.RemoteSwitch{Cfg: cfg, Passkeys: store, Pending: &server.PendingRemote{Dir: *dir}, Dir: *dir}
		switch cmd {
		case "status":
			remoteStatus(sw, stdout)
		case "relay":
			if id != "on" && id != "off" {
				return usage()
			}
			return remoteRelay(sw, *dir, id == "on", stdout, stderr)
		case "setup":
			if *hostname == "" {
				return usage()
			}
			if *tunnel != "" && *tunnel != "on" && *tunnel != "off" {
				return usage()
			}
			if ownFiles := *certFile != "" || *keyFile != ""; (*autoCert && *letsEncrypt) || (ownFiles && (*autoCert || *letsEncrypt)) {
				fmt.Fprintln(stderr, "code-factory: remote setup: give only one of --auto-cert, --lets-encrypt, or --cert and --key")
				return 2
			}
			return remoteSetup(sw, *dir, setupFlags{hostname: *hostname, port: *port, listenPort: *listenPort, certFile: *certFile, keyFile: *keyFile,
				letsEncrypt: *letsEncrypt, autoCert: *autoCert, tunnel: *tunnel}, stdout, stderr)
		case "terminal":
			if id != "on" && id != "off" {
				return usage()
			}
			if err := cfg.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
				cur.AllowTerminal = id == "on"
				return cur, true, nil
			}); err != nil {
				return fail("setting the live terminal", err)
			}
			fmt.Fprintf(stdout, "code-factory: the live terminal from other devices is %s. A running Code Factory "+
				"applies it within seconds.\n", map[bool]string{true: "allowed", false: "not allowed"}[id == "on"])
		case "confirm":
			return remoteConfirm(sw, stdin, stdout, stderr)
		}
		return 0
	case "rotate":
		if _, err := server.RotateRemoteToken(*dir); err != nil {
			return fail("rotating the remote token", err)
		}
		fmt.Fprintln(stdout, "code-factory: a new remote token: every remote device is signed out. "+
			"The console on the Mac shows the new remote link. Passkey sessions and wall displays carry on.")
	case "enroll":
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			return fail("reading the config", err)
		}
		host := server.PublicAddress(cfg.RemoteAccess())
		if r := cfg.RemoteAccess(); host == "" && r.Relay.Enabled {
			// The Relay level's hostname is the account's: Code Factory Cloud says it.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			a, err := (&cloud.Client{Address: r.Relay.Cloud(), Dir: *dir}).RelayAccount(ctx)
			cancel()
			if err != nil {
				return fail("finding the relay hostname", err)
			}
			host = a.RelayHostname
		}
		if host == "" && !cfg.RemoteAccess().Relay.CloudAvailable() {
			fmt.Fprintln(stderr, "code-factory: the Internet level of remote access is off: turn it on (the menu bar's "+
				"Remote access, Settings in the console or `code-factory remote setup`) before adding a passkey")
			return 1
		}
		if host == "" {
			fmt.Fprintln(stderr, "code-factory: the Internet level of remote access is off, and so is the Relay level: turn "+
				"one on (the menu bar's Remote access, Settings in the console, `code-factory remote setup` or "+
				"`code-factory remote relay on`) before adding a passkey")
			return 1
		}
		link, err := server.EnrollmentLink(store, host)
		if err != nil {
			return fail("making the enrollment link", err)
		}
		qr, err := server.QRText(link)
		if err != nil {
			return fail("making the QR code", err)
		}
		fmt.Fprintf(stdout, "%s\n%s\n\nOpen this on the device that should get a passkey; it works once, for 5 minutes, "+
			"and replaces any link made before. The device then shows its passkey's ID: approve it only when that ID "+
			"matches, with `code-factory remote approve <id>` (`code-factory remote passkeys` lists it) or the menu bar's Passkeys.\n", qr, link)
	case "passkeys":
		list, err := store.List()
		if err != nil {
			return fail("reading the passkeys", err)
		}
		if len(list) == 0 {
			fmt.Fprintln(stdout, "No passkeys. `code-factory remote enroll` makes a link a device adds one with.")
			return 0
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tHOSTNAME\tADDED\tLAST USED\tADDRESS\tDEVICE")
		for _, p := range list {
			status := "approved"
			if !p.Approved {
				status = "waiting for approval"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.ID, status, p.Hostname, when(p.Added), when(p.LastUsed),
				p.Address, p.Device())
		}
		_ = tw.Flush()
	case "approve":
		device := passkeyDevice(store, id)
		if err := store.Approve(id); err != nil {
			return fail("approving "+id, err)
		}
		fmt.Fprintf(stdout, "code-factory: passkey %s (%s) approved: it signs in at its hostname now.\n", id, device)
	case "deny":
		if err := store.Deny(id); err != nil {
			return fail("denying "+id, err)
		}
		fmt.Fprintf(stdout, "code-factory: passkey %s denied and discarded.\n", id)
	case "revoke":
		if err := store.Revoke(id); err != nil {
			return fail("revoking "+id, err)
		}
		fmt.Fprintf(stdout, "code-factory: passkey %s revoked: its sessions ended.\n", id)
	default:
		return usage()
	}
	return 0
}

// remoteRelay is `remote relay on|off`: the Relay level turned in the config file, which a running code-factory
// applies within seconds. On is refused with Code Factory Cloud's reason while this Mac is signed out or its account
// lacks the relay, and beside the Internet level.
func remoteRelay(sw server.RemoteSwitch, dir string, on bool, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := sw.SetRelay(ctx, on); err != nil {
		fmt.Fprintf(stderr, "code-factory: the Relay level: %v\n", err)
		return 1
	}
	if !on {
		fmt.Fprintln(stdout, "code-factory: the Relay level is off. A running Code Factory closes the relay tunnel within seconds; "+
			"the console on the Mac and running jobs carry on.")
		return 0
	}
	link := ""
	c := &cloud.Client{Address: sw.Cfg.RemoteAccess().Relay.Cloud(), Dir: dir}
	if a, err := c.RelayAccount(ctx); err == nil {
		link = " at https://" + a.RelayHostname
	}
	fmt.Fprintf(stdout, "code-factory: the Relay level is on. A running Code Factory dials the relay within seconds, and "+
		"the console is reached%s.\n", link)
	return 0
}

// remoteStatus is `remote status`: the level the config file turns on, and the Relay level's one status as the running
// code-factory keeps it (RemoteSwitch.RelayStatus), the same the console and the menu bar show.
func remoteStatus(sw server.RemoteSwitch, stdout io.Writer) {
	r := sw.Cfg.RemoteAccess()
	if !r.On() {
		fmt.Fprintln(stdout, "Remote access is off.")
		return
	}
	fmt.Fprintf(stdout, "Remote access: %s.\n", r.Level())
	if !r.Relay.Enabled {
		return
	}
	if line := sw.RelayStatus().Line(); line != "" {
		fmt.Fprintln(stdout, line)
		return
	}
	fmt.Fprintln(stdout, "The Relay level: on, but Code Factory isn't running, so nothing dials the relay.")
}

// passkeyDevice is the short device name of the passkey id, as `remote passkeys` lists it; "" when there's none.
func passkeyDevice(store *passkey.Store, id string) string {
	list, err := store.List()
	if err != nil {
		return ""
	}
	for _, p := range list {
		if p.ID == id {
			return p.Device()
		}
	}
	return ""
}

// setupFlags are `remote setup`'s flags: a port of 0, a listen port of -1, no tunnel and no certificate files (without
// letsEncrypt or autoCert) keep the ones set up.
type setupFlags struct {
	hostname          string
	port              int
	listenPort        int // -1: as set up; 0: the same as port
	certFile, keyFile string
	letsEncrypt       bool   // refused behind a tunnel
	autoCert          bool   // no files: code-factory's own certificate behind a tunnel, Let's Encrypt otherwise
	tunnel            string // on, off or "" (as set up)
}

// tunnelPort is the port on the Mac behind a tunnel when none is given and the public one is below 1024, as the
// console's settings have it (TUNNEL_PORT).
const tunnelPort = 8443

// remoteSetup is `remote setup`: the console's checks, then the Internet fields written, LAN + Internet turned on the
// first time; a warning when passkeys stop signing in. What the flags leave out stays as it is.
func remoteSetup(sw server.RemoteSwitch, dir string, flags setupFlags, stdout, stderr io.Writer) int {
	failed := func(err error) int {
		fmt.Fprintf(stderr, "code-factory: remote setup: %v\n", err)
		return 1
	}
	// The files as absolute paths: the running code-factory (the app, started from / by launchd) reads them, not this
	// shell, so a path relative to here would name another file there.
	for _, f := range []*string{&flags.certFile, &flags.keyFile} {
		if *f != "" {
			abs, err := filepath.Abs(*f)
			if err != nil {
				return failed(err)
			}
			*f = abs
		}
	}
	var ch server.RemoteChange
	err := sw.Cfg.EditRemote(func(cur config.Remote) (config.Remote, bool, error) {
		s := server.SettingsOf(cur)
		s.Hostname = flags.hostname
		if flags.port != 0 {
			s.Port = flags.port
		}
		if flags.listenPort >= 0 {
			s.ListenPort = flags.listenPort
		}
		if flags.tunnel != "" {
			s.TrustForwardedFor = flags.tunnel == "on"
		}
		if flags.letsEncrypt && s.TrustForwardedFor {
			return cur, false, errors.New("--lets-encrypt: behind a tunnel, Let's Encrypt can't reach the Mac: use --auto-cert, " +
				"for a certificate Code Factory makes itself, or --tunnel off")
		}
		// macOS refuses a port below 1024 on the loopback addresses a tunnel's listener is on: as in the console, one
		// asked for is refused, and one left out becomes tunnelPort. With the level on, a saved one these flags don't touch stays.
		if listen := cmp.Or(s.ListenPort, s.Port, config.DefaultInternetPort); s.TrustForwardedFor && listen < 1024 {
			switch {
			case flags.listenPort >= 0:
				return cur, false, fmt.Errorf("macOS doesn't let Code Factory use port %d behind a tunnel: give --listen-port "+
					"1024 or above, such as %d", listen, tunnelPort)
			case flags.tunnel == "on" || flags.port != 0 || !cur.Internet.Enabled:
				s.ListenPort = tunnelPort
			}
		}
		switch {
		case flags.letsEncrypt, flags.autoCert:
			s.CertFile, s.KeyFile = "", ""
		case flags.certFile != "" || flags.keyFile != "":
			s.CertFile, s.KeyFile = flags.certFile, flags.keyFile
		}
		first := cur.Internet.Hostname == "" && strings.TrimSpace(s.Hostname) != ""
		if first {
			s.Level = config.LevelLANInternet
		}
		var err error
		if ch, err = server.PlanRemoteChange(cur, s, sw.Passkeys); err != nil {
			return cur, false, err
		}
		ch.FirstSetup = first
		return ch.Remote, true, nil
	})
	if err != nil {
		return failed(err)
	}
	if ch.PasskeyWarning != "" {
		fmt.Fprintf(stderr, "code-factory: %s: each device adds a passkey again (`code-factory remote enroll`).\n", ch.PasskeyWarning)
	}
	fmt.Fprintf(stdout, "%s\n\ncode-factory: saved. A running Code Factory applies it within seconds.\n", ch.Describe())
	in := ch.Remote.Internet
	entry := server.TunnelIngress(dir, in)
	if entry != "" {
		// The CA the entry names is made as the level starts, so the tunnel can't read its file before.
		when := ""
		if !in.Enabled {
			when = "once the Internet level is on, "
		}
		entry = "\nFor cloudflared, put this under ingress in its config, before the last rule (service: http_status:404), then " +
			when + "start the tunnel, or restart it:\n\n" + entry
	}
	if !in.Enabled {
		fmt.Fprintln(stdout, "The Internet level is off, so nothing listens at this hostname yet: turn on LAN + Internet "+
			"in the menu bar's Remote access or in the console's Settings, then `code-factory remote enroll` adds a passkey.")
		fmt.Fprint(stdout, entry)
		return 0
	}
	if in.TrustForwardedFor {
		fmt.Fprintf(stdout, "Point the tunnel at https://localhost:%d; then `code-factory remote enroll` adds the first passkey.\n%s",
			in.Listen(), entry)
		return 0
	}
	forward := fmt.Sprintf("forward port %d to the Mac", in.Port)
	if in.Listen() != in.Port {
		forward = fmt.Sprintf("forward port %d to port %d on the Mac", in.Port, in.Listen())
	}
	fmt.Fprintf(stdout, "Point the hostname at this network's public address and %s; "+
		"then `code-factory remote enroll` adds the first passkey.\n", forward)
	return 0
}

// remoteConfirm is `remote confirm`: the pending remote change, shown, then applied after a yes and dropped after
// anything else. A lapsed or declined change is never applied, and one remote access moved on from while the question
// waited is refused and still waits.
func remoteConfirm(sw server.RemoteSwitch, stdin io.Reader, stdout, stderr io.Writer) int {
	ch, ok := sw.PendingChange()
	if !ok {
		fmt.Fprintln(stdout, "No remote access change waits for confirmation.")
		return 0
	}
	fmt.Fprintf(stdout, "The console asks to change remote access:\n\n%s\n\nApply it? [y/N] ", ch.Describe())
	answer, _ := bufio.NewReader(stdin).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "y" && answer != "yes" {
		if err := sw.Decline(ch.ID); err != nil && !errors.Is(err, server.ErrNoPendingChange) {
			fmt.Fprintf(stderr, "code-factory: declining: %v\n", err)
		}
		fmt.Fprintln(stdout, "Declined: nothing changed.")
		return 1
	}
	// Confirm reads the file again, under its lock: the menu bar or another CLI may have changed remote access while
	// this one waited for the answer.
	if err := sw.Confirm(ch.ID); err != nil {
		fmt.Fprintf(stderr, "code-factory: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "Applied. A running Code Factory takes it within seconds.")
	return 0
}

func when(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return t.Local().Format("2006-01-02 15:04")
}
