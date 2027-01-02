---
title: Cloudflare Tunnel
searchTitle: Reach Code Factory from anywhere with a Cloudflare Tunnel
description: Open the Code Factory console from anywhere without forwarding a port, through a Cloudflare Tunnel on your Mac, with why it works and what to know about it.
---

A **Cloudflare Tunnel** is a way in to the [Internet level](/docs/remote-access/#the-levels) of remote access when you
can't forward a port on your router. `cloudflared` on this Mac connects out to Cloudflare, and Cloudflare passes your
hostname's requests back through that connection. It's free, and it needs a domain whose DNS is on Cloudflare.

Port forwarding needs your router to own a public address. Many ISPs put home routers behind **carrier-grade NAT
(CGNAT)**: if your router's WAN address starts with 100.64 to 100.127, inbound connections never reach it, and no
router setting can change that. A tunnel gets round it.

:::caution[Cloudflare sees everything]
Cloudflare decrypts the traffic at its servers before passing it on over the tunnel, so it can see the console, the live
terminal included.
:::

## Setting it up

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
   hostname, and under **Reaches the Mac through** choose **Tunnel**. Save, then [confirm it on this
   Mac](/docs/remote-access/#in-the-consoles-settings). Or do it [from the CLI](#from-the-cli).

   There is no certificate to make: Code Factory makes it, and renews it.

   ![The console's Remote access settings with Your own hostname through a tunnel, and the Tunnel config to copy](../../../assets/shots/remote-tunnel.png)

4. Write `~/.cloudflared/config.yml`, with the tunnel ID `tunnel create` printed and your home folder. The entry for
   your hostname is the one the settings show under **Tunnel config**, with **Copy**, and the CLI prints: copy it from
   there. It follows what you type in the settings.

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

5. With Code Factory running and the change in step 3 confirmed, which makes the certificate the config names, run the
   tunnel, and keep it running: `cloudflared tunnel run code-factory`, or a LaunchAgent that runs the same command at
   login. If you change the entry later, save and confirm first here too, then restart the tunnel.

6. [Add a passkey](/docs/remote-access/#adding-a-passkey) for each device.

### The port on this Mac

The tunnel reaches Code Factory on port 8443 of this Mac, unless you set another as **Port on the Mac**, under
**Advanced**. macOS doesn't let Code Factory use a port below 1024 behind a tunnel, and the settings refuse one.

### From the CLI

```sh
code-factory remote setup --hostname console.example.net --port 443 --listen-port 8443 --tunnel on
```

It applies at once, and prints the entry for `cloudflared`'s config. The first setup turns on the LAN level too. Without
`--listen-port` it uses port 8443 when the public port is below 1024. `--tunnel off` goes back to port forwarding, and
leaving `--tunnel` out keeps what is set.

### If you have a certificate of your own

A tunnel set up with your own certificate files goes on working as it is. To switch to the certificate Code Factory
makes, run `code-factory remote setup --hostname console.example.net --tunnel on --auto-cert`, put the new `caPool` in
the tunnel's config, and restart the tunnel. (`--lets-encrypt` is refused with a tunnel.)

## Why it works

Let's Encrypt can't reach the Mac through a tunnel to issue a certificate, so Code Factory makes one itself, signed by a
certificate authority (CA) it made on this Mac. `cloudflared` connects to `https://localhost:8443` but asks for
`console.example.net` (`originServerName`), and checks the certificate against that CA (`caPool`). So the link from
`cloudflared` to Code Factory is verified too. Don't use `noTLSVerify` in its place. That CA signs nothing but this
certificate, isn't added to your keychain, and its key stays in `~/.config/code-factory`, readable by your user only.
Browsers never see either: they get Cloudflare's certificate.

Requests arrive with the Host `console.example.net` and the Origin `https://console.example.net`, as they do through a
router's port forward. Code Factory admits them the same way, and passkeys work unchanged. Each request still needs a
passkey sign-in: coming in through `cloudflared` on this Mac doesn't let it skip one.

## What to know about a tunnel

- **Keep Reaches the Mac through on Tunnel** for as long as you use one. It is what tells your devices apart, and keeps
  the port closed to everything but this Mac: see [below](#behind-a-tunnel-trusting-x-forwarded-for).
- **The certificate renews itself.** The CA file the tunnel's config names stays the same, so there is nothing to
  restart. If the CA's files (`tunnel-ca.pem` and `tunnel-ca-key.pem` in `~/.config/code-factory`) are deleted or can't be
  read, Code Factory makes a new CA, and the console's Remote access settings say to restart the tunnel, which reads the
  file only as it starts.

## Behind a tunnel: trusting X-Forwarded-For

Behind a tunnel or proxy on this Mac, `cloudflared` or another, every request reaches Code Factory from the Mac itself.
Without help, that means one stranger failing to sign in five times in a minute locks out every device, you
included, and the [sign-in notification](/docs/remote-access/#when-a-device-signs-in) and the passkey list show a loopback address (`127.0.0.1` or `::1`) in place
of the device's.

**Reaches the Mac through: Tunnel** in the console's settings (`internet.trustForwardedFor` in the config file) fixes that.
With it on:

- **The Internet level listens on this Mac's loopback addresses only** (`127.0.0.1` and `::1`), so only a program on
  this Mac, such as the tunnel, can reach it: no router can forward to it, and no other device on your network can reach
  it. On a Mac with IPv6 turned off, it listens on `127.0.0.1` alone, and the console's Remote access settings say so:
  point the tunnel at `127.0.0.1` rather than `localhost`.
- Code Factory takes each device's address from the **last** `X-Forwarded-For` entry, the one the tunnel adds. Without
  the header, or when that entry is a loopback address or `0.0.0.0`, it uses the address the request came from. It
  doesn't read `Cf-Connecting-IP`, `X-Real-IP` or `Forwarded`.
- That address is used only for the block after five failures, the share of sign-ins each address may have under way,
  the sign-in notification and the address shown with a passkey. **It never decides who gets in**: the hostname,
  the passkey and the other checks stay exactly as they are.

Anyone who can reach the port can put any address in `X-Forwarded-For`, which would let them dodge the block. That is
why the setting also moves the listener to loopback: the header is trusted only because nothing but a program on this
Mac can send it. Don't turn it on with port forwarding, which it breaks anyway, and keep other programs on this Mac
that you don't trust from talking to the port.

**With another tunnel**, it must open the HTTPS itself and add `X-Forwarded-For`, as `cloudflared` does. A tunnel that
passes the encrypted traffic straight through (`ssh -R`, or a plain TCP tunnel) adds no header, so the browser's own
`X-Forwarded-For`, whatever it says, would be trusted: leave the setting off with one.

Turning it on or off is a change you [confirm on this Mac](/docs/remote-access/#in-the-consoles-settings), either way.
