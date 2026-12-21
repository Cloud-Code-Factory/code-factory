# The Internet level signs in with passkeys, approved outside the console

> Amended: a passkey requires user verification (a fingerprint, a face or a PIN), both when it is made and at every sign-in, and a sign-in is discoverable: the device picks its passkey, and the server names none.
>
> Amended: the Mac approves a passkey by matching its ID (8 hex characters), which the device shows once it has made the passkey, with the ID the menu bar, the notification and the CLI show beside the device's short name; one whose ID doesn't match is denied.
>
> Amended: Sign out on a device ends its passkey session, and Sign out its devices on the Mac's console ends every session of a passkey. Like revoking, it lets fewer in, so the console may do it.

At the Internet level the console is reachable from any address, so a leaked remote link opens it. We now ask for a passkey there, and the Internet level stops taking the remote token. The LAN level keeps the remote token, because it runs over plain HTTP on IP addresses and the `.local` name, where a passkey can't work. The console can show an enrollment link, but only the menu bar app or the CLI can approve the device that opens it. It's the same reason ADR 0003 gives for keeping the switch off the page: approving a device lets more in, and a compromised tab must not be able to do that. Revoking a passkey lets fewer in, so the console may do it too.

## Considered options

- **Passkeys alongside the remote token:** an easier upgrade, but a leaked token would still open the Internet level.
- **Approve on the local page, as first proposed:** fewer moving parts, but one compromised tab could enroll a device of its own.
- **Passkeys at the LAN level too:** a passkey needs HTTPS on a real hostname, so the LAN level would need certificates for `.local` names.
