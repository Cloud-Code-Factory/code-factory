// Command code-factory is the dispatcher and its local console: one binary serving the page and its API on this
// machine's loopback address.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Cloud-Code-Factory/code-factory/internal/accounts"
	"github.com/Cloud-Code-Factory/code-factory/internal/addrproof"
	"github.com/Cloud-Code-Factory/code-factory/internal/capacity"
	"github.com/Cloud-Code-Factory/code-factory/internal/cloud"
	"github.com/Cloud-Code-Factory/code-factory/internal/config"
	"github.com/Cloud-Code-Factory/code-factory/internal/firstrun"
	"github.com/Cloud-Code-Factory/code-factory/internal/grant"
	"github.com/Cloud-Code-Factory/code-factory/internal/install"
	"github.com/Cloud-Code-Factory/code-factory/internal/jobs"
	"github.com/Cloud-Code-Factory/code-factory/internal/login"
	"github.com/Cloud-Code-Factory/code-factory/internal/loginitem"
	"github.com/Cloud-Code-Factory/code-factory/internal/menubar"
	"github.com/Cloud-Code-Factory/code-factory/internal/notify"
	"github.com/Cloud-Code-Factory/code-factory/internal/passkey"
	"github.com/Cloud-Code-Factory/code-factory/internal/picker"
	"github.com/Cloud-Code-Factory/code-factory/internal/placement"
	"github.com/Cloud-Code-Factory/code-factory/internal/push"
	"github.com/Cloud-Code-Factory/code-factory/internal/resources"
	"github.com/Cloud-Code-Factory/code-factory/internal/scheduler"
	"github.com/Cloud-Code-Factory/code-factory/internal/server"
	"github.com/Cloud-Code-Factory/code-factory/internal/sessions"
	"github.com/Cloud-Code-Factory/code-factory/internal/slowness"
	"github.com/Cloud-Code-Factory/code-factory/internal/sshrefusal"
	"github.com/Cloud-Code-Factory/code-factory/internal/state"
	"github.com/Cloud-Code-Factory/code-factory/internal/statusline"
	"github.com/Cloud-Code-Factory/code-factory/internal/term"
	"github.com/Cloud-Code-Factory/code-factory/internal/tmux"
	"github.com/Cloud-Code-Factory/code-factory/internal/update"
	"github.com/Cloud-Code-Factory/code-factory/internal/uses"
	"github.com/Cloud-Code-Factory/code-factory/internal/webapp"
	"github.com/Cloud-Code-Factory/code-factory/internal/window"
	"github.com/Cloud-Code-Factory/code-factory/internal/workers"
	"github.com/Cloud-Code-Factory/code-factory/plugin"
	"github.com/Cloud-Code-Factory/code-factory/web"
)

// version is code-factory's version: make build sets it from git describe (-ldflags "-X main.version=…").
var version = plugin.Dev

