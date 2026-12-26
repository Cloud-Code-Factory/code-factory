---
title: Remote access
description: Open the Code Factory console from a tablet, a phone or another computer, on your own network, over the internet, or through Code Factory's relay.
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

| | LAN level | Internet level | Relay level |
| --- | --- | --- | --- |
| Who can reach it | Devices on your own network only (private and link-local addresses) | Any address, through a port you forward on your router or a tunnel on this Mac | Any address, through Code Factory's relay, with no port opened |
| Addressed by | This Mac's LAN address or its `.local` name | Only the hostname you set | Only your relay hostname |
| Connection | Plain HTTP | Always TLS (HTTPS) | Always TLS (HTTPS), ended on this Mac |
| Default port | 7391 | 443 | 443, on the relay |
| Signs in with | The remote token, in the remote link | A passkey, added from this Mac | A passkey, added from this Mac |
| Needs | Nothing | A public hostname, and a forwarded port or a tunnel | A [Code Factory Cloud](#the-relay-level) account that includes the relay |

**Use the LAN level** when the other device is on the same Wi-Fi or network as this Mac. It needs no router setup
and no certificate.

:::caution[The LAN level is for a network you trust]
The LAN level sends the remote token unencrypted, over plain HTTP. Anyone on the network who can watch its traffic
can take the token and use the console, and with the live terminal allowed, get a shell on this Mac. Turn it on at
home, not on an office's, a café's or a hotel's network: use the Internet level there. The console's Settings and the
remote link page say so beside it, and confirming a change that leaves the LAN level on with the live
terminal allowed says it again.
:::

**Use the Internet level** when you want the console from anywhere. It needs a public hostname and a
way in to this Mac: a port forwarded from your router, which the hostname points at (a dynamic DNS name works), or a
tunnel running on this Mac, such as `cloudflared`. The certificate is automatic behind a tunnel or with port 443
forwarded; otherwise you give your own certificate files. Each device signs in there with a [passkey](#passkeys-at-the-internet-level), never the remote token.

**Use the Relay level** when you want the console from anywhere but can't or won't forward a port: behind
carrier-grade NAT, on a network you don't control, or with no port open on your router at all. It needs a Code
Factory Cloud account that includes the relay, and nothing on your router. It
[isn't available yet](#the-relay-level).

You can run the LAN level beside either of the others: that's the menu bar's **LAN + Internet** and **LAN + Relay**.
The Internet level and the Relay level are alternatives: only one of them is on at a time.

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
- **Relay** (paid): the [Relay level](#the-relay-level), listed once Code Factory Cloud is open. While this Mac is signed
  out, or the account doesn't include the relay, it can't be chosen, and a link beside it goes to where you fix that.
- **Your own hostname** (free): the Internet level.
  - **Hostname**: the public name, alone (no `https://`, port or `/`), that reaches your router or your tunnel. A dynamic
    DNS name works.
  - **Reaches the Mac through**: **Router**, a port you forward, with the ports to forward shown under it; or **Tunnel**,
    a tunnel such as `cloudflared` running on this Mac (see [below](#behind-a-tunnel-trusting-x-forwarded-for)). With
    **Tunnel**, the settings show the **Tunnel config**, the entry for `cloudflared`'s config, with **Copy**. It follows
    what you type; save and confirm the change before you restart the tunnel with it, as that makes the certificate it
    names.
  - **Advanced**, closed unless something in it is set:
    - **Port**: the port devices open; 443 by default.
    - **Port on the Mac**: with a router, leave it empty to use the same port as **Port**. When something else on this
      Mac already has that port (a local web server such as Laravel Herd or Valet often holds 443), have the router
      forward it to a free port here instead, such as 443 → 8443, and give that port here. Devices still open
      `https://<your hostname>`, passkeys still work, and so does Let's Encrypt. With a tunnel, leave it empty for 8443:
      macOS doesn't let Code Factory use a port below 1024 behind a tunnel, and the settings refuse one.
    - **Use my own certificate files**: a certificate and its key, by their paths on this Mac. Code Factory reads them
      again when they change. Without them, Code Factory gets a certificate from Let's Encrypt over the forwarded port
      and renews it, or with a tunnel makes and renews one itself.

**Allow the live terminal from other devices**, below both, is for every level (see
[below](#what-a-remote-device-can-and-cant-do)).

The two choices together make the levels the menu bar app and the CLI name: **On this network** with **Your own
hostname** is LAN + Internet, for example. What you typed for your own hostname stays while you look at **Relay** or
**Off**, and saving with either keeps the hostname, ports and files saved before.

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
With another public port, and no tunnel, the Internet level needs your own certificate and key files (under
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
- **Relay** and **LAN + Relay**, shown only once this Mac is signed in to Code Factory Cloud (see
  [The Relay level](#the-relay-level)).

While remote access is on, at either level, the robot's antenna in the menu bar shows radio waves. With it off, the
robot has none.

The menu bar app is this Mac, so its choice applies at once, with nothing to confirm. **Internet access settings…**
opens the console's Remote access settings. If a level's port is already taken, it is tried again for about 5
seconds; if it is still taken then, the file keeps your choice, the menu and the log say why, and that level starts on
its own once the port is free, as Code Factory keeps trying it in the background.

### From the CLI

The CLI runs on this Mac too, so its changes apply directly. A running Code Factory takes them within seconds,
without a restart.

```sh
code-factory remote setup --hostname console.example.net            # Let's Encrypt, port 443
code-factory remote setup --hostname console.example.net --port 8443 --cert cert.pem --key key.pem
code-factory remote setup --hostname console.example.net --listen-port 8443  # router forwards 443 to 8443 here
code-factory remote setup --hostname console.example.net --listen-port 8443 --tunnel on  # behind a tunnel on this Mac
code-factory remote setup --hostname console.example.net --auto-cert  # from your own files back to the automatic certificate
code-factory remote terminal on                                     # or off
```

`remote setup` runs the same checks as the console, and the first setup switches the level to LAN + Internet. What
you leave out stays as it is: the ports, the certificate and whether a tunnel is on. `--listen-port 0` goes back to
listening on the port itself. `--tunnel on` prints the entry for `cloudflared`'s config, and uses port
8443 on this Mac if you give no `--listen-port` and the port is below 1024, which macOS refuses behind a tunnel; `--tunnel off` goes back to
port forwarding. `--auto-cert` drops your own files for the certificate Code Factory makes behind a tunnel, or Let's
Encrypt's without one; `--lets-encrypt` does the same without a tunnel, and is refused with one. If the Internet level is off, `remote setup` saves the hostname and says
so: turn on LAN + Internet in the menu bar or the console before adding a passkey.

### Passkeys when the hostname or port changes

A passkey belongs to the hostname (and the port, unless it's 443) it was made for. If a change would alter the
hostname, or the port, while passkeys exist, the console warns first ("2 passkeys made for old.example.com will stop
signing in"), and so do the confirmation and `remote setup`. No passkey is deleted: each device adds one again.

### Behind a tunnel: trusting X-Forwarded-For

Behind a tunnel or proxy on this Mac (`cloudflared`, say), every request reaches Code Factory from the Mac itself.
Without help, that means one stranger failing to sign in five times in a minute locks out every device, you
included, and the new-device notification and the passkey list show a loopback address (`::1`) in place of the
device's.

**Reaches the Mac through: Tunnel** in the console's settings (`internet.trustForwardedFor` in the config file) fixes that.
With it on:

- **The Internet level listens on this Mac's loopback addresses only** (`127.0.0.1` and `::1`), so only a program on
  this Mac, such as the tunnel, can reach it. Port forwarding to it stops working. On a Mac with IPv6 turned off, it
  listens on `127.0.0.1` alone, and the console's Remote access settings say so: point the tunnel at `127.0.0.1`
  rather than `localhost`.
- Code Factory takes each device's address from the **last** `X-Forwarded-For` entry, the one the tunnel adds. Without
  the header, or when that entry is a loopback address or `0.0.0.0`, it uses the address the request came from. It doesn't read `Cf-Connecting-IP`, `X-Real-IP` or
  `Forwarded`.
- That address is used only for the block after five failures, the share of sign-ins each address may have under way,
  the new-device notification and the address shown with a passkey. **It never decides who gets in**: the hostname,
  the passkey and the other checks stay exactly as they are.

Anyone who can reach the port can put any address in `X-Forwarded-For`, which would let them dodge the block. That is
why the setting also moves the listener to loopback: the header is trusted only because nothing but a program on this
Mac can send it. Don't turn it on with port forwarding, which it breaks anyway, and keep other programs on this Mac
that you don't trust from talking to the port. The tunnel must open the HTTPS itself and add `X-Forwarded-For`, as
`cloudflared` does. A tunnel that passes the encrypted traffic straight through (`ssh -R`, or a plain TCP tunnel) adds
no header, so the browser's own `X-Forwarded-For`, whatever it says, would be trusted: leave the setting off with one.

Let's Encrypt can't reach the Mac through a tunnel to issue the certificate, so with the setting on and no certificate
files of your own, Code Factory makes the certificate itself (see [Why it works](#why-it-works)).

Turning it on or off is a change you [confirm on this Mac](#in-the-consoles-settings), either way.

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
  "relay": { "enabled": false },
  "allowTerminal": false
}
```

`relay.enabled` is the Relay level. Turning it on in the file alone doesn't check the account: use the menu bar or
`code-factory remote relay on`, which do. A file with both `internet.enabled` and `relay.enabled` on is refused.

`internet.listenPort` is **Port on the Mac**: left out, the Internet level listens on `internet.port`.
`lan.port` (7391 by default) is set only here. A running Code Factory applies a change to this block within seconds.

## The Relay level

:::note[Not available yet]
Code Factory Cloud isn't open yet, so there is no account to sign in to and the Relay level can't be turned on. Until
it opens, the console and the menu bar app don't show it, and `code-factory cloud` and `code-factory remote relay on`
say that it isn't available yet. This section describes how it works once it is.
:::

The Relay level reaches the console from anywhere through **Code Factory's relay**, with no port opened on this Mac or
your router. This Mac dials a connection out to the relay, the **relay tunnel**, and keeps it open; a device opens
the console at your **relay hostname**, `https://<relay hostname>`, and the relay passes its connection down the
tunnel to this Mac. Each device signs in with a [passkey](#passkeys-at-the-internet-level), as at the Internet level.

![The console's Remote access settings with On this network on and Relay chosen: connected, with the relay link and its QR code shown](../../../assets/shots/remote-relay.png)

### What it needs

A **Code Factory Cloud** account that includes the relay. Code Factory Cloud is Code Factory's hosted service, and you
sign this Mac in to it with GitHub. The account gets a relay hostname from your GitHub login when it first includes
the relay, and keeps it if you rename yourself on GitHub. Until this Mac signs in, Code Factory never
contacts Code Factory Cloud.

### Signing in to Code Factory Cloud

In the console on this Mac, open **Settings › Cloud**. Code Factory is free and needs no account; the tab lists what is
paid: **Relay**, by subscription, and **Cloud workers**, billed by use. Choose **Sign in**: it shows a code and opens
GitHub's page, where you enter it. Once signed in, the tab says whether your account includes the relay (and its relay
hostname) and [cloud workers](/docs/workers/#cloud-workers), and shows your GitHub login, **Your account**, the account page
where you subscribe, change your plan or cancel, and **Sign out**. With cloud workers it also shows their usage this month
against your spend cap, and where the Code Factory GitHub App is installed. The tab shows once Code Factory Cloud is open.

On a remote device, the tab shows only while this Mac is signed in, and only links to **Your account** and the status
page: a remote device can't sign this Mac in or out.

If the relay or signing in doesn't work, the tab's last line links to **Code Factory Cloud's status**, at
[status.codefactory.cloud](https://status.codefactory.cloud), which says whether the service is down.

Signing in sends this Mac's name, the one in **System Settings › General › About** (or its hostname, when that can't be
read), and your account keeps it, so you can tell your Macs apart. The tab says which name, above **Sign in** and
while the code is shown. If you rename this Mac later, sign out and in again to update it.

Or from the CLI:

```sh
code-factory cloud sign-in    # prints an address, a code to enter there and the name it sent, and waits
code-factory cloud status     # the account, and whether it includes the relay
code-factory cloud sign-out   # turns the Relay level off, and revokes and removes this Mac's token
```

### Turning it on

The Relay level is turned on only from this Mac, as every level is:

- **The menu bar app**: **Remote access**, then **Relay** or **LAN + Relay**. Those two show once this Mac is signed
  in to Code Factory Cloud. If the account is refused (signed out, or it doesn't include the relay), a dialog, **The
  Relay level didn't turn on**, says why, with **Open Settings…** to fix it: it opens
  the **Cloud** tab when the account is why.
- **The CLI**:

  ```sh
  code-factory remote relay on    # or off
  code-factory remote status      # the level on, and the Relay level's status
  ```

  `remote relay on` checks the account first and refuses with Code Factory Cloud's reason when this Mac is signed out
  or the account lacks the relay. It also refuses while the Internet level is on: turn that off first.
- **The console's Settings**: in **Settings › Remote access**, choose **Relay** under **From anywhere** and **Save**. Like
  any change that lets more in, it [waits for you to confirm it on this Mac](#in-the-consoles-settings), in the menu
  bar's dialog or with `code-factory remote confirm`. While it can't be chosen, a link beside it says why: **Sign in on
  the Cloud tab**, or **Subscribe on your account page**.

A running Code Factory dials the relay within seconds; turning it off closes the relay tunnel within seconds, and the
console on this Mac and running jobs carry on.

Then add a passkey for each device, as [below](#adding-a-passkey): `code-factory remote enroll` and the console's
**Passkeys** make the enrollment link for your relay hostname. Passkeys and push notifications belong to the relay
hostname, so passkeys made at the Internet level don't sign in there, nor the other way round.

### Its status and its link

The menu bar's **Remote access** shows a status line while the Relay level is on, the same one `code-factory remote
status` prints:

- **The Relay level: connected, at https://…**: devices reach the console at the relay link.
- **The Relay level: reconnecting. The last error: …**: the tunnel dropped or didn't open, and this Mac tries again
  by itself. With two Macs signed in to one account, the first to turn the Relay level on keeps the relay hostname: the
  other shows this, naming that Mac, until you turn the Relay level off there.
- **The Relay level: down. …**: Code Factory Cloud refuses it, with the reason (signed out, the account lacks the
  relay or its subscription lapsed, say), until you put the account right.

The console's **Settings › Remote access** shows the same status under **Relay**, with the relay link,
`https://<relay hostname>`, **Copy**, and **Show QR code**. In the menu bar app, **Copy remote link** copies it at **Relay**; at
**LAN + Relay**, choose **Copy LAN link** or **Copy Relay link**.

### The relay can't read your traffic

The relay never decrypts. TLS ends on this Mac: the relay routes each connection by the hostname the device asks for
and passes the encrypted bytes through. The relay hostname's key is made on this Mac and never leaves it (it's kept in
`~/.config/code-factory`, readable by your user only); only a certificate request goes to Code Factory Cloud, which
gets the certificate, and this Mac refuses one that names anything but your relay hostname. So neither the relay nor
Code Factory Cloud can see the console or the live terminal. That's the difference from a
[Cloudflare Tunnel](#without-port-forwarding-a-cloudflare-tunnel), whose servers decrypt the traffic.

Each device's own address reaches this Mac from the relay, inside the tunnel, so the failed-sign-in block and the
new-device notification work per device, as with port forwarding. A device can't set it with a header of its own.

### Compared with forwarding a port

| | Internet level (a forwarded port) | Relay level |
| --- | --- | --- |
| Your router | A port forwarded to this Mac, and a public address (no CGNAT) | Nothing: this Mac dials out |
| Hostname | Yours, pointed at your router (a dynamic DNS name works) | Your relay hostname, from your Code Factory Cloud account |
| Certificate | Let's Encrypt over the forwarded port 443, or your own files | Made for you, its key kept on this Mac |
| Who sees the traffic | Only this Mac | Only this Mac: the relay passes it through encrypted |
| Costs | Nothing | A Code Factory Cloud account that includes the relay |
| Depends on | Your router and DNS | Code Factory's relay being up |

## Without port forwarding: a Cloudflare Tunnel

The [Relay level](#the-relay-level) needs no port forwarding and no setup on your router. If you'd rather use your
own domain, read on. Port forwarding needs your router to own a public address. Many ISPs put home routers behind **carrier-grade NAT
(CGNAT)**: if your router's WAN address starts with 100.64 to 100.127, inbound connections never reach it, and no
router setting can change that. A **Cloudflare Tunnel** gets round it: `cloudflared` on this Mac connects out to
Cloudflare, and Cloudflare passes your hostname's requests back through that connection. It's free, and it needs a
domain whose DNS is on Cloudflare.

Cloudflare decrypts the traffic at its servers before passing it on over the tunnel, so it can see the console,
the live terminal included.

1. Install `cloudflared` and sign it in to your domain:

   ```sh
   brew install cloudflared
   cloudflared tunnel login
   ```

2. Create the tunnel and its DNS record, with your own hostname in place of `console.example.net`:

   ```sh
   cloudflared tunnel create code-factory
   cloudflared tunnel route dns code-factory console.example.net
   ```

3. Point the Internet level at the tunnel. In **Settings › Remote access**, choose **Your own hostname**, type the
   hostname, and under **Reaches the Mac through** choose **Tunnel**. It uses port 8443 on this Mac unless you set another
   under **Advanced**. Save, then confirm it on this Mac. Or from the CLI, which also turns on the LAN level the first
   time:

   ```sh
   code-factory remote setup --hostname console.example.net --port 443 --listen-port 8443 --tunnel on
   ```

   There is no certificate to make: Code Factory makes it, and renews it.

   ![The console's Remote access settings with Your own hostname through a tunnel, and the Tunnel config to copy](../../../assets/shots/remote-tunnel.png)

4. Write `~/.cloudflared/config.yml`, with the tunnel ID `tunnel create` printed and your home folder. The entry for
   your hostname is the one the settings show under **Tunnel config**, and the CLI prints: copy it from there.

   ```yaml
   tunnel: <tunnel ID>
   credentials-file: /Users/<you>/.cloudflared/<tunnel ID>.json
   ingress:
     - hostname: console.example.net
       service: https://localhost:8443
       originRequest:
         originServerName: console.example.net
         caPool: /Users/<you>/.config/code-factory/tunnel-ca.pem
     - service: http_status:404
   ```

   Then, with Code Factory running, run it, and keep it running: `cloudflared tunnel run code-factory`, or a LaunchAgent
   that runs the same command at login.

5. Add a passkey as [below](#adding-a-passkey).

If you set a tunnel up with a certificate of your own, it goes on working as it is. To switch, run `code-factory remote
setup --hostname console.example.net --tunnel on --auto-cert`, put the new `caPool` in the tunnel's config, and restart
the tunnel.

### Why it works

`cloudflared` connects to `https://localhost:8443` but asks for `console.example.net` (`originServerName`), and
checks Code Factory's certificate against the certificate authority (CA) Code Factory made on this Mac (`caPool`). So the
link from `cloudflared` to Code Factory is verified too. Don't use `noTLSVerify` in its place. That CA signs nothing but
this certificate, isn't added to your keychain, and its key stays in `~/.config/code-factory`, readable by your user
only. Browsers never see either: they get Cloudflare's certificate.

Requests arrive with the Host `console.example.net` and the Origin `https://console.example.net`, as they do through a
router's port forward. Code Factory admits them the same way, and passkeys work unchanged. Each request still needs a
passkey sign-in: coming in through `cloudflared` on this Mac doesn't let it skip one.

### What to know about a tunnel

- **Cloudflare sees everything.** It decrypts the traffic at its servers, the live terminal included.
- **Keep Reaches the Mac through on Tunnel.** Each request reaches Code Factory from `cloudflared` on this Mac. With
  [the setting](#behind-a-tunnel-trusting-x-forwarded-for) (`internet.trustForwardedFor`) off, every device shows up with
  a loopback address: everyone shares one failed-sign-in block (five failures within a minute block every device), and
  the new-device notification and the passkey list show `127.0.0.1` or `::1`, not the device's address. The setting also
  makes the Internet level listen on this Mac's loopback addresses only, so the tunnel is the only way to reach the port:
  no router can forward to it, and no other device on your network can reach it. That's what keeps anyone from picking
  the address they appear to come from.
- **The certificate renews itself.** The CA file the tunnel's config names stays the same, so there is nothing to
  restart. If the CA's files (`tunnel-ca.pem` and `tunnel-ca-key.pem` in `~/.config/code-factory`) are deleted or can't be
  read, Code Factory makes a new CA, and the console's Remote access settings say to restart the tunnel, which reads the
  file only as it starts.

## The remote link and the remote token

At the LAN level, a remote device signs in with the **remote token**, which is separate from the token this Mac's own
console uses. You don't type it: it rides in the **remote link**, which is this Mac's LAN address with the token
attached. At the Internet level the remote link is just `https://<your hostname>`: a passkey signs in there, and the
remote token doesn't work. With both levels on (**LAN + Internet**) there are two remote links, the LAN one with its
token and the Internet one without, and you get both.

To get the remote link:

- In the console on this Mac, choose the **Remote** chip in the header, then **Show the remote link and its QR code**.
  Scan the code with a tablet or phone, or open the link on the other device.
- In the menu bar app, choose **Copy remote link**. With two levels on, choose **Copy LAN link**, or **Copy Internet
  link** (**Copy Relay link** at LAN + Relay) instead.

Only this Mac shows the remote link. A remote device never sees it in its own console. Anyone with the LAN link can
use the console from your network, so treat it like a password.

A browser that opens the LAN console without the token, from a bookmark say, doesn't ask the server anything: it
asks you for the remote link instead.

The first time a new address signs in, this Mac posts a notification (not for a [wall display](#a-wall-display)). An address that sends five wrong tokens, failed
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

Rotating doesn't touch [wall displays](#a-wall-display), or passkey sessions at the Internet level. To sign one of those devices out, use **Sign out** on
the device, or **Sign out its devices** on its passkey (see [Sessions, signing out and
revoking](#sessions-signing-out-and-revoking)).

## A wall display

A **wall display** is a page for a screen that's always on, such as a small screen on a Raspberry Pi, a monitor or a
TV. It shows what Code Factory is doing, and can't change anything: there is nothing on it to press.

![A wall display: two running jobs, one failed, what is up next in three repos, and at the foot a graph of the CPU and memory of the worker it is on, the accounts, the workers and the Mac](../../../assets/shots/wall-display.png)

- **Needs you** takes over the whole screen as soon as something waits on you, with what has waited longest large.
- **Running now** lists each running job, the machine it runs on, for how long, and its status.
- **Failed** is a line that stays until you dismiss the job in the console.
- **Up next** is the next item in the queue of up to three repos, those with Auto on first.
- At the foot are how much is left of each account's usage limits, how the workers are, the CPU and memory each machine
  uses now, and when this Mac last answered. The figures turn amber or red when the console's do. A worker that isn't
  ready, or has no current figures, shows only how it is.
- **On a worker's own screen**, two graphs show that worker's CPU and memory over the last 30 minutes, with a gap for any time
  without figures. They start empty when Code Factory starts, and are hidden while **Needs you** has the screen.

The graphs show only on a [worker's](/docs/workers/) own screen, whether you set the display up from Settings or by hand. This
Mac tells which worker it is by the address the display asks from, so there is nothing to set. A TV, a tablet or any
other screen that isn't a worker shows every machine's current figures and no graph, and so does one whose address more
than one worker has.

When this Mac can't be reached, the jobs give way to a message with the time it last answered, and the page comes back
by itself. It's made for 800 × 480, fills any larger screen, and goes light or dark with the device.

:::caution[Titles are readable on the screen and on the network]
A wall display shows the titles of your issues and pull requests, private repos' included, to anyone who can see the
screen. It works at the LAN level, which is plain HTTP, so anyone who can watch the network's traffic can read them too,
and take the display link's token, which opens the wall display and nothing else.
:::

### Creating and opening the display link

The wall display works only while **On this network** (the LAN level) is on, never at the Internet or Relay level.

1. In the console on this Mac, open **Settings › Remote access** and choose **Create a display link**.
2. Confirm it in the menu bar app's dialog, or with `code-factory remote confirm`.
3. Choose **Show the display link and its QR code**, and open the link in the browser of the screen.

Every screen uses the same display link. The page keeps its token in that browser, apart from the console's, so later
the address without the token (`http://<this Mac>:7391/display`) is enough there. The page with the link shows it with
this Mac's address and with its `.local` name. Use the name if the address can change, and keep to the one you opened: a
browser keeps the token for each separately.

### Replacing and revoking it

Both are in **Settings › Remote access** on this Mac, and neither signs a console out:

- **Replace the display link** makes a new one, once you confirm it as above. Every wall display stops, and needs the
  new link.
- **Revoke the display link** stops every wall display at once.

A wall display [set up from Settings](#on-a-worker-from-settings) can be sent the new link from here: once you have
confirmed it, **Send the new link to** names the workers that still have the old one. One that couldn't be reached is named
with the reason, and stays offered. Revoking changes nothing on them: they show nothing until there is a new link.

A wall display whose link no longer works says so, and stops asking this Mac.
[Rotating the remote token](#signing-every-device-out) leaves wall displays working.

### On a worker, from Settings

A Raspberry Pi that is a [worker](/docs/workers/) and has a screen can show the wall display on it, set up from this Mac's
console. Open the Pi in **Settings › Workers**. Under **Wall display**, **Set up** looks at the Pi and changes nothing. It
needs:

- **On this network** turned on, and a [display link](#creating-and-opening-the-display-link).
- Raspberry Pi OS with its own desktop, labwc, and Chromium, both there unless you chose the Lite version.
- A connected screen.
- The user sessions run as, logged in to the desktop now and automatically at each start.
- The Pi to reach this Mac's wall display over the network.

Each thing that is missing is named with the step that fixes it, which is yours to do: Code Factory changes none of them.
Screen blanking that is on is only a warning. With nothing missing, you see the commands, and **Run these commands** runs
them. The display opens on the screen at once, with no restart, and running sessions go on. From then on it opens each time
the Pi starts, once this Mac answers. It opens this Mac by its `.local` name, or by its address when the Pi can't find that
name. If it uses the address and that changes, choose **Repair**.

![A worker's Wall display in the console, before it is set up: a warning that the screen goes blank after a while, who can read the display token, and the commands to run](../../../assets/shots/workers-wall-display.png)

:::caution[Sessions on that worker can read the display token]
The display runs as the same user as the sessions there, so a session can read its token. The token opens the wall display
and nothing else, but the display shows the titles of all your repos' work, also of repos you don't allow on workers. If
that is too much, [set it up by hand](#on-a-raspberry-pi-by-hand) with a user of its own.
:::

It uses no `sudo`, and writes only files of its own: the folder `~/.code-factory/wall-display`, with a page that opens the
display link, readable by that user alone, a start script and a browser profile apart from yours, and
`~/.config/autostart/code-factory-wall-display.desktop`, which starts it with the desktop.

Once it is set up, the same place says whether its browser is open and when the Pi last read what it shows, and has:

- **Repair**, which checks the Pi again, writes the files again and opens the display again.
- **Remove**, which closes its browser and deletes its files and that browser's profile, and nothing else.

Only the console on this Mac can do any of this.

### On a Raspberry Pi, by hand

For a Pi that isn't a worker, or to keep the display apart from a worker's sessions. With Raspberry Pi OS and its desktop, Chromium can show the wall display full screen from boot. Log the Pi in to the
desktop by itself, and turn screen blanking off, both in `sudo raspi-config`. Open the display link once in Chromium on
the Pi, then add this to `~/.config/labwc/autostart`, with your Mac's name or address as in the link you opened:

```sh
(
  url=http://studio.local:7391/display
  until curl -fs -o /dev/null "$url"; do sleep 5; done
  chromium --kiosk --noerrdialogs --no-first-run --force-dark-mode "$url"
) &
```

- The `until` line waits for the Mac, which may be off or asleep when the Pi starts: Chromium itself wouldn't load the
  page again. Once the page is open it keeps trying on its own.
- `--force-dark-mode` makes it dark. Leave it out for light.
- The address there has no token on purpose: other users of the Pi can read a running command's arguments.

If the Pi is also a [worker](/docs/workers/), run the browser as a **different Linux user** from the one sessions run
as. A session can read its own user's files, the browser's stored token among them.

## Passkeys at the Internet level

The Internet level is reachable from any address, so a leaked link must not open it. There, each device signs in with
a **passkey** (Face ID, Touch ID, a security key or your password manager), and a passkey can only be added through a
one-time link that **this Mac approves outside the console**.

Everything in this section works the same at the [Relay level](#the-relay-level), at your relay hostname.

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

### Changing the hostname

A passkey belongs to the hostname it was made on. If you change the hostname, the old passkeys stop working
(the console's **Passkeys** marks them), and each device adds a passkey again. See
[Passkeys when the hostname or port changes](#passkeys-when-the-hostname-or-port-changes).

### Upgrading from the remote token

Before passkeys, the Internet level took the remote token. It doesn't any more: after upgrading, every device that
used the Internet level must add a passkey as above. The LAN level still uses the remote token, unchanged.

Passkeys and their sessions are kept in `~/.config/code-factory/passkeys.json`, readable by your user only.

## Push notifications

A phone or tablet that signs in at the Internet level, or the Relay level, can get **push notifications**: the same notifications this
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
  one](/docs/workers/#install-the-tools), [signing one in to GitHub](/docs/workers/#github-on-a-worker), finishing an
  account's first-run setup on one with [**First run**](/docs/workers/#accounts-on-a-worker), and ending a worker's setup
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
