//go:build darwin

package menubar

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"fyne.io/systray"
)

// Run shows the menu and starts the server; it returns when Quit is chosen (or on SIGINT/SIGTERM), after the server
// has stopped. It must run on the main goroutine: AppKit's loop runs there.
func Run(a App) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	served := make(chan struct{})
	systray.Run(func() { ready(ctx, stop, a, served) }, func() {
		stop()
		select { // the server's own shutdown: give it a moment to save its state
		case <-served:
		case <-time.After(5 * time.Second):
		}
	})
}

func ready(ctx context.Context, stop context.CancelFunc, a App, served chan struct{}) {
	// The robot gets the amber dot while something needs you, and the remote indicator while remote access is on.
	// Stopped with an error, the icon goes back to plain, as it is for "Running already" and "Didn't start".
	iconPNG := map[iconKind][]byte{}
	for _, d := range []bool{false, true} {
		for _, r := range []bool{false, true} {
			k := iconKind{dotted: d, remote: r}
			iconPNG[k] = iconFor(k)
		}
	}
	setIcon := func(k iconKind) {
		if k.dotted {
			systray.SetIcon(iconPNG[k])
		} else {
			systray.SetTemplateIcon(iconPNG[k], iconPNG[k])
		}
	}
	setIcon(iconKind{})
	var (
		stopped  atomic.Bool // the server stopped with an error: the menu keeps saying so
		iconMu   sync.Mutex  // held for the four below: show's tick and a Remote access click both set the icon
		icons    iconSwitch
		waiting  int
		remoteOn bool
	)
	refreshIcon := func() { // iconMu held
		if stopped.Load() {
			return
		}
		if k, change := icons.next(waiting, remoteOn); change {
			setIcon(k)
		}
	}
	systray.SetTooltip("Code Factory")
	// The first line, while remote access is on, says which level (ADR 0003).
	remoteLine := systray.AddMenuItem("", "")
	remoteLine.Disable()
	remoteLine.Hide()
	// The next, while the Relay level is on, says how the relay is: connected, reconnecting or down, and why.
	relayLine := systray.AddMenuItem("", "")
	relayLine.Disable()
	relayLine.Hide()
	status := systray.AddMenuItem("Starting…", "")
	status.Disable()
	systray.AddSeparator()
	// Lines for the waiting jobs, made now (an item added later would go below Quit) and hidden until needed.
	clicks := make(chan struct{}, 1)
	jobs := make([]*systray.MenuItem, maxLines+1) // the last says how many more
	for i := range jobs {
		jobs[i] = systray.AddMenuItem("", "Open the console")
		jobs[i].Hide()
		go func() {
			for range jobs[i].ClickedCh {
				select {
				case clicks <- struct{}{}:
				default:
				}
			}
		}()
	}
	open := systray.AddMenuItem("Open console", "Open Code Factory's console in the browser")
	open.Disable()
	settings := systray.AddMenuItem("Settings…", "Open Code Factory's Settings in the browser")
	settings.Disable()
	var st Started
	// Remote access: the level (a submenu), the link, and rotating the token. Disabled until a server here is up.
	remoteItem := systray.AddMenuItem("Remote access", "Let other devices open the console")
	remoteItem.Disable()
	levelItems := make([]*systray.MenuItem, len(remoteLevels))
	levelClicks := make(chan string, 1)
	for i, l := range remoteLevels {
		levelItems[i] = remoteItem.AddSubMenuItemCheckbox(levelLabel[l], "", false)
		go func() {
			for range levelItems[i].ClickedCh {
				levelClicks <- l
			}
		}()
	}
	// Internet access settings… opens the console's Remote access settings (ADR 0006): the console proposes, and a
	// widening change comes back here for confirmation.
	internetSettings := remoteItem.AddSubMenuItem("Internet access settings…", "Set up the Internet level in the console")
	// The copy items, one per remote link: Copy remote link, or with two levels on Copy LAN link and Copy Internet
	// link or Copy Relay link (remoteState.Copy). The second is hidden while there is one link.
	copyItems := []*systray.MenuItem{
		systray.AddMenuItem("Copy remote link", "Copy the link other devices open the console with"),
		systray.AddMenuItem("Copy Internet link", "Copy the public level's link, which a passkey signs in at"),
	}
	copyClicks := make(chan int, 1)
	for i, item := range copyItems {
		item.Disable()
		if i > 0 {
			item.Hide()
		}
		go func() {
			for range item.ClickedCh {
				copyClicks <- i
			}
		}()
	}
	rotate := systray.AddMenuItem("Rotate remote token…", "Sign out every remote device")
	rotate.Disable()
	// Passkeys (ADR 0005): the Internet level's, each line a submenu with Approve and Deny while it waits, else
	// Revoke. Hidden while there are none.
	passkeysItem := systray.AddMenuItem("Passkeys", "The Internet level's passkeys: approve, deny or revoke them")
	passkeysItem.Hide()
	type passkeySlot struct{ line, approve, deny, revoke *systray.MenuItem }
	type passkeyClick struct {
		action string
		slot   int
	}
	slots := make([]passkeySlot, maxPasskeyLines)
	passkeyClicks := make(chan passkeyClick, 1)
	var (
		linesMu sync.Mutex
		pkLines []passkeyLine // what each slot shows now
	)
	for i := range slots {
		line := passkeysItem.AddSubMenuItem("", "")
		slots[i] = passkeySlot{line: line, approve: line.AddSubMenuItem("Approve…", "Let this device sign in"),
			deny: line.AddSubMenuItem("Deny…", "Discard this passkey"), revoke: line.AddSubMenuItem("Revoke…", "Sign this device out for good")}
		line.Hide()
		for action, item := range map[string]*systray.MenuItem{"approve": slots[i].approve, "deny": slots[i].deny, "revoke": slots[i].revoke} {
			go func() {
				for range item.ClickedCh {
					passkeyClicks <- passkeyClick{action, i}
				}
			}()
		}
	}
	showPasskeys := func() {
		m := passkeyMenu(st.Remote, maxPasskeyLines)
		linesMu.Lock()
		pkLines = m.Lines
		linesMu.Unlock()
		passkeysItem.SetTitle(m.Title)
		if !m.Shown {
			passkeysItem.Hide()
			return
		}
		passkeysItem.Show()
		for i, l := range m.Lines {
			sl := slots[i]
			if l.Title == "" {
				sl.line.Hide()
				continue
			}
			sl.line.SetTitle(l.Title)
			sl.line.Show()
			for item, shown := range map[*systray.MenuItem]bool{sl.approve: l.Pending, sl.deny: l.Pending, sl.revoke: l.ID != "" && !l.Pending} {
				if shown {
					item.Show()
				} else {
					item.Hide()
				}
			}
		}
	}
	showRemote := func() {
		m := remoteMenu(st.Remote)
		for i, c := range m.Choices {
			if c.Checked {
				levelItems[i].Check()
			} else {
				levelItems[i].Uncheck()
			}
			if c.Shown {
				levelItems[i].Show()
			} else {
				levelItems[i].Hide()
			}
		}
		for _, item := range []*systray.MenuItem{remoteItem, rotate} {
			if m.Enabled {
				item.Enable()
			} else {
				item.Disable()
			}
		}
		for i, item := range copyItems {
			if i >= len(m.Copy) {
				item.Hide()
				continue
			}
			item.SetTitle(m.Copy[i])
			item.Show()
			if m.On {
				item.Enable()
			} else {
				item.Disable()
			}
		}
		if m.Status != "" {
			remoteLine.SetTitle(m.Status)
			remoteLine.Show()
		} else {
			remoteLine.Hide()
		}
		if m.Relay != "" {
			relayLine.SetTitle(m.Relay)
			relayLine.Show()
		} else {
			relayLine.Hide()
		}
		iconMu.Lock()
		remoteOn = m.On
		refreshIcon()
		iconMu.Unlock()
		showPasskeys()
	}
	// Open at login: inside the app only, its checkmark macOS's live status (read on every refresh, so a change in
	// System Settings shows), a click registering, unregistering or opening Login Items settings.
	loginItem := systray.AddMenuItemCheckbox("Open at login", "Open Code Factory when you log in", false)
	loginItem.Hide()
	var loginMu sync.Mutex
	showLoginItem := func() {
		loginMu.Lock()
		defer loginMu.Unlock()
		m := loginItemMenu(a.LoginItem)
		if !m.Shown {
			loginItem.Hide()
			return
		}
		loginItem.SetTitle(m.Title)
		if m.Checked {
			loginItem.Check()
		} else {
			loginItem.Uncheck()
		}
		loginItem.Show()
	}
	showLoginItem()
	if a.LoginItem != nil {
		go func() {
			t := time.NewTicker(a.Every)
			defer t.Stop()
			for {
				select {
				case <-loginItem.ClickedCh:
					a.toggleLoginItem()
					showLoginItem()
				case <-t.C:
					showLoginItem()
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	// Show log works in every state, "Didn't start" above all: the log is where to see why.
	logItem := systray.AddMenuItem("Show log", "Open Code Factory's log in Console")
	if !a.canShowLog() {
		logItem.Disable()
	}
	go func() {
		for range logItem.ClickedCh {
			a.showLog()
		}
	}()
	// Check for updates… (updates.go): the update check now, then Update to vX.Y.Z when a newer release is out, and a
	// line with the result. Disabled until Start answers.
	checkUpdates := systray.AddMenuItem("Check for updates…", "Check for a newer Code Factory release")
	checkUpdates.Disable()
	updateItem := systray.AddMenuItem("", "Update Code Factory to the new release")
	updateItem.Hide()
	updateNote := systray.AddMenuItem("", "")
	updateNote.Disable()
	updateNote.Hide()
	systray.AddSeparator()
	systray.AddMenuItem(versionLine(a.Version), "").Disable()
	quit := systray.AddMenuItem("Quit Code Factory", "Stop the server, close the installed console and quit; running jobs keep running in tmux")

	go func() {
		<-ctx.Done()
		systray.Quit()
	}()
	var console serving
	go a.quitOnClick(ctx, quit.ClickedCh, &console, stop)

	var err error
	st, err = a.Start()
	startUpdates(ctx, a, &updateMenu{u: st.Updates}, checkUpdates, updateItem, updateNote)
	m := a.menuAfterStart(st, err)
	if m.Status != "" {
		status.SetTitle(m.Status)
	}
	if m.Title != "" {
		systray.SetTitle(m.Title)
	}
	if m.Log {
		logItem.Enable()
	} else {
		logItem.Disable()
	}
	if err != nil {
		close(served)
		slog.Error("didn't start", "error", err.Error())
		return
	}
	// shown is held by show and by the stop below, so a tick that began before the stop can't set the dot after it.
	var shown sync.Mutex
	if st.Running {
		close(served)
		slog.Info("running already: another Code Factory serves this folder's console")
	} else {
		go func() {
			defer close(served)
			if err := console.serve(ctx, st); err != nil {
				shown.Lock()
				defer shown.Unlock()
				iconMu.Lock()
				stopped.Store(true)
				setIcon(iconKind{})
				iconMu.Unlock()
				slog.Error("stopped", "error", err.Error())
				status.SetTitle("Stopped: " + err.Error())
				systray.SetTitle("!")
			}
		}()
	}
	// The one-time Open at login question, for an install started with a config (the setup wizard asks otherwise).
	go func() {
		a.askOpenAtLogin(st.LoginAsk)
		showLoginItem()
	}()
	if m.Open {
		open.Enable()
		settings.Enable()
	}
	openURL := func(url string) {
		go func() { // the address is asked for its proof first: never on the menu's loop
			if err := a.openLink(st, url); err != nil {
				slog.Error("open the console", "error", err.Error())
				if st.Running {
					status.SetTitle("Can't open the console: " + err.Error())
				}
			} else if st.Running {
				status.SetTitle(m.Status)
			}
		}()
	}
	openConsole := func() { openURL(st.URL) }
	// The setup wizard is due (Code Factory.app with no config file): open the console now, since the app shows no
	// window of its own. The server already listens, so the page loads as Serve starts.
	if m.Console {
		openConsole()
	}
	go func() {
		for {
			select {
			case <-open.ClickedCh:
				openConsole()
			case <-settings.ClickedCh:
				openURL(settingsURL(st.URL))
			case <-internetSettings.ClickedCh:
				openURL(routeURL(st.URL, remoteSettingsRoute))
			case <-clicks:
				openConsole()
			case l := <-levelClicks:
				route := a.chooseLevel(st.Remote, l)
				showRemote()
				if route != "" {
					openURL(routeURL(st.URL, route))
				}
			case i := <-copyClicks:
				a.copyLink(st.Remote, i)
			case <-rotate.ClickedCh:
				a.rotate(st.Remote)
			case c := <-passkeyClicks:
				linesMu.Lock()
				l := pkLines[c.slot]
				linesMu.Unlock()
				switch c.action {
				case "approve":
					a.approvePasskey(st.Remote, l)
				case "deny":
					a.denyPasskey(st.Remote, l)
				case "revoke":
					a.revokePasskey(st.Remote, l)
				}
				showPasskeys()
			case <-ctx.Done():
				return
			}
		}
	}()
	if st.Running {
		return
	}

	// A pending remote change from the console is asked about once, in a dialog of its own, off the tick: the dialog
	// waits for an answer.
	var askedChange string
	var asking atomic.Bool
	askPending := func() {
		if asking.CompareAndSwap(false, true) {
			go func() {
				defer asking.Store(false)
				a.askPending(st.Remote, &askedChange)
			}()
		}
	}
	show := func() {
		askPending()
		shown.Lock()
		defer shown.Unlock()
		if stopped.Load() {
			return
		}
		showRemote()
		w := st.Waiting()
		iconMu.Lock()
		waiting = len(w)
		refreshIcon()
		iconMu.Unlock()
		systray.SetTitle(title(len(w)))
		status.SetTitle(header(w))
		for i, text := range lines(w) {
			if text == "" {
				jobs[i].Hide()
			} else {
				jobs[i].SetTitle(text)
				jobs[i].Show()
			}
		}
	}
	show()
	t := time.NewTicker(a.Every)
	go func() {
		defer t.Stop()
		for {
			select {
			case <-t.C:
				show()
			case <-ctx.Done():
				return
			}
		}
	}()
}

// startUpdates shows the update part of the menu (updates.go) and follows it: a check or upgrade the user asks for
// runs off the menu's loop, and every tick reads the last check (the daily one's too) and where an upgrade stands.
func startUpdates(ctx context.Context, a App, m *updateMenu, check, upd, note *systray.MenuItem) {
	var mu sync.Mutex
	set := func(item *systray.MenuItem, v menuItem) {
		if !v.Shown {
			item.Hide()
			return
		}
		item.SetTitle(v.Title)
		if v.Enabled {
			item.Enable()
		} else {
			item.Disable()
		}
		item.Show()
	}
	show := func() {
		mu.Lock()
		defer mu.Unlock()
		v := m.view()
		set(check, v.Check)
		set(upd, v.Update)
		set(note, v.Note)
	}
	show()
	go func() {
		t := time.NewTicker(a.Every)
		defer t.Stop()
		for {
			select {
			case <-check.ClickedCh:
				if m.begin() {
					show()
					go func() {
						m.finish()
						show()
					}()
				}
			case <-upd.ClickedCh:
				go func() { // POST /api/update to another code-factory waits on it: never on the menu's loop
					m.choose(a.Open)
					show()
				}()
			case <-t.C:
				show()
			case <-ctx.Done():
				return
			}
		}
	}()
}
