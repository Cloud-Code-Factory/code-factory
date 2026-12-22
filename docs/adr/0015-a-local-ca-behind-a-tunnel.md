# Behind a tunnel, Code Factory signs its own certificate with a local CA

> Amends [ADR 0003](0003-remote-access-on-its-own-listener.md): the Internet level's certificate has a third source, beside Let's Encrypt and the operator's files.

Behind a tunnel on the Mac such as cloudflared, Let's Encrypt can't reach the Internet level to check the hostname, so the operator had to make a certificate by hand, and make it again before it ran out. Only the tunnel ever sees that certificate: devices get the tunnel provider's. So with `remote.internet.trustForwardedFor` on and no certificate files, Code Factory now makes it: a **tunnel CA**, kept in its own folder, signs a certificate for the Internet hostname, and the tunnel's config names the CA's file (cloudflared's `caPool`).

cloudflared reads `caPool` only when it sets up its connection to the Mac, so the file must not change at a renewal. That is why there is a CA rather than one self-signed certificate: the CA lasts 20 years, and the certificate 90 days, renewed 30 days before its end, and issued anew from the same CA when the hostname changes. The CA can't sign another CA, signs nothing but this certificate, and is never added to the keychain or a trust store. Every file is readable by the owner only.

Files that are missing or can't be used are made again. A new CA breaks a running tunnel until it is restarted, so it is logged and shown as a remote access notice.

The Mac's console and the CLI show the ingress entry, written once, in the server. It names a path on the Mac, so a remote device never gets it (ADR 0009).

## Considered options

- **A long-lived self-signed certificate:** one file fewer, but a renewal or a new hostname would change the file the tunnel trusts, and need the tunnel restarted.
- **`noTLSVerify` in the tunnel's config:** nothing to make, but any program on the Mac that takes the port could stand in for the console.
- **Let's Encrypt with a DNS challenge:** a publicly trusted certificate no device would see, for the price of the operator's DNS credentials.