func main() {
	// Subcommands a job's window and its status line run: not for people.
	if len(os.Args) == 3 && os.Args[1] == "launch" {
		err := sessions.RunLaunch(os.Args[2])
		fmt.Fprintln(os.Stderr, "code-factory: the job's session didn't start:", err)
		os.Exit(1)
	}
	if len(os.Args) == 3 && os.Args[1] == "spool" { // a hook of a job on a worker (ADR 0007)
		if err := sessions.AppendSpool(os.Args[2], os.Stdin); err != nil {
			fmt.Fprintln(os.Stderr, "code-factory spool:", err)
			os.Exit(1)
		}
		return
	}
	// A job's gh shim and git credential helper on a cloud worker: they reach GitHub through its grant.
	if len(os.Args) >= 2 && os.Args[1] == "gh" && os.Getenv(grant.Env) != "" {
		os.Exit(grant.Gh(os.Getenv(grant.Env), os.Args[2:], os.Environ(), os.Stderr))
	}
	if len(os.Args) == 3 && os.Args[1] == "git-credential" {
		file := os.Getenv(grant.Env)
		if file == "" {
			os.Exit(0) // not a job's: no answer, so nothing is read from the current folder, and git asks its next helper
		}
		os.Exit(grant.Credential(file, os.Args[2], os.Stdin, os.Stdout, os.Stderr, time.Now))
	}
	if (len(os.Args) == 3 || len(os.Args) == 4) && os.Args[1] == "statusline" {
		command := "" // the account's own status line command, when it has one
		if len(os.Args) == 4 {
			command = os.Args[3]
		}
		statusline.Run(os.Stdin, os.Stdout, os.Args[2], command)
		return
	}
	home, _ := os.UserHomeDir()
	defaultDir := filepath.Join(home, ".config", "code-factory")
	if len(os.Args) >= 2 && os.Args[1] == "remote" {
		os.Exit(remoteCommand(os.Args[2:], defaultDir, os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) >= 2 && os.Args[1] == "cloud" {
		os.Exit(cloudCommand(os.Args[2:], defaultDir, cloud.MacName, os.Stdout, os.Stderr))
	}
	if len(os.Args) >= 2 && os.Args[1] == "workers" {
		os.Exit(workersCommand(os.Args[2:], defaultDir, os.Stdout, os.Stderr))
	}
	dir := flag.String("dir", defaultDir, "folder for the token, the state file and the jobs' launch and usage files")
	cfgPath := flag.String("config", "", "config file (default <dir>/config.json)")
	listen := flag.String("listen", "127.0.0.1:7390", "loopback address to listen on")
	remoteIdle := flag.Duration("remote-idle", server.DefaultIdleTimeout, "how long remote access keeps a connection idle between requests before closing it")
	remoteBind := flag.String("remote-bind", "", "the address remote access listens on, when the config turns it on (default: every interface; each level's guard decides who gets in)")
	tmuxSocket := flag.String("tmux-socket", autoSocket, "the tmux server the jobs run on: auto (a server of their own, tmux -L "+ownSocket+
		", unless jobs from before still run on the default server), default (the default tmux server), or a name (tmux -L <name>)")
	screenCheck := flag.Duration("screen-check", 2*time.Second, "how often to read the jobs' screens for a prompt, when a hook doesn't say")
	tmuxLimit := flag.Duration("tmux-limit", 0, "how long one call to this machine's tmux may take (0: 20s)")
	tmuxLate := flag.Duration("tmux-late", 0, "how long a call to this machine's tmux takes before it is late: two in a row and the Mac is slow (0: 5s)")
	slowRecovery := flag.Duration("slow-recovery", 0, "how long every call must be in time before a slow Mac no longer is (0: 1m)")
	refresh := flag.Duration("refresh", 3*time.Minute, "how often the queues (and pull requests waiting on you) are read from GitHub")
	pluginFlag := flag.String("plugin", "", "Code Factory's plugin folder, such as a checkout's plugin/ (default: the plugin built in, written to <dir>/plugin/<version>)")
	chooseFolder := flag.Bool("choose-folder", runtime.GOOS == "darwin", "show the macOS folder picker (osascript) for a repo's Folder and an account's Config folder")
	bar := flag.Bool("menubar", false, "run as a macOS menu bar app (the default inside Code Factory.app)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	sshBin := flag.String("ssh", "ssh", "the ssh that reaches workers")
	sshConfig := flag.String("ssh-config", "", "the ssh config file Code Factory's own ssh config includes, which workers are reached with (default ~/.ssh/config)")
	workerPath := flag.String("worker-path", workers.DefaultPath, "what goes in front of a worker's PATH for Code Factory's commands there")
	workerSocket := flag.String("worker-tmux-socket", ownSocket, "the tmux server (tmux -L) jobs run on on a worker")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if *cfgPath == "" {
		*cfgPath = filepath.Join(*dir, "config.json")
	}
	o := options{dir: *dir, cfgPath: *cfgPath, listen: *listen, remoteBind: *remoteBind, remoteIdle: *remoteIdle, tmuxSocket: *tmuxSocket, plugin: *pluginFlag,
		screenCheck: *screenCheck, tmuxLimit: *tmuxLimit, tmuxLate: *tmuxLate, slowRecovery: *slowRecovery, refresh: *refresh, chooseFolder: *chooseFolder, ssh: *sshBin, sshConfig: *sshConfig, workerSocket: *workerSocket, workerPath: *workerPath}
	self, _ := os.Executable()
	if *bar || inAppBundle(self) {
		// Open at login is the app's only: the menu bar from a terminal (-menubar) never registers anything.
		o.app = inAppBundle(self)
		o.self, o.restart = self, reopenApp
		runMenuBar(o)
		return
	}
	logTo(os.Stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Terminal mode's restart after an upgrade: the server stops cleanly, then the binary at the path it was started
	// from (the cask's PATH link, now pointing into the new app) replaces this process, with the same arguments: the
	// same PID, terminal and address.
	var restarting atomic.Bool
	o.self = startedFrom()
	o.restart = func() {
		restarting.Store(true)
		stop()
	}
	srv, err := start(o)
	if err != nil {
		slog.Error("Code Factory didn't start", "error", err.Error())
		os.Exit(1)
	}
	fmt.Printf("code-factory: open %s\n", srv.url)
	if err := srv.serve(ctx); err != nil {
		slog.Error("Code Factory stopped", "error", err.Error())
		os.Exit(1)
	}
	if restarting.Load() {
		slog.Info("restarting on the new version", "path", o.self)
		err := syscall.Exec(o.self, append([]string{o.self}, os.Args[1:]...), os.Environ())
		slog.Error("the restart failed: run code-factory again", "path", o.self, "error", err.Error())
		os.Exit(1)
	}
}

// startedFrom is the path this binary was started from, its links not followed: a cask install's PATH link, which
// brew points at the new app on an upgrade.
func startedFrom() string {
	arg := os.Args[0]
	if strings.Contains(arg, "/") {
		if p, err := filepath.Abs(arg); err == nil {
			return p
		}
	} else if p, err := exec.LookPath(arg); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
	}
	self, _ := os.Executable()
	return self
}

// reopenApp is menu bar mode's restart after an upgrade: a detached helper waits for this process to exit and opens
// the app again from /Applications (the new version brew put there); then this process quits as Quit does.
func reopenApp() {
	cmd := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec open "$2"`,
		"sh", fmt.Sprint(os.Getpid()), appBundle)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		slog.Error("the restart: open the app again yourself", "error", err.Error())
	} else {
		_ = cmd.Process.Release()
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM) // the menu bar's clean shutdown, as on Quit
}

// appBundle is where the cask installs Code Factory.app.
const appBundle = "/Applications/Code Factory.app"

// stableSelf is the path jobs' launch and status line commands call: never a versioned path inside brew's Caskroom,
// which an upgrade removes; the app's binary instead, which brew replaces in place.
func stableSelf(self string) string {
	if strings.Contains(self, "/Caskroom/") {
		return update.AppBinary
	}
	return self
}

// logTo sends every log line to w: slog's text handler at Info and above, and, through it, the log package's lines
// (libraries'). There is no flag to change the level.
func logTo(w io.Writer) {
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})))
}

// options are the command line's.
type options struct {
	dir, cfgPath, listen, tmuxSocket, plugin string
	// ssh and sshConfig reach workers, whose jobs' tmux server is workerSocket.
	ssh, sshConfig, workerSocket, workerPath string
	remoteBind                               string        // remote access's address, without the port ("" every interface)
	remoteIdle                               time.Duration // how long remote access keeps an idle connection
	screenCheck, tmuxLimit, refresh          time.Duration
	tmuxLate, slowRecovery                   time.Duration // when the Mac is slow
	chooseFolder                             bool          // the folder picker (osascript), on macOS
	app                                      bool          // running as Code Factory.app: Open at login is offered
	self                                     string        // the path the binary was started from ("" os.Executable)
	restart                                  func()        // restarts code-factory after an upgrade; nil: the Update button isn't offered
}

// inAppBundle is whether self is an app bundle's executable (<name>.app/Contents/MacOS/<binary>).
func inAppBundle(self string) bool {
	macOS := filepath.Dir(self)
	contents := filepath.Dir(macOS)
	return filepath.Base(macOS) == "MacOS" && filepath.Base(contents) == "Contents" &&
		strings.HasSuffix(filepath.Dir(contents), ".app")
}

// runMenuBar runs code-factory as a menu bar app: its log goes to <dir>/code-factory.log (Show log opens it in
// Console.app), its PATH and NVM_DIR are the login shell's (an app started from Finder gets launchd's PATH, without
// tmux, gh or claude), and a code-factory already listening on the address is opened instead of started again.
func runMenuBar(o options) {
	logTo(os.Stderr)
	var showLog func() error
	logPath := filepath.Join(o.dir, "code-factory.log")
	err := os.MkdirAll(o.dir, 0o700)
	var f *os.File
	if err == nil {
		f, err = os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	}
	if err != nil {
		slog.Error("opening the log file", "path", logPath, "error", err.Error())
	} else {
		defer f.Close()
		logTo(f)
		showLog = func() error { return exec.Command("open", "-a", "Console", logPath).Run() }
	}
	if p, nvmDir, err := loginEnv(os.Getenv("SHELL")); err != nil {
		slog.Warn("the login shell's PATH: adding Homebrew's folders", "error", err.Error())
		os.Setenv("PATH", withDefaults(os.Getenv("PATH")))
	} else {
		os.Setenv("PATH", withDefaults(p))
		if nvmDir != "" {
			os.Setenv("NVM_DIR", nvmDir)
		}
	}
	menubar.Run(menubar.App{
		Version: version,
		Every:   2 * time.Second,
		Open:    openURL,
		ShowLog: showLog,
		Confirm: confirmDialog,
		Ask:     askDialog,
		LoginItem: func() *menubar.LoginItem {
			if !o.app {
				return nil
			}
			return &menubar.LoginItem{Status: loginitem.Current, Register: loginitem.Register, Unregister: loginitem.Unregister,
				OpenSettings: loginitem.OpenSettings}
		}(),
		Copy: func(text string) error {
			c := exec.Command("pbcopy")
			c.Stdin = strings.NewReader(text)
			return c.Run()
		},
		CloseConsole: webapp.Quit,
		Start: func() (menubar.Started, error) {
			srv, err := start(o)
			if errors.Is(err, syscall.EADDRINUSE) {
				return runningAt(o.listen, o.dir)
			}
			if err != nil {
				return menubar.Started{}, err
			}
			return menubar.Started{URL: srv.url, Serve: srv.serve, Waiting: srv.waiting, Remote: srv.remote, LoginAsk: srv.loginAsk,
				Updates: srv.updates, Setup: openOnStart(o.app, srv.config)}, nil
		},
	})
}

// runningAt is what the menu offers when addr is in use: the console of the code-factory there, once it proves it has
// this folder (package addrproof), whose token is then its console's; else the error, that another program has the address.
// Nothing is sent the token before that.
func runningAt(addr, dir string) (menubar.Started, error) {
	token, err := server.ReadToken(dir)
	if err != nil {
		return menubar.Started{}, err
	}
	proven := func() error {
		err := addrproof.Check(context.Background(), "http://"+addr, token)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, syscall.ECONNREFUSED):
			return fmt.Errorf("nothing is running at %s any more: quit Code Factory here and open it again", addr)
		}
		slog.Error("the console's address is in use", "address", addr, "error", err.Error())
		return fmt.Errorf("another program, or an older Code Factory, is using %s", addr)
	}
	if err := proven(); err != nil {
		return menubar.Started{}, err
	}
	console := consoleURL(addr, token)
	return menubar.Started{URL: console, Running: true, Proven: proven, Updates: menubar.UpdatesThrough(console, version)}, nil
}

// confirmDialog asks one of the menu bar's questions (Rotate remote token…, a passkey's Approve, Deny or Revoke) in
// a macOS dialog, Cancel the default; anything but the question's own button is no.
// The title and message go in as arguments, never into the script's text.
func confirmDialog(title, message string) bool {
	// The confirm button is the question's verb: "Rotate the remote token?" → Rotate, "Approve this passkey?" → Approve.
	button, _, _ := strings.Cut(title, " ")
	button = strings.TrimSuffix(button, "?")
	if button == "" {
		button = "OK"
	}
	out, err := exec.Command("osascript", "-e", "on run argv", "-e",
		`display dialog (item 2 of argv) with title (item 1 of argv) buttons {"Cancel", (item 3 of argv)} default button "Cancel" cancel button "Cancel" with icon caution`,
		"-e", "end run", title, message, button).Output()
	return err == nil && strings.Contains(string(out), "button returned:"+button)
}

// askDialog asks a question with two answers (Open at login, Not now) in a macOS dialog, the second the default:
// true for the first. An error only when the dialog couldn't be shown. Every string goes in as an argument.
func askDialog(title, message, yes, no string) (bool, error) {
	out, err := exec.Command("osascript", "-e", "on run argv", "-e",
		`display dialog (item 2 of argv) with title (item 1 of argv) buttons {(item 4 of argv), (item 3 of argv)} default button (item 4 of argv)`,
		"-e", "end run", title, message, yes, no).Output()
	if err != nil {
		return false, err
	}
	return strings.Contains(string(out), "button returned:"+yes), nil
}

// openURL opens a link in the browser.
func openURL(url string) error { return exec.Command("open", url).Run() }

// consoleURL is the console's link on addr, its token in the fragment, which a browser never sends to a server.
func consoleURL(addr string, token []byte) string {
	return fmt.Sprintf("http://%s/#token=%s", addr, token)
}

// pluginDir is the plugin folder: the flag's, checked to be a plugin, or else the embedded plugin written out to
// <stateDir>/plugin/<version>. A version from a tag with a slash in it (release/1.0) names its folder with dashes.
func pluginDir(flagValue, stateDir, version string) (string, error) {
	if flagValue == "" {
		return plugin.WriteOut(stateDir, strings.NewReplacer("/", "-", `\`, "-").Replace(version))
	}
	p, err := filepath.Abs(flagValue)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(p, ".claude-plugin", "plugin.json")); err != nil {
		return "", fmt.Errorf("no Code Factory plugin at %s: pass -plugin <the repo's plugin folder>", p)
	}
	return p, nil
}

// livePluginDirs are the plugin folders that jobs not yet finished and open terminals recorded: their sessions still run
// with them.
func livePluginDirs(jobs []state.Job, terminals []state.Terminal) []string {
	var out []string
	for _, j := range jobs {
		if !j.Status.Finished() && j.PluginDir != "" {
			out = append(out, j.PluginDir)
		}
	}
	for _, t := range terminals {
		if t.PluginDir != "" {
			out = append(out, t.PluginDir)
		}
	}
	return out
}

// started is a server that start set up: listening, its restart check done if a config loaded, not yet serving.
type started struct {
	url     string
	serve   func(ctx context.Context) error // serves until ctx ends
	waiting func() []menubar.Waiting        // what is in Needs you
	remote  *menubar.Remote                 // remote access, as the menu bar turns it (never the page's API)
	// loginAsk is the menu bar's one-time Open at login question: due when started with a config loaded and never
	// asked (with none, the setup wizard asks).
	loginAsk *menubar.LoginAsk
	// updates is the menu bar's Check for updates… and Update to vX.Y.Z: the same check and upgrade as the page's.
	updates *menubar.Updates
	// config is how the config file loaded: server.ConfigLoaded, ConfigMissing (the setup wizard) or ConfigInvalid.
	config string
}

// openOnStart is whether the menu bar opens the console as soon as the server serves: only in Code Factory.app, and
// only with no config file, when the setup wizard is due. A config that failed to load, or a terminal, opens nothing.
func openOnStart(app bool, config string) bool {
	return app && config == server.ConfigMissing
}

func start(o options) (*started, error) {
	// No config file, or one that fails to load: start anyway, on the setup wizard or the setup screen, with nothing
	// running until a config loads (Finish setup, or Reload). The file is never touched on its own.
	cfg, err := config.Load(o.cfgPath)
	status := server.ConfigStatus{Status: server.ConfigLoaded}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		status = server.ConfigStatus{Status: server.ConfigMissing}
	case err != nil:
		slog.Error("the config file failed to load", "path", o.cfgPath, "error", err.Error())
		status = server.ConfigStatus{Status: server.ConfigInvalid, Error: err.Error(), Path: o.cfgPath}
	}
	if status.Status != server.ConfigLoaded {
		cfg = config.Empty(o.cfgPath)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	self = stableSelf(self)
	if err := os.MkdirAll(o.dir, 0o700); err != nil {
		return nil, err
	}
	store, err := state.Open(filepath.Join(o.dir, "state.json"))
	if err != nil {
		return nil, err
	}
	if err := server.CheckListen(o.listen); err != nil {
		return nil, err
	}
	token, err := server.ReadToken(o.dir)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	// The plugin is written out, and old versions' folders deleted, only once this code-factory has the address: one
	// that finds another already serving leaves that one's plugin folder alone.
	pluginPath, err := pluginDir(o.plugin, o.dir, version)
	if err != nil {
		ln.Close()
		return nil, err
	}
	if o.plugin == "" {
		// Older versions' plugin folders go, but not one a live job's or open terminal's session still runs with.
		if err := plugin.Clean(o.dir, pluginPath, livePluginDirs(store.Jobs(), store.Terminals())); err != nil {
			slog.Error("deleting old plugin folders", "error", err.Error())
		}
	}
	page, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		ln.Close()
		return nil, err
	}
	// tmux runs with the jobs' clean environment: a tmux server code-factory starts keeps it as its global one.
	env := sessions.CleanEnv(os.Environ(), "")
	slow := &slowness.Mac{Late: o.tmuxLate, Recovery: o.slowRecovery}
	sock := chooseSocket(context.Background(), o.tmuxSocket, store, &tmux.Tmux{Bin: "tmux", Env: env, Mac: slow})
	tm := &tmux.Tmux{Bin: "tmux", Socket: sock, Env: env, Limit: o.tmuxLimit, Mac: slow,
		Kept: &tmux.Connection{Session: sessions.TmuxSession}}
	console := consoleURL(fmt.Sprintf("127.0.0.1:%d", port), token)
	// Inside Code Factory.app the notifications are the app's own, and a click opens the console (at the job it's
	// about), as Open console does; from a terminal they go through osascript.
	mac := notify.ForApp(func(at notify.Target) {
		if err := openURL(at.URL(console)); err != nil {
			slog.Error("open the console from a notification", "error", err.Error())
		}
	})
	// Push notifications (ADR 0008): the same notifications go to each device that turned them on at the Internet
	// level, signed with code-factory's own VAPID key, made once in its folder. Push is fanned out on its own, so it
	// never delays the Mac's. remote is set below, before anything notifies.
	var remote *server.RemoteListener
	passkeys := &passkey.Store{Dir: o.dir}
	pushKeys, err := push.LoadKeys(o.dir)
	if err != nil {
		slog.Error("push notifications are off: their key", "error", err.Error())
	}
	notifier := notify.Notifier(mac)
	if pushKeys != nil {
		notifier = notify.Fanout{Primary: mac, Others: []notify.Notifier{&push.Notifier{
			Sender: &push.Sender{Keys: pushKeys}, Devices: passkeys,
			Hostname: func() string {
				if remote == nil {
					return ""
				}
				return remote.PublicHostname()
			}}}}
	}
	h := server.New(cfg, page, &server.Guard{Port: port, Token: token})
	h.PushKeys = pushKeys
	h.Version = version
	// The update check (ADR 0002): on startup and once a day, against the tap's latest release; a dev build doesn't.
	// The Update button is a cask install's only.
	h.Updates = &update.Checker{Current: version}
	if o.restart != nil {
		startPath := o.self
		if startPath == "" {
			startPath = self
		}
		h.Upgrader = &update.Updater{Restart: o.restart}
		h.Updatable = update.Install{Self: startPath}.Cask()
	}
	// Workers (ADR 0007): each reached over one shared ssh connection, its socket under <dir>/ssh, with code-factory's
	// own ssh config file, which includes ~/.ssh/config or the -ssh-config file.
	// The Host entries of cloud workers and of those added by their address go in it, and it is written again when one is
	// added or removed.
	sshConfig, err := workers.WriteWorkersSSHConfig(cfg, o.dir, o.sshConfig, o.ssh)
	if err != nil {
		return nil, fmt.Errorf("writing Code Factory's ssh config: %w", err)
	}
	h.WriteSSHConfig = func() error {
		_, err := workers.WriteWorkersSSHConfig(cfg, o.dir, o.sshConfig, o.ssh)
		return err
	}
	// A Sprite's keep-awake token: a cloud worker's from Code Factory Cloud, any other's from fly here.
	addressed := func(alias string) bool { w, ok := cfg.Worker(alias); return ok && w.Address != nil }
	ssh := &workers.SSH{Bin: o.ssh, Addressed: addressed, Config: sshConfig, Path: o.workerPath, ControlDir: filepath.Join(o.dir, "ssh"),
		Tokens: keepAwakeTokens(cfg, o.dir), Cloud: func(alias string) bool { _, ok := cloudWorker(cfg, alias); return ok },
		Held: h.HoldsWorker}
	certs := cloudCerts(cfg, o.dir, ssh, h.WriteSSHConfig) // before ssh is copied
	h.CloudSSHWhy = certs.Why
	h.CloseWorker = ssh.Close
	h.Connect = &workers.Connector{SSH: *ssh, Dir: o.dir, Include: o.sshConfig}
	if err := h.Connect.Clear(); err != nil {
		slog.Error("removing what machines that weren't added left", "error", err.Error())
	}
	h.Uses = uses.New(window.InUseIn(store), cfg.Worker)
	h.Jobs = &jobs.Manager{Cfg: cfg, Store: store, Tmux: tm, Self: self, Dir: o.dir, PluginDir: pluginPath,
		HookBase: fmt.Sprintf("http://127.0.0.1:%d", port), Env: os.Environ(), Notify: notifier,
		Uses: h.Uses, Workers: ssh, WorkerSocket: o.workerSocket, Reach: &workers.Reach{}, Holds: &workers.HoldRenewals{}, Grants: cloudGrants{cfg: cfg, dir: o.dir, made: &sync.Map{}}}
	h.Terms = term.New(tm)
	h.Terms.Ended = func() { h.Jobs.AskMacTmux(time.Second) }
	h.Resources = &resources.Sampler{Src: resources.System{}, MinTicks: resources.TicksPerSecond * uint64(runtime.NumCPU())}
	if o.chooseFolder {
		h.Chooser = picker.OSAScript{}
	}
	h.Accounts = &accounts.Watcher{Cfg: cfg, Dir: o.dir, Env: os.Environ(), Every: min(o.refresh, time.Minute)}
	// Remote access (ADR 0003): a second listener, behind its own guard, while the config file turns it on. It starts
	// with the config, and a reload applies it again; the loopback listener never changes.
	remote = &server.RemoteListener{Server: h, Dir: o.dir, Bind: o.remoteBind, IdleTimeout: o.remoteIdle, Notify: notifier}
	h.RemoteLevel, h.RemoteLinks = remote.Level, remote.Links
	// Passkeys at the Internet level (ADR 0005), in the same folder the CLI's `remote approve` changes.
	h.InternetHost, h.Passkeys = remote.PublicHost, passkeys
	// The console's Remote access settings (ADR 0006): a narrowing change applies at once; any other waits in
	// <dir>/remote-pending.json for the menu bar's confirmation or `code-factory remote confirm`.
	sw := server.RemoteSwitch{Cfg: cfg, Listener: remote, Passkeys: passkeys, Pending: &server.PendingRemote{Dir: o.dir}, Dir: o.dir}
	h.RemoteAccess = &sw
	// Open at login: inside Code Factory.app only, the setup wizard offers it, and its Finish setup counts as asked.
	if o.app {
		h.OpenAtLogin = &server.OpenAtLogin{Set: loginitem.Set, Asked: store.SetLoginItemAsked}
	}
	// Workers' readiness is checked on add, on Test and every few minutes.
	// Its checks and the jobs' own commands share whether each worker can be reached.
	// A Fly Sprite that nothing uses is asleep: not checked, so it can suspend, until something does.
	monitor := &workers.Monitor{SSH: *ssh, Reach: h.Jobs.Reach, Holds: h.Jobs.Holds,
		Busy:             h.Uses.Awake,
		LocalNetworkHint: runtime.GOOS == "darwin",
		Accounts:         func() []workers.Account { return withLogins(workers.AccountsOf(cfg), h.Accounts.Last()) },
		Running: func(alias string) []workers.Account {
			return withLogins(workers.RunningOn(cfg, store.Jobs(), alias), h.Accounts.Last())
		},
		Tools: repoTools(cfg)}
	h.Workers = monitor
	h.Jobs.Readiness = monitor.Last
	// Each worker's figures and memory pressure, read over its connection.
	remotes := &resources.Remotes{Run: func(ctx context.Context, alias, script string) ([]byte, error) {
		out, err := ssh.Run(ctx, alias, script)
		if _, ok := cfg.Worker(alias); ok && ctx.Err() == nil && workers.IsUnreachable(err) {
			h.Jobs.Reach.Note(alias, err) // so no background read asks it again before its backoff is over
		}
		return out, err
	}}
	h.WorkerResources = remotes
	operators := o.sshConfig
	if operators == "" {
		operators = filepath.Join(home(), ".ssh", "config")
	}
	h.SSHAliases = func() []string { return workers.Aliases(operators) }
	h.CloudDir = o.dir // Code Factory Cloud: called only once signed in (internal/cloud)
	h.MacName = cloud.MacName
	// Whether a machine can take a repo's work: the jobs module asks before every start, the scheduler for the console.
	h.Jobs.Placement = &placement.Checker{Cfg: cfg, Store: store, Readiness: monitor.Last, Testing: h.Uses.Testing, MacSlow: h.Jobs.MacSlow, CloudWhy: h.CloudWhy,
		// A repo runs on cloud workers only where the Code Factory GitHub App is installed.
		GitHubApp: h.GitHubAppWhy}
	h.Sched = &scheduler.Scheduler{Cfg: cfg, Store: store, Jobs: h.Jobs, Accounts: h.Accounts, Pressure: resources.Pressure,
		WorkerPressure: remotes.Pressure, Placement: h.Jobs.Placement,
		CheckWorker: func(ctx context.Context, alias string) { monitor.Check(ctx, alias) }}
	slow.OnChange(h.Sched.MacSlowChanged)
	// Sign in: claude auth login per config folder, with the jobs' clean environment. Signed in, the account is checked
	// again at once and Auto takes another pass, so a pause for its login lifts without waiting for the next check.
	// A worker's account signs in there over the worker's connection; signed in, the worker is checked again at
	// once, so Settings shows it Ready, or what it still lacks.
	checkSignedIn := func(worker, _ string) {
		if _, ok := cfg.Worker(worker); !ok {
			return // removed, and forgotten, while it signed in
		}
		monitor.Check(context.Background(), worker)
		h.Sched.Kick()
	}
	h.Logins = &login.Manager{Claude: cfg.ClaudeBin, Env: os.Environ(), Dir: o.dir, Use: h.Use(uses.SignIn), Worker: h.Uses.Now, OnSignedIn: func(configDir string) {
		h.Accounts.Recheck(context.Background(), configDir)
		h.Sched.Kick()
	}, Remote: func(ctx context.Context, worker, configDir string) *exec.Cmd {
		return ssh.Cmd(ctx, worker, sshrefusal.RanScript+workers.LoginScript(configDir), false)
	}, Stopped: ssh.Stopped, OnWorkerSignedIn: checkSignedIn}
	// A worker signs in to GitHub the same way: gh auth login there, over its connection.
	h.GitHubLogins = &login.Manager{GitHub: true, Use: h.Use(uses.SignIn), Worker: h.Uses.Now, Remote: func(ctx context.Context, worker, _ string) *exec.Cmd {
		return ssh.Cmd(ctx, worker, sshrefusal.RanScript+workers.GitHubLoginScript(), false)
	}, RemoteToken: func(ctx context.Context, worker string) *exec.Cmd {
		return ssh.Cmd(ctx, worker, sshrefusal.RanScript+workers.GitHubTokenScript(), false)
	}, Stopped: ssh.Stopped, OnWorkerSignedIn: checkSignedIn}
	// An account's first-run setup on a worker is finished in a terminal in Settings.
	h.FirstRuns = &firstrun.Manager{Worker: h.Uses.Now, Terms: h.Terms, Cmd: ssh.Cmd, Run: ssh.Run, OnFinished: func(worker string) { checkSignedIn(worker, "") }}
	// What a worker lacks is installed there from Settings, once the operator has seen the commands.
	h.Installs = &install.Manager{Cmd: ssh.Cmd, Stopped: ssh.Stopped, Use: h.Use(uses.Install), Worker: h.Uses.Now, Plan: h.InstallPlan, OnEnded: func(worker string) { checkSignedIn(worker, "") },
		Missing: h.ToolsMissing}
	// A wall display is set up on a worker's own screen the same way.
	h.RunOnWorker = ssh.Run
	h.Displays = h.NewDisplays(ssh.Cmd)
	h.Displays.Stopped = ssh.Stopped
	// Copies of a built-in workload are run there, or on the Mac itself, to see how many implementers it keeps up with. It
	// takes no job meanwhile.
	h.Capacity = &capacity.Manager{Cmd: ssh.Cmd, Stopped: ssh.Stopped, Read: remotes.Pressure, Hold: h.Use(uses.CapacityTest), Worker: h.Uses.Now, Check: h.CapacityCheck, Dir: o.dir,
		Local:      &capacity.Local{Env: sessions.CleanEnv(os.Environ(), ""), CPUs: runtime.NumCPU(), Memory: resources.System{}.Machine},
		OnReleased: func(string) { h.Sched.Kick() }}
	h.Jobs.OnChange = h.Sched.OnChange
	// What waits for a config: the restart check (jobs whose window is gone fail and release their claims; live ones
	// carry on), then, once serving, the screen watch and the scheduler (Auto, the account checks, the queue reads).
	bg := &background{}
	onLoad := func() {
		if err := remote.Apply(cfg.RemoteAccess()); err != nil {
			slog.Error("remote access is off", "error", cloud.LogText(err))
		}
		h.ResumeCloudWorkers() // before anything connects to a worker
		h.Capacity.Recover(func(alias string) bool { _, ok := cfg.Worker(alias); return ok || alias == capacity.Mac })
		wasRunning := runningJobs(store)
		if err := h.Jobs.Recover(context.Background()); err != nil {
			slog.Error("the restart check", "error", err.Error())
		}
		slog.Info("the restart check", "jobs", len(store.Jobs()), "running", wasRunning,
			"recovered", runningJobs(store), "failed", wasRunning-runningJobs(store))
		bg.start(
			func(ctx context.Context) { h.Jobs.WatchScreens(ctx, o.screenCheck) },
			// The Mac's windows, terminals and process ids, so that a state read never waits on its tmux.
			func(ctx context.Context) { h.Jobs.WatchMacTmux(ctx, o.screenCheck) },
			// The blank and triage Claude terminals', apart, so a slow one holds no job's up.
			func(ctx context.Context) { h.Jobs.WatchTerminals(ctx, o.screenCheck) },
			// The jobs and terminals on workers: their hooks, from their spools there, and their screens.
			func(ctx context.Context) { h.Jobs.WatchWorkers(ctx, o.screenCheck) },
			func(ctx context.Context) { h.Sched.Run(ctx, o.refresh) },
			// The certificate cloud workers are reached with.
			certs.Watch,
			// The CLI's remote setup, terminal and confirm write the config file: their remote block applies here.
			func(ctx context.Context) { sw.Watch(ctx, 2*time.Second) },
			// The CLI's workers commands write the config file too: their workers are taken in here.
			func(ctx context.Context) {
				watchWorkers(ctx, cfg, monitor, h.HoldsWorker, h.EndOn, 2*time.Second, 5*time.Minute)
			},
			// Each ready worker's figures, sampled here so a state read never waits on ssh.
			func(ctx context.Context) { h.WatchWorkerUse(ctx, 5*time.Second) },
			// What the cloud workers have used this month, read here so a state read never waits on Code Factory Cloud.
			func(ctx context.Context) { h.WatchCloudUsage(ctx, 15*time.Second) },
		)
	}
	slog.Info("Code Factory started", "port", port, "config", o.cfgPath, "config_status", status.Status,
		"repos", len(cfg.RepoList()))
	if status.Status != server.ConfigLoaded {
		h.SetConfigStatus(status)
		h.OnLoad = onLoad
	} else {
		// The getting-started guide is for right after Finish setup: started with a config already (an upgrade, a
		// restart), it counts as seen and the console opens directly.
		if err := store.SetGuideSeen(); err != nil {
			slog.Error("marking the guide seen", "error", err.Error())
		}
		onLoad()
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	serve := func(ctx context.Context) error {
		// serve returns only once the screen check and the scheduler have stopped, so nothing of this server runs
		// (or logs) after it.
		ctx, stop := context.WithCancel(ctx)
		defer bg.wait()
		defer h.Logins.Close()       // no claude auth login outlives code-factory
		defer h.GitHubLogins.Close() // nor a worker's gh auth login
		defer h.Installs.Close()     // nor an install's commands
		defer h.Displays.Close()     // nor a wall display's
		defer h.Capacity.Close()     // nor a capacity test's
		defer h.FirstRuns.Close()    // nor a first-run terminal's claude on a worker
		defer h.Jobs.StopStarts()    // nor a start's clone
		defer remote.Close()
		defer stop()
		bg.serving(ctx)
		var checks sync.WaitGroup
		defer func() { stop(); checks.Wait() }()
		checks.Go(func() { h.Updates.Run(ctx, update.Daily) })
		go func() {
			<-ctx.Done()
			_ = srv.Close()
		}()
		if err := srv.Serve(ln); err != nil && ctx.Err() == nil {
			return err
		}
		stop()
		bg.wait()
		slog.Info("Code Factory stopped")
		return nil
	}
	waiting := func() []menubar.Waiting { return menuWaiting(store.Jobs(), h.Jobs.WaitingTerminals()) }
	loaded := status.Status == server.ConfigLoaded
	loginAsk := &menubar.LoginAsk{Due: func() bool { return loaded && !store.LoginItemAsked() }, Asked: store.SetLoginItemAsked}
	return &started{url: console, serve: serve, waiting: waiting, loginAsk: loginAsk, updates: menuUpdates(h), config: status.Status,
		remote: &menubar.Remote{Level: sw.Level, Levels: sw.Levels, SetLevel: sw.SetLevel, Rotate: sw.Rotate, Links: func() ([]menubar.RemoteLink, error) { return menuLinks(sw) },
			Passkeys: func() []menubar.Passkey { return menuPasskeys(passkeys) },
			Approve:  passkeys.Approve, Deny: passkeys.Deny, Revoke: sw.Revoke,
			PendingChange: func() (menubar.PendingChange, bool) {
				ch, ok := sw.PendingChange()
				return menubar.PendingChange{ID: ch.ID, Description: ch.Describe()}, ok
			},
			ConfirmChange: sw.Confirm, DeclineChange: sw.Decline, ApplyError: remote.Err,
			RelayStatus: func() string { return sw.RelayStatus().Line() }}}, nil
}

// menuWaiting is Needs you as the menu bar lists it: the jobs of all and the terminals waiting on you, the longest
// waiting first.
func menuWaiting(all []state.Job, terminals []state.Terminal) []menubar.Waiting {
	type wait struct {
		since time.Time
		w     menubar.Waiting
	}
	var waits []wait
	for _, j := range all {
		if !j.Dismissed && j.Status.WaitsOnYou() {
			waits = append(waits, wait{j.Since, menubar.Waiting{Name: j.Name, Repo: j.Repo, Why: j.Waiting}})
		}
	}
	for _, t := range terminals {
		waits = append(waits, wait{t.WaitSince, menubar.Waiting{Name: t.Name, Repo: t.Repo, Why: t.Waiting, Terminal: true}})
	}
	slices.SortStableFunc(waits, func(a, b wait) int { return a.since.Compare(b.since) })
	var out []menubar.Waiting
	for _, w := range waits {
		out = append(out, w.w)
	}
	return out
}

// menuUpdates is the server's update check and upgrade as the menu bar uses them: the same Checker and Updater as
// GET /api/version and POST /api/update.
func menuUpdates(h *server.Server) *menubar.Updates {
	last := func() menubar.UpdateInfo {
		st := h.Updates.Last()
		info := menubar.UpdateInfo{Current: st.Current, Latest: st.Latest, URL: st.URL, Newer: st.Newer,
			Updatable: h.Updatable && h.Upgrader != nil, Command: update.UpgradeCommand, Upgrade: update.Upgrade{State: update.Idle}}
		if h.Upgrader != nil {
			info.Upgrade = h.Upgrader.State()
		}
		return info
	}
	return &menubar.Updates{
		Check: func() (menubar.UpdateInfo, error) {
			_, err := h.Updates.Check(context.Background())
			return last(), err
		},
		Last: last,
		Upgrade: func() error {
			if h.Upgrader == nil || !h.Updatable {
				return errors.New("not a cask install: upgrade with " + update.UpgradeCommand)
			}
			return h.Upgrader.Start()
		},
	}
}

// menuLinks are the remote links for the menu's copy items, each with its level.
func menuLinks(sw server.RemoteSwitch) ([]menubar.RemoteLink, error) {
	links, err := sw.Links()
	if err != nil {
		return nil, err
	}
	out := make([]menubar.RemoteLink, len(links))
	for i, l := range links {
		out[i] = menubar.RemoteLink{Level: l.Level, URL: l.URL}
	}
	return out, nil
}

// background is the work that runs while serving once a config is loaded: it starts when both are so, once, and
// wait waits for it to end.
type background struct {
	mu      sync.Mutex
	ctx     context.Context // the serving context, once serving
	run     []func(ctx context.Context)
	started bool
	stopped bool // wait was called: nothing more starts
	wg      sync.WaitGroup
}

// start asks for run to start, now if serving, or else as serving begins.
func (b *background) start(run ...func(ctx context.Context)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run == nil {
		b.run = run
	}
	b.kick()
}

// serving is serving's start, with its context.
func (b *background) serving(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ctx = ctx
	b.kick()
}

// wait stops anything more from starting and waits for what started to return (its context ended first).
func (b *background) wait() {
	b.mu.Lock()
	b.stopped = true
	b.mu.Unlock()
	b.wg.Wait()
}

func (b *background) kick() {
	if b.ctx != nil && b.run != nil && !b.started && !b.stopped {
		b.started = true
		for _, f := range b.run {
			ctx := b.ctx
			b.wg.Go(func() { f(ctx) })
		}
	}
}

// runningJobs is how many of the state file's jobs have a session the server looks after.
func runningJobs(store *state.Store) int {
	n := 0
	for _, j := range store.Jobs() {
		if jobs.Running(j) {
			n++
		}
	}
	return n
}

// menuPasskeys is the passkeys as the menu bar lists them; none when they can't be read.
func menuPasskeys(s *passkey.Store) []menubar.Passkey {
	list, err := s.List()
	if err != nil {
		slog.Error("passkeys: reading them for the menu bar", "error", err.Error())
		return nil
	}
	out := make([]menubar.Passkey, 0, len(list))
	for _, p := range list {
		out = append(out, menubar.Passkey{ID: p.ID, Name: p.Device(), Address: p.Address, Approved: p.Approved, Added: p.Added,
			LastUsed: p.LastUsed})
	}
	return out
}
