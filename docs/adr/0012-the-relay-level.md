# The Relay level: a relay that routes by SNI, and never decrypts

Many operators can't forward a port to the Mac (carrier-grade NAT, a managed network, a router they don't control) or don't want one open, so the Internet level is out of reach for them. The Relay level reaches the console at a **relay hostname** such as `alice.<relay-domain>` through Code Factory's relay instead. The Mac dials the **relay tunnel** out over TLS, presents a short-lived tunnel token from Code Factory Cloud, and carries a yamux session over it; the relay opens one stream per device connection. No port opens on the Mac.

- **The relay routes by SNI and never decrypts.** Each stream carries the device's raw TLS bytes for the relay hostname. TLS ends on the Mac, with a key the Mac makes once and keeps owner-only in code-factory's folder. Only a certificate request leaves it; Code Factory Cloud answers the DNS-01 challenge and returns the certificate, and the Mac refuses one whose names aren't the relay hostname alone. Code Factory Cloud can't read the console's traffic.
- **Only the Mac turns it on**, as ADR 0003 and ADR 0006 say for every level: from the menu bar or the CLI directly, or as a pending remote change proposed from the Mac's console. Turning it on is refused, with Code Factory Cloud's reason, while the Mac is signed out or the account lacks the relay.
- **The Relay level and the Internet level are alternatives.** The console has one public hostname and one set of passkeys at a time; a config with both on is refused. The LAN level works beside either.
- **The device's address comes only from the tunnel.** Each stream starts with a PROXY protocol v2 header naming the device; the Mac takes the address from there, for the failed-sign-in block and the new-device notice, and never reads `X-Forwarded-For` at the Relay level.
- **It is guarded like the Internet level** (ADR 0005, ADR 0008, ADR 0009): only the relay hostname, passkey sessions and never the remote token, passkeys and push subscriptions bound to the relay hostname, and no folders named.

## Considered options

- **A relay that terminates TLS** (a reverse proxy, as Cloudflare Tunnel is): simpler certificates, but the relay would see every keystroke in the live terminal. Ending TLS on the Mac keeps Code Factory Cloud out of the traffic.
- **The relay hostname's key made by Code Factory Cloud:** saves the certificate request, but the key would leave Code Factory Cloud's hands for the Mac's, and Code Factory Cloud could read the traffic.
- **The Relay level beside the Internet level:** two public hostnames, two sets of passkeys and two push origins for one console; nothing an operator needs that switching between them doesn't give.
- **The device's address from a header the relay adds:** an HTTP header can't be added without decrypting, and a device can send one of its own. The PROXY header comes from the relay, inside the tunnel, before the device's first byte.
