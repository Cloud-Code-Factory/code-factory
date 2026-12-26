---
title: Remote access
description: Open the Code Factory console from a tablet, a phone or another computer, on your own network or over the internet.
---

The console normally answers only on this Mac. Remote access lets you open it from another device (a tablet on
the couch, a laptop in another room, your phone away from home) without an SSH tunnel. A remote device gets the same
console, the queue, Start, Merge, Auto and accounts, less a few things kept to this Mac (see [what a remote device can
and can't do](#what-a-remote-device-can-and-cant-do)).

Remote access is **off by default**. You turn it on in the console's **Settings › Remote access**, from the **menu bar app**, or
with the **CLI**. The console on this Mac may *ask* for more access, but it can't grant it alone: any change that lets
more in waits until you confirm it on this Mac, in a dialog from the menu bar app or with `code-factory remote
confirm`. The console drives sessions that can push and merge, so a browser tab that could widen who reaches it would
turn one bad tab into an open door.

## The levels

| | LAN level | Internet level |
| --- | --- | --- |
| Who can reach it | Devices on your own network only (private and link-local addresses) | Any address, through a port you forward on your router or a tunnel on this Mac |
| Addressed by | This Mac's LAN address or its `.local` name | Only the hostname you set |
| Connection | Plain HTTP | Always TLS (HTTPS) |
| Default port | 7391 | 443 |
| Signs in with | The remote token, in the remote link | A passkey, added from this Mac |
| Needs | Nothing | A public hostname, and a forwarded port or a tunnel |

**Use the LAN level** when the other device is on the same Wi-Fi or network as this Mac. It needs no router setup
and no certificate.

:::caution[The LAN level is for a network you trust]
The LAN level sends the remote token unencrypted, over plain HTTP. Anyone on the network who can watch its traffic
can take the token and use the console, and with the live terminal allowed, get a shell on this Mac. Turn it on at
home, not on an office's, a café's or a hotel's network: use the Internet level there. The console's Settings and the
remote link page say so beside it, and confirming a change that leaves the LAN level on with the live
terminal allowed says it again.
:::

**Use the Internet level** when you want the console from anywhere. It needs a public hostname that points at your
router (a dynamic DNS name works), and a port forwarded from the router to this Mac. With port 443 forwarded the
certificate is automatic; otherwise you give your own certificate files. Each device signs in there with a
[passkey](#passkeys-at-the-internet-level), never the remote token. If you can't forward a port, use a
[Cloudflare Tunnel](/docs/cloudflare-tunnel/), which has a page of its own.

You can run both at once: that's the menu bar's **LAN + Internet**.

A third level, the [Relay level](/docs/code-factory-cloud/#the-relay-level), will need no port on your router and no
domain of your own, with a Code Factory Cloud account; it isn't available yet.

With the LAN level on, a screen that's always on can also show what Code Factory is doing, through a link of its own that
opens nothing else: see [Wall display](/docs/wall-display/).

### Why the Internet level needs TLS

Every remote request carries a sign-in, and the console can show a live terminal into your sessions. Over the
internet, plain HTTP would send both in the clear for anyone on the path to read. Passkeys need HTTPS too. So the Internet level only speaks
TLS: there's no way to turn it off. On your own network the LAN level uses plain HTTP, and only devices with private
or link-local addresses get in at all.

## Turning it on

### In the console's Settings

Open **Settings › Remote access** (the gear, then the **Remote access** tab, or **Remote access → Internet access
settings…** in the menu bar app, which opens that tab):

**On this network** (free) turns the LAN level on: devices on your own network can open the console. While it is on, a
line says that it isn't encrypted and is for a network you trust.

**From anywhere** is one choice, each with only its own fields:

- **Off**.
- **Your own hostname** (free): the Internet level.
  - **Hostname**: the public name, alone (no `https://`, port or `/`), that reaches your router. A dynamic DNS name works.
  - **Reaches the Mac through**: **Router**, a port you forward, with the ports to forward shown under it; or **Tunnel**,
    a tunnel running on this Mac (see [Cloudflare Tunnel](/docs/cloudflare-tunnel/)).
  - **Advanced**, closed unless something in it is set:
    - **Port**: the port devices open; 443 by default.
    - **Port on the Mac**: leave it empty to use the same port as **Port**. When something else on this
      Mac already has that port (a local web server such as Laravel Herd or Valet often holds 443), have the router
      forward it to a free port here instead, such as 443 → 8443, and give that port here. Devices still open
      `https://<your hostname>`, passkeys still work, and so does Let's Encrypt.
    - **Use my own certificate files**: a certificate and its key, by their paths on this Mac. Code Factory reads them
      again when they change. Without them, Code Factory gets a certificate from Let's Encrypt over the forwarded port
      and renews it.

**Allow the live terminal from other devices**, below both, is for every level (see
[below](#what-a-remote-device-can-and-cant-do)).

The two choices together make the levels the menu bar app and the CLI name: **On this network** with **Your own
hostname** is LAN + Internet, for example. What you typed for your own hostname stays while you look at **Off**, and
saving with it keeps the hostname, ports and files saved before.

Before anything is proposed, Code Factory checks what it can check on this Mac: that the hostname is a hostname, the
port is a port, and that your certificate and key both load and belong together. It doesn't check your DNS or whether
the port is reachable from outside: if the Internet level doesn't come up, the console and the menu bar say why, and
Let's Encrypt problems go to the log (the menu bar's **Show log**).

A port in use is tried again for about 5 seconds, both levels at once, in case it is only a moment away from being
free (the old listener still closing, say); after that the level is off for now, and Code Factory keeps trying it in the
background until it starts, with nothing for you to do. If it keeps saying the port is **already in use**, another
program on this Mac has it. Set **Port on the Mac** to a free port and have the router forward the public port to
it.

Let's Encrypt reaches this Mac through port 443 on your router, so with Let's Encrypt the public **Port** stays 443.
With another public port, the Internet level needs your own certificate and key files (under
**Advanced**).

![The console's Remote access settings: On this network on, and Your own hostname chosen, with its first setup waiting for confirmation in the menu bar or the CLI](../../../assets/shots/remote-settings.png)

**Changes that let fewer in apply at once**: switching **On this network** off, choosing **Off**, and switching the live
terminal off. **Every other change waits for you to confirm it on this Mac.** The console shows it as *Waiting for confirmation
in the menu bar or the CLI*, and the menu bar app asks in a dialog that lists the change. Choose **Confirm** to apply
it, or **Cancel** to decline it. From a terminal you can also run:

```sh
code-factory remote confirm
```

which shows the waiting change and applies it after a `y`. Only one change waits at a time: saving another replaces
it, and one that isn't confirmed within 5 minutes lapses. A declined or lapsed change is never applied.

The level saved is the one you chose: a first hostname doesn't turn **On this network** on. While no passkey is approved
yet, the console offers **Add a passkey** (see [Passkeys](#passkeys-at-the-internet-level)).

A change applies without restarting Code Factory: only the remote listener restarts, never the console on this Mac or
a running job. Only the console on this Mac can change these settings; a remote device sees them read-only, without the
certificate file paths or what a waiting change would do.

### From the menu bar app

Open the menu bar app and choose **Remote access**, then a level:

- **Off**
- **LAN**
- **LAN + Internet**, shown only once an Internet hostname is set up.

While remote access is on, at either level, the robot's antenna in the menu bar shows radio waves. With it off, the
robot has none.

The menu bar app is this Mac, so its choice applies at once, with nothing to confirm. **Internet access settings…**
opens the console's Remote access settings. If a level's port is already in use, your
choice is kept, the menu and the log say why, and the level starts by itself once the port is free, [as from the
console](#in-the-consoles-settings).

### From the CLI

The CLI runs on this Mac too, so its changes apply directly. A running Code Factory takes them within seconds,
without a restart.

```sh
code-factory remote setup --hostname console.example.net            # Let's Encrypt, port 443
code-factory remote setup --hostname console.example.net --port 8443 --cert cert.pem --key key.pem
code-factory remote setup --hostname console.example.net --listen-port 8443  # router forwards 443 to 8443 here
code-factory remote setup --hostname console.example.net --auto-cert  # from your own files back to the automatic certificate
code-factory remote terminal on                                     # or off
```

`remote setup` runs the same checks as the console, and the first setup switches the level to LAN + Internet. What
you leave out stays as it is. `--listen-port 0` goes back to listening on the port itself. `--auto-cert` drops your own
files for Let's Encrypt's certificate, and so does `--lets-encrypt`. If the Internet level is off, `remote setup` saves
the hostname and says so: turn on LAN + Internet in the menu bar or the console before adding a passkey. For `--tunnel`,
see [Cloudflare Tunnel](/docs/cloudflare-tunnel/#from-the-cli).

### In the config file

Everything above is kept in the `remote` block of `~/.config/code-factory/config.json`:

```json
"remote": {
  "lan": { "enabled": true, "port": 7391 },
  "internet": {
    "enabled": false,
    "hostname": "console.example.net",
    "port": 443,
    "listenPort": 8443,
    "trustForwardedFor": false
  },
  "allowTerminal": false
}
```

`internet.listenPort` is **Port on the Mac**: left out, the Internet level listens on `internet.port`.
`internet.trustForwardedFor` is **Reaches the Mac through**: `true` for [a tunnel](/docs/cloudflare-tunnel/).
`lan.port` (7391 by default) is set only here. A running Code Factory applies a change to this block within seconds.

## The remote link and the remote token

At the LAN level, a remote device signs in with the **remote token**, which is separate from the token this Mac's own
console uses. You don't type it: it rides in the **remote link**, which is this Mac's LAN address with the token
attached. At the Internet level the remote link is just `https://<your hostname>`: a passkey signs in there, and the
remote token doesn't work. With both levels on (**LAN + Internet**) there are two remote links, the LAN one with its
token and the Internet one without, and you get both.

To get the remote link:

- In the console on this Mac, choose the **Remote** chip in the header, then **Show the remote link and its QR code**.
  Scan the code with a tablet or phone, or open the link on the other device.
- In the menu bar app, choose **Copy remote link**. With two levels on, choose **Copy LAN link** or **Copy Internet
  link** instead.

Only this Mac shows the remote link. A remote device never sees it in its own console. Anyone with the LAN link can
use the console from your network, so treat it like a password.

A browser that opens the LAN console without the token, from a bookmark say, doesn't ask the server anything: it
asks you for the remote link instead.

The first time a new address signs in, this Mac posts a notification (not for a [wall display](/docs/wall-display/)). An address that sends five wrong tokens, failed
passkey sign-ins or bad enrollment links within a minute is blocked for 15 minutes, and the right token or passkey
doesn't lift the block early. On IPv6 the count is by network (the address's /64) rather than by address, since one
device can use any address in its /64: failures from several of them add up, and the block covers them all. The
notification still goes by exact address.

### Signing every device out

Rotating the remote token signs out every device that used it at once, and closes the live terminals they have open.
Each one then needs the new remote link.
Choose **Rotate remote token…** in the menu bar app, or run:

```sh
code-factory remote rotate
```

Rotating doesn't touch [wall displays](/docs/wall-display/), or passkey sessions at the Internet level. To sign one of those devices out, use **Sign out** on
the device, or **Sign out its devices** on its passkey (see [Sessions, signing out and
revoking](#sessions-signing-out-and-revoking)).

## Passkeys at the Internet level

The Internet level is reachable from any address, so a leaked link must not open it. There, each device signs in with
a **passkey** (Face ID, Touch ID, a security key or your password manager), and a passkey can only be added through a
one-time link that **this Mac approves outside the console**.

Until the first passkey is approved, the Internet level is **locked**: it answers only the enrollment page, and
everything else, the console included, is "not found".

![The console's Passkeys dialog: a passkey in use, with when it was added and last used, and one waiting for approval](../../../assets/shots/remote-passkeys.png)

### Adding a passkey

1. On this Mac, open the console, choose the **Remote** chip in its header, then **Passkeys**, then **Add a
   passkey**. It shows an **enrollment link** and its QR code. Or run `code-factory remote enroll`, which prints the
   same link and QR code in the terminal. The link works once, for 5 minutes, and making a new one cancels the old one. Neither works
   unless the Internet level is on. Right after your first Internet setup, the Remote access settings offer **Add a
   passkey** too.
2. On the device, scan the QR code (or open the link) and choose **Make a passkey**. Once the passkey is made, the
   device shows its **ID**, 8 characters such as `3f9a01c2`. The passkey is held as **waiting for approval**: it
   can't sign in yet.
3. On this Mac, approve it, **only when the ID matches the one the device shows**. Whoever opens the enrollment link
   first gets the waiting passkey, so an ID that doesn't match is someone else's device: deny it. This Mac posts a
   notification with the ID, the device's short name (such as "Safari on iPhone") and its address. Choose
   **Passkeys** in the menu bar app, the waiting passkey (listed by its ID and device), then **Approve…** (or
   **Deny…**); the question shows the ID again. Or from the terminal:

   ```sh
   code-factory remote passkeys       # lists them, waiting ones too, with their IDs and devices
   code-factory remote approve <id>
   code-factory remote deny <id>      # discards it
   ```

   If the device says the enrollment link is already used when you didn't use it, someone else got there first:
   deny any passkey waiting on this Mac and make a new link.

   The console can't approve a passkey, on purpose: a browser tab that could approve one could let a device of its
   own in.
4. On the device, open `https://<your hostname>` and choose **Sign in with a passkey**.

Every later device goes through the same steps.

### Passkeys must check it's you

Making a passkey and every sign-in require **user verification**: the device checks who is holding it, with a
fingerprint, a face or a PIN, not just a touch. A passkey that can't do that is refused, so a security key with no
PIN can't be added and doesn't sign in. The sign-in page doesn't name any passkey either: the device finds its own.

If a security key can't sign in, set a PIN on it (in your computer's or phone's security key settings) and add it
again, or add a passkey on another device, such as a phone with Face ID or a password manager. Passkeys added before
this change are kept, but one that can't verify its user, or that the device didn't keep for itself, no longer signs
in: add it again as above.

### Sessions, signing out and revoking

A passkey sign-in lasts **7 days**; then the device signs in again.

To end a session sooner and keep the passkey:

- **On the device**, open **Settings › Remote access** and choose **Sign out** under **This device**. It turns off
  that browser's push notifications if they're on, ends that device's session, and opens the sign-in page, where the
  passkey signs in again at once. Another device signed in with the same synced passkey stays signed in.
- **On this Mac**, choose **Sign out its devices** beside **Revoke** on a passkey in the console's **Passkeys**. Every
  session of that passkey ends and its devices' push notifications are turned off, but the passkey stays approved:
  use it when you're unsure of a session but don't want to add the device again. A remote device can't do this.

To take a device's access away for good, revoke its passkey: in the console's **Passkeys**, the menu bar app's
**Passkeys**, or with `code-factory remote revoke <id>`. Its sessions end at once.

A device's open live terminals close with its session, whichever of these ends it: see [What ends a device's
terminal](#what-ends-a-devices-terminal).

### Passkeys when the hostname or port changes

A passkey belongs to the hostname (and the port, unless it's 443) it was made for. If a change would alter the
hostname, or the port, while passkeys exist, the console warns first ("2 passkeys made for old.example.com will stop
signing in"), and so do the confirmation and `remote setup`. No passkey is deleted: the console's **Passkeys** marks the
old ones, and each device adds a passkey again.

### Upgrading from the remote token

Before passkeys, the Internet level took the remote token. It doesn't any more: after upgrading, every device that
used the Internet level must add a passkey as above. The LAN level still uses the remote token, unchanged.

Passkeys and their sessions are kept in `~/.config/code-factory/passkeys.json`, readable by your user only.

## Push notifications

A phone or tablet that signs in at the Internet level can get **push notifications**: the same notifications this
Mac shows, on the device too. They're for when a job or a Claude terminal you opened (a triage or review terminal, say) **needs
you**, when a job **fails**, and when **a new device signs in**. Tapping one opens the console at the job's or terminal's
window (or at the console itself, for a sign-in). If the device's passkey
session has ended, it signs in at `/login` first and then lands there.

![A phone's console at the Internet level, offering to turn on its push notifications](../../../assets/shots/remote-push.png)

### Installing the console

The console can be installed like an app, in the Dock on a computer or on the Home Screen of a phone or tablet. It
then opens on its own, without the browser's toolbar. It can be installed **on this Mac's own console** and **at the
Internet level**, not at the LAN level (see [Why not at the LAN level](#why-not-at-the-lan-level)).

The console suggests it: wherever the browser can install it, a banner at the top of the console says how, the first
time. Its **✕** closes it for good in that browser. The same offer stays in **Settings › Remote access**, under
**Install the console**, until the console is installed.

- **Chrome or Edge** on a computer, and **Chrome on Android**: choose **Install**, then confirm in the browser's own
  dialog.
- **Safari on macOS** (Sonoma or later), at the Internet level: choose **File › Add to Dock**, then **Add**, and sign
  in with your passkey in the app. On this Mac's own console Safari isn't offered it: a Dock app keeps none of
  Safari's sign-in, and that console has no passkey to sign in with. Use Chrome or Edge there.
- **Safari on an iPhone or iPad**: tap **Share**, then **Add to Home Screen**, then **Add**. On an iPhone or iPad it's
  also what lets the device get push notifications (see below).

Firefox can't install the console, so nothing is suggested there.

The installed console opens on a splash screen, the robot from the app's icon, until it's ready. If you added the
console to an iPhone's or iPad's Home Screen before it had one, the device may show a blank screen first: iOS takes the
picture it opens with when you add the console. To get it, remove Code Factory from the Home Screen and add it again. That
means signing in with your passkey again there, and turning notifications on again.

From the console on a phone you can also open any Claude window's session in the Claude app: **Open in Claude** in
the window's bar (see [Open in Claude](/docs/concepts/jobs/#open-in-claude)).

### Turning them on

On the device, sign in at `https://<your hostname>`, then open **Settings › Remote access** and choose **Turn on
notifications** in **Push notifications**. The browser asks whether to allow notifications: choose **Allow**. Choose
**Turn off notifications** there to stop them on that device.

On an **iPhone or iPad**, only a console added to the Home Screen can get notifications (iOS and iPadOS 16.4 or later).
In Safari the section shows the steps in place of the button:

1. Tap **Share** in Safari's toolbar.
2. Tap **Add to Home Screen**, then **Add**.
3. Open Code Factory from the Home Screen, sign in with your passkey, and turn notifications on there.

On this Mac, the console's **Passkeys** lists under each passkey the devices its **push notifications go to**, by
browser and device (such as **Safari on iPhone**) and since when: a synced passkey (in iCloud Keychain, say) can turn
them on on more than one. Each device turns its own on and off. A device's notifications belong to its passkey: **revoking the passkey turns them off for good**, and its
devices get nothing more. **Sign out** turns off that device's own, and **Sign out its devices** turns off all of
that passkey's.

### How they're sent

Code Factory sends them itself, through the push service of the device's own browser (Apple's, Google's,
Microsoft's or Mozilla's, and no other address), with no other service in between: no ntfy, Pushover or the like sees what your sessions are doing. Each
notification is encrypted for that device, and signed with a key Code Factory made for itself, kept in
`~/.config/code-factory/push-key.pem`, readable by your user only. Only its public half ever reaches a browser.

The notifications on this Mac don't change, and a device that can't be reached never delays them. If a device's push
service says its subscription is gone (the app was removed, say), Code Factory forgets it; turn notifications on again
on that device.

### Why not at the LAN level

Browsers allow push notifications, and installing the console, only on a secure (HTTPS) page. The LAN level is plain
HTTP on an address, so it offers neither. Use the Internet level for them (this Mac's own console can be installed too:
browsers count `127.0.0.1` as secure). The console on this Mac has no push
notifications either: this Mac has its own.

## What a remote device can and can't do

A remote device gets the rest of the console: the queue, Start, Merge, Auto and the accounts' usage. Everything in
a repo's and an account's settings but the folder saves from a remote device (the account, sessions at once, issues per group, the labels, Merge, its model, **Where jobs run**, an account's
name, usage cap and `CLAUDE.md` switches), and so does the **Default model**. **Remove** still works too.

**The live terminal** is off for remote devices unless you allow it. With it off, a remote device can't open a job's
live terminal, type into a session or add an image to it, open or close a blank terminal, or **Sign in** an account. Turn on **Allow the live
terminal from other devices** in the console's Remote access settings (and confirm it on this Mac), or run
`code-factory remote terminal on`, to allow them.

**Sign in** goes with the live terminal, on this Mac and on a worker alike, because a sign-in can switch an account
to another Claude login, whose owner then sees that account's sessions through Remote Control. With the live terminal
off, where an account needs a sign-in a remote device shows a line saying to sign in on this Mac, or to allow the live
terminal, in place of **Sign in**. With it allowed, a remote device can sign in an account the config has (a login
that ended can then be renewed from your phone): claude.ai shows a code, which you paste into the console on that
device. It never signs in an account the config doesn't have, so not in the setup wizard, before there is a config.

![A phone's Accounts at the LAN level with the live terminal off: no Add account, the config folder read-only, and a signed-out account saying to sign in on the Mac](../../../assets/shots/remote-device-accounts.png)

These work only on this Mac, whatever you allow, the live terminal included:

- **The folders.** A remote device never names a folder on this Mac: it can't change a repo's **Folder** or an
  account's **Config folder**, which it shows read-only, with a line saying they change on the Mac. Code Factory runs
  `git` in a repo's folder and starts jobs with an account's config folder, and either can hold settings that run
  commands.
- **Add repo** and **Add account**, which name a folder. A remote device doesn't offer them, and says to add them on
  the Mac.
- Adding, changing, testing and removing [workers](/docs/workers/), [installing tools on
  one](/docs/add-a-worker/#install-the-tools), [signing one in to GitHub](/docs/worker-sign-ins/#github-on-a-worker), finishing an
  account's first-run setup on one with [**First run**](/docs/worker-sign-ins/#accounts-on-a-worker), and ending a worker's setup
  with **Finish**. A remote device sees the **Workers** list read-only.
- Passkeys: adding, listing, approving and revoking them, and **Sign out its devices**. A device can only
  [sign itself out](#sessions-signing-out-and-revoking).
- Remote access itself: changing its settings, rotating the remote token, and creating, replacing and revoking the
  display link. The remote link, the display link and their QR codes show only here.
- The actions that work this Mac itself: the folder picker, which opens on its screen; setup, which writes the first
  config file; and updating Code Factory.

Every device's console shows a **Remote** chip in its header while remote access is on, with its level, so you can
always see that it is.

### When a terminal loses its connection

A live terminal that loses its connection, as when a phone sleeps or changes networks, connects again by itself. It
says *The connection was lost: connecting again…* until its screen is back, and coming back to the page makes it try
at once. The session carries on meanwhile. What you type into the terminal before its screen is back isn't sent.

### What ends a device's terminal

A live terminal open on another device closes, within a second or so, when what let the device in ends:

- its passkey session ends: **Sign out** on the device, **Sign out its devices** or **Revoke** on this Mac, or its 7
  days are up;
- the remote token is rotated, for a device on the LAN level;
- **Allow the live terminal from other devices** is turned off;
- the level it came through is turned off or its settings change, or remote access stops. A device that may still use
  the console opens its terminals again by reloading the page.

The terminal then says that the device's access has ended. Only the view closes: the job or session in it carries on,
and so do the terminals open on this Mac.
