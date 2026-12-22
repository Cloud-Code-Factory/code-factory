package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
)

const cloudUsage = `usage: code-factory cloud <command> [-dir <folder>]
  sign-in        sign this Mac in to Code Factory Cloud with GitHub: enter the code it prints at the address it prints
  status         the Code Factory Cloud account this Mac is signed in to, and whether it includes the relay
  sign-out       sign this Mac out of Code Factory Cloud: its token is revoked and removed, and the Relay level
                 turned off`

// cloudCommand is `code-factory cloud <command>`: the Mac's Code Factory Cloud sign-in from its shell, as the
// console's Settings has it. Its token file is the one a running code-factory reads. While Code Factory Cloud has no
// address (config.Relay.CloudAvailable), every command only says it isn't available yet. macName is what this Mac is
// called (cloud.MacName), which a sign-in sends and prints. It returns the exit code.
func cloudCommand(args []string, defaultDir string, macName func(context.Context) string, stdout, stderr io.Writer) int {
	unavailable := func() int {
		fmt.Fprintf(stderr, "code-factory: %v\n", config.ErrCloudUnavailable)
		return 1
	}
	if len(args) == 0 {
		if !cloudAvailable(defaultDir, "") {
			return unavailable()
		}
		fmt.Fprintln(stderr, cloudUsage)
		return 2
	}
	cmd, rest := args[0], args[1:]
	fs := flag.NewFlagSet("cloud "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dir := fs.String("dir", defaultDir, "Code Factory's folder, where the Code Factory Cloud token is")
	cfgPath := fs.String("config", "", "config file (default <dir>/config.json)")
	if err := fs.Parse(rest); err != nil || fs.NArg() != 0 {
		if !cloudAvailable(*dir, *cfgPath) {
			return unavailable()
		}
		fmt.Fprintln(stderr, cloudUsage)
		return 2
	}
	if *cfgPath == "" {
		*cfgPath = filepath.Join(*dir, "config.json")
	}
	cfg, err := config.Load(*cfgPath)
	if errors.Is(err, os.ErrNotExist) {
		cfg, err = config.Empty(*cfgPath), nil
	}
	if err != nil {
		fmt.Fprintf(stderr, "code-factory: reading the config: %v\n", err)
		return 1
	}
	if !cfg.RemoteAccess().Relay.CloudAvailable() {
		return unavailable()
	}
	c := &cloud.Client{Address: cfg.RemoteAccess().Relay.Cloud(), Dir: *dir, MacName: macName}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fail := func(err error) int {
		fmt.Fprintf(stderr, "code-factory: %v\n", err)
		return 1
	}
	switch cmd {
	case "sign-in":
		if c.SignedIn() {
			fmt.Fprintln(stderr, "code-factory: this Mac is signed in to Code Factory Cloud already: `code-factory cloud sign-out` first")
			return 1
		}
		si, err := c.StartSignIn(ctx)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "To sign in to Code Factory Cloud, open %s and enter the code %s\n", si.VerificationURI, si.UserCode)
		if si.MacName != "" {
			fmt.Fprintf(stdout, "Your account will list this Mac as %s.\n", si.MacName)
		}
		fmt.Fprintln(stdout, "Waiting…")
		a, err := c.FinishSignIn(ctx, si)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Signed in to Code Factory Cloud as %s.\n", a.Login)
		printAccount(stdout, c, a)
	case "status":
		if !c.SignedIn() {
			fmt.Fprintln(stdout, "This Mac is not signed in to Code Factory Cloud: `code-factory cloud sign-in` signs it in.")
			return 0
		}
		a, err := c.Account(ctx)
		if cloud.Is(err, cloud.CodeSignedOut) {
			fmt.Fprintln(stdout, "This Mac is not signed in to Code Factory Cloud (its token no longer works): `code-factory cloud sign-in` signs it in.")
			return 0
		}
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "Signed in to Code Factory Cloud as %s.\n", a.Login)
		printAccount(stdout, c, a)
	case "sign-out":
		// The Relay level goes off first: nothing keeps using an account the Mac no longer holds. A running
		// code-factory closes the tunnel within seconds.
		relayOff := cfg.RemoteAccess().Relay.Enabled
		if relayOff {
			if err := (server.RemoteSwitch{Cfg: cfg, Dir: *dir}).SetRelay(ctx, false); err != nil {
				return fail(fmt.Errorf("turning the Relay level off: %w", err))
			}
		}
		if err := c.SignOut(ctx); err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, "Signed out of Code Factory Cloud.")
		if relayOff {
			fmt.Fprintln(stdout, "The Relay level is off: a running Code Factory closes the relay tunnel within seconds.")
		}
	default:
		fmt.Fprintln(stderr, cloudUsage)
		return 2
	}
	return 0
}

// cloudAvailable is whether Code Factory Cloud has an address, by the config file (cfgPath; "": the one in dir): what a
// usage text goes by. A config that can't be read names none.
func cloudAvailable(dir, cfgPath string) bool {
	if cfgPath == "" {
		cfgPath = filepath.Join(dir, "config.json")
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return config.Relay{}.CloudAvailable()
	}
	return cfg.RemoteAccess().Relay.CloudAvailable()
}

func printAccount(w io.Writer, c *cloud.Client, a cloud.Account) {
	if a.Relay {
		fmt.Fprintf(w, "The relay: included, at %s.\n", a.RelayHostname)
	} else {
		fmt.Fprintln(w, "The relay: not included.")
	}
	fmt.Fprintf(w, "Your account: %s\n", c.AccountPage())
}
