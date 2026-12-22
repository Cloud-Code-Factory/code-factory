import { type FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { type CloudStatus, getRemoteAccess, type PendingElsewhere, type RelayStatus, type RemoteAccess, type RemoteChange, type RemoteSettings, saveRemoteAccess } from "./api";
import { Actions, CheckField, Field } from "./Field";
import { Modal } from "./Modal";
import { errorMessage } from "./Pending";
import { Passkeys } from "./Remote";

const POLL_MS = 2000; // how often a pending change is checked on while it waits

const levelLabels: Record<string, string> = { "": "Off", LAN: "LAN", Internet: "Internet", "LAN and Internet": "LAN + Internet", Relay: "Relay", "LAN and Relay": "LAN + Relay" };

// hasLAN is whether level has the LAN level on: it sends the remote token over plain HTTP.
function hasLAN(level: string): boolean {
  return level === "LAN" || level === "LAN and Internet" || level === "LAN and Relay";
}

// isRelay is whether level turns the Relay level on (ADR 0012).
function isRelay(level: string): boolean {
  return level === "Relay" || level === "LAN and Relay";
}

// relayUnavailable is why the Mac's Code Factory Cloud account can't have the Relay level on, as GET /api/cloud says
// it; "" when it can, or when Code Factory Cloud didn't answer (the server judges a proposal then).
function relayUnavailable(cloud: CloudStatus): "signedOut" | "noRelay" | "" {
  if (!cloud.signedIn) return "signedOut";
  if (cloud.account && !cloud.account.relay) return "noRelay";
  return "";
}

// relayLine is the Relay level's status as Remote access settings say it, the error only where the server gives it
// (the Mac's console).
function relayLine(r: RelayStatus): string {
  switch (r.state) {
    case "connected":
      return "Connected: devices reach the console at the relay link, where a passkey signs in.";
    case "reconnecting":
      return r.error ? `Reconnecting. The last error: ${r.error}` : "Reconnecting.";
    case "down":
      return r.error ? `Down: ${r.error}` : "Down.";
  }
  return "";
}

// RelayLevel is the Relay level's part of Remote access settings: its status, the relay link and its QR code while it
// has a relay hostname, and on the Mac's console why it isn't available (signed out of Code Factory Cloud, or no
// relay on the account).
function RelayLevel({ view, cloud }: { view: RemoteAccess; cloud: CloudStatus | null }) {
  const why = cloud ? relayUnavailable(cloud) : "";
  const relay = view.relay;
  if (!relay.state && !why) return null;
  const link = relay.state && relay.hostname ? `https://${relay.hostname}` : "";
  return (
    <div role="group" aria-label="Relay level" className="relay-level">
      {relay.state && (
        <p>
          <b>Relay level:</b> {relayLine(relay)}
        </p>
      )}
      {link && (
        <>
          <p className="link">
            <a href={link} target="_blank" rel="noopener noreferrer">
              {link}
            </a>
          </p>
          {view.relayQr && (
            <img className="qr" alt="QR code of the relay link" src={`data:image/svg+xml;utf8,${encodeURIComponent(view.relayQr)}`} />
          )}
        </>
      )}
      {why === "signedOut" && (
        <p className="muted">
          The Relay level isn't available: this Mac isn't signed in to Code Factory Cloud. Sign in under Code Factory Cloud,
          below.
        </p>
      )}
      {why === "noRelay" && cloud && (
        <p className="muted">
          The Relay level isn't available: the Code Factory Cloud account {cloud.account?.login} doesn't include the relay.
          Subscribe on{" "}
          <a href={cloud.accountPage} target="_blank" rel="noopener noreferrer">
            your account page
          </a>
          .
        </p>
      )}
    </div>
  );
}

// LAN_TERMINAL_WARNING is the confirmation's line for a change that leaves the LAN level on with the live terminal
// allowed, as the menu bar and the CLI show it.
const LAN_TERMINAL_WARNING =
  "The LAN level sends the remote token unencrypted: anyone on the network who takes the remote token gets a shell on the Mac.";

// isChange is whether a pending change says what it changes: on this machine's console, never on a remote device.
function isChange(p: RemoteChange | PendingElsewhere): p is RemoteChange {
  return "id" in p;
}

// listenName is the port the Internet level listens on, as the confirmation lists it.
function listenName(s: RemoteSettings): string {
  return s.listenPort && s.listenPort !== s.port ? String(s.listenPort) : `${s.port} (the same)`;
}

// changeLines are a pending change's settings that change, as the menu bar's confirmation lists them.
function changeLines(c: RemoteChange): string[] {
  const out: string[] = [];
  const line = (what: string, from: string, to: string) => {
    if (from !== to) out.push(`${what}: ${from} → ${to}`);
  };
  const cert = (s: RemoteSettings) => (s.certFile ? `${s.certFile} and ${s.keyFile}` : "Let's Encrypt");
  const allowed = (b: boolean) => (b ? "allowed" : "not allowed");
  const trusted = (b: boolean) => (b ? "trusted" : "not trusted");
  line("Level", levelLabels[c.from.level] ?? c.from.level, levelLabels[c.to.level] ?? c.to.level);
  line("Internet hostname", c.from.hostname || "(none)", c.to.hostname || "(none)");
  line("Port", String(c.from.port), String(c.to.port));
  line("Port on the Mac", listenName(c.from), listenName(c.to));
  line("Certificate", cert(c.from), cert(c.to));
  line("Live terminal from other devices", allowed(c.from.allowTerminal), allowed(c.to.allowTerminal));
  line("Client address from X-Forwarded-For", trusted(c.from.trustForwardedFor), trusted(c.to.trustForwardedFor));
  return out;
}

// RemoteAccessSettings is the Settings modal's Remote access section (ADR 0006): the level, the Internet hostname,
// port and certificate, and the live terminal. Only this machine's console edits them; a remote device sees them
// read-only. Saving a change that narrows access applies it; any other waits for this machine to confirm it in the
// menu bar or with `code-factory remote confirm`, which this section watches for. mac: the page is the Mac's own
// console, where cloud (the Code Factory Cloud section's status, which Settings keeps) says whether the Relay level is
// available. cloudAvailable: Code Factory Cloud has an address; without one, the Relay level isn't mentioned (unless it
// is on already).
export function RemoteAccessSettings({
  mac = false,
  cloud: macCloud = null,
  cloudAvailable,
}: {
  mac?: boolean;
  cloud?: CloudStatus | null;
  cloudAvailable: boolean;
}) {
  const [view, setView] = useState<RemoteAccess | null>(null);
  const [edit, setEdit] = useState<RemoteSettings | null>(null);
  const [ownCert, setOwnCert] = useState(false);
  const [problem, setProblem] = useState("");
  const [note, setNote] = useState("");
  const [warned, setWarned] = useState("");
  const [saving, setSaving] = useState(false);
  const [passkeys, setPasskeys] = useState(false);
  const waitingFor = useRef<RemoteChange | null>(null);

  const load = useCallback(async (reset: boolean) => {
    const v = await getRemoteAccess();
    setView(v);
    if (reset) {
      setEdit(v.settings);
      setOwnCert(v.ownCert);
    }
    const waited = waitingFor.current;
    const now = v.pending && isChange(v.pending) ? v.pending.id : undefined;
    if (waited && now !== waited.id) {
      waitingFor.current = null;
      const s = v.settings;
      const confirmed = s.hostname === waited.to.hostname && s.port === waited.to.port && s.listenPort === waited.to.listenPort && s.level === waited.to.level &&
        s.allowTerminal === waited.to.allowTerminal && s.trustForwardedFor === waited.to.trustForwardedFor && s.certFile === waited.to.certFile && s.keyFile === waited.to.keyFile;
      setNote(confirmed ? "Confirmed on the Mac: applied." : "Not confirmed (declined, replaced or lapsed): nothing changed.");
      setEdit(s);
      setOwnCert(v.ownCert);
    }
  }, []);

  useEffect(() => {
    load(true).catch((err: unknown) => setProblem(errorMessage(err)));
  }, [load]);
  // The Mac's Code Factory Cloud account says whether the Relay level is available: on the Mac's console only, since a
  // remote device can't turn it on or propose it, and the API refuses it the account.
  const cloud = cloudAvailable && mac && (view?.canEdit ?? false) ? macCloud : null;
  // Signing out under Code Factory Cloud turns the Relay level off on the server (and a sign-in may change what is
  // offered): the settings are read again when the signed-in state changes, not only on opening.
  const signedIn = macCloud?.signedIn;
  const lastSignedIn = useRef(signedIn);
  useEffect(() => {
    const was = lastSignedIn.current;
    lastSignedIn.current = signedIn;
    if (was === undefined || signedIn === undefined || was === signedIn) return;
    load(true).catch((err: unknown) => setProblem(errorMessage(err)));
  }, [signedIn, load]);
  const pending = view?.pending ?? null;
  useEffect(() => {
    if (!pending) return;
    if (isChange(pending)) waitingFor.current = pending;
    const t = setInterval(() => load(false).catch(() => {}), POLL_MS);
    return () => clearInterval(t);
  }, [pending, load]);

  if (!view || !edit) {
    return (
      <section aria-labelledby="settings-remote">
        <h3 id="settings-remote">Remote access</h3>
        {problem ? <p role="alert">{problem}</p> : <p>Loading…</p>}
      </section>
    );
  }
  const cur = view.settings;
  const passkeyWarning =
    view.passkeys > 0 && cur.hostname !== "" && (edit.hostname.trim() !== cur.hostname || (edit.port || 443) !== cur.port)
      ? `${view.passkeys} ${view.passkeys === 1 ? "passkey" : "passkeys"} made for ${cur.hostname} will stop signing in`
      : "";
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setProblem("");
    setNote("");
    const req: RemoteSettings = {
      ...edit,
      hostname: edit.hostname.trim(),
      port: edit.port || 443,
      listenPort: edit.listenPort || 0,
      certFile: ownCert ? edit.certFile : "",
      keyFile: ownCert ? edit.keyFile : "",
    };
    if (passkeyWarning && warned !== passkeyWarning) {
      setWarned(passkeyWarning);
      setProblem(`${passkeyWarning}: each device adds a passkey again. No passkey is deleted.`);
      return;
    }
    setSaving(true);
    try {
      const res = await saveRemoteAccess(req);
      if (res.applied) {
        setNote(res.error ? `Saved, but a level didn't start: ${res.error}` : "Saved.");
        await load(true);
      } else {
        await load(false);
      }
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    } finally {
      setSaving(false);
    }
  };
  const set = (change: Partial<RemoteSettings>) => setEdit({ ...edit, ...change });
  const ro = !view.canEdit;
  // The tunnel setting does something only at the Internet level, the first hostname's turning it on included.
  const reachesInternet = edit.level === "Internet" || edit.level === "LAN and Internet" || (cur.hostname === "" && edit.hostname.trim() !== "");
  // Behind a tunnel, Let's Encrypt can't reach the Mac to issue the certificate: the server refuses it too.
  const tunnelProblem =
    reachesInternet && edit.trustForwardedFor && !ownCert
      ? "Behind a tunnel, Let's Encrypt can't reach the Mac to issue the certificate: choose My own certificate and key files."
      : "";
  // The Relay levels are offered while the account has the relay (or one is on already, to show it).
  const relayOffered = (cloud !== null && relayUnavailable(cloud) === "") || isRelay(cur.level) || isRelay(edit.level);
  const levels = ["", "LAN", ...(edit.level === "Internet" ? ["Internet"] : []), "LAN and Internet", ...(relayOffered ? ["Relay", "LAN and Relay"] : [])];
  return (
    <section aria-labelledby="settings-remote" className="remote-settings">
      <h3 id="settings-remote">Remote access</h3>
      <p>
        Lets other devices open this console: on this network (LAN), or from anywhere, where a passkey signs in: through
        your router (Internet)
        {cloudAvailable && ", or through Code Factory's relay with a Code Factory Cloud account (Relay)"}.{" "}
        {ro
          ? "Only the Mac's console can change remote access."
          : "A change that lets more in waits for you to confirm it on the Mac, in the menu bar or with code-factory remote confirm."}
      </p>
      <form aria-label="Remote access" onSubmit={submit}>
        <fieldset disabled={ro} className="plain">
          <Field
            label="Level"
            hint={hasLAN(edit.level) ? "The LAN level sends the remote token unencrypted, so it is for a network you trust." : undefined}
          >
            {(id) => (
              <select id={id} value={edit.level} onChange={(e) => set({ level: e.target.value })}>
                {levels.map((l) => (
                  <option key={l} value={l}>
                    {levelLabels[l]}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <RelayLevel view={view} cloud={cloud} />
          <Field label="Internet hostname">
            {(id) => (
              <input id={id} type="text" placeholder="console.example.net" spellCheck={false} autoCapitalize="off" value={edit.hostname}
                onChange={(e) => set({ hostname: e.target.value })} />
            )}
          </Field>
          <Field label="Port">
            {(id) => (
              <input id={id} type="number" min={1} max={65535} value={edit.port || ""} placeholder="443"
                onChange={(e) => set({ port: Number(e.target.value) || 0 })} />
            )}
          </Field>
          <Field label="Port on the Mac">
            {(id) => (
              <>
                <input id={id} type="number" min={1} max={65535} value={edit.listenPort || ""} placeholder={String(edit.port || 443)}
                  onChange={(e) => set({ listenPort: Number(e.target.value) || 0 })} />{" "}
                <span className="muted">
                  Only if something else on the Mac has the port: the router forwards it to this one (443 → 8443, say).
                </span>
              </>
            )}
          </Field>
          <CheckField>
            <input type="radio" name="cert" checked={!ownCert} onChange={() => setOwnCert(false)} /> Let's Encrypt (the
            hostname must reach the Mac through port 443 on the router)
          </CheckField>
          <CheckField>
            <input type="radio" name="cert" checked={ownCert} onChange={() => setOwnCert(true)} /> My own certificate and key files
          </CheckField>
          {ownCert && !ro && (
            <>
              <Field label="Certificate file">
                {(id) => <input id={id} type="text" spellCheck={false} value={edit.certFile} onChange={(e) => set({ certFile: e.target.value })} />}
              </Field>
              <Field label="Key file">
                {(id) => <input id={id} type="text" spellCheck={false} value={edit.keyFile} onChange={(e) => set({ keyFile: e.target.value })} />}
              </Field>
            </>
          )}
          {reachesInternet && (
            <CheckField>
              <input type="checkbox" checked={edit.trustForwardedFor} onChange={(e) => set({ trustForwardedFor: e.target.checked })} /> Behind
              a tunnel on the Mac, such as cloudflared: listen on the Mac only, and take each device's address from X-Forwarded-For
            </CheckField>
          )}
          {tunnelProblem && !ro && <p role="alert">{tunnelProblem}</p>}
          <CheckField>
            <input type="checkbox" checked={edit.allowTerminal} onChange={(e) => set({ allowTerminal: e.target.checked })} /> Allow the
            live terminal from other devices
          </CheckField>
        </fieldset>
        {view.error && <p role="alert">A level of remote access didn't start: {view.error}</p>}
        {view.notice && <p role="alert">Remote access is on, but {view.notice}.</p>}
        {problem && <p role="alert">{problem}</p>}
        {pending && (
          <div role="status" className="remote-pending">
            <p>
              <b>Waiting for confirmation in the menu bar or the CLI</b>
            </p>
            <p>Confirm it in the menu bar's dialog, or run code-factory remote confirm. It lapses after 5 minutes.</p>
            {isChange(pending) && (
              <>
                <ul>
                  {changeLines(pending).map((l) => (
                    <li key={l}>{l}</li>
                  ))}
                </ul>
                {pending.firstSetup && <p>This turns on LAN + Internet.</p>}
                {pending.passkeyWarning && <p>{pending.passkeyWarning}.</p>}
                {hasLAN(pending.to.level) && pending.to.allowTerminal && <p>{LAN_TERMINAL_WARNING}</p>}
              </>
            )}
          </div>
        )}
        {!pending && note && <p role="status">{note}</p>}
        {!ro && (
          <Actions>
            <button type="submit" disabled={saving || tunnelProblem !== ""}>
              {saving ? "Saving…" : passkeyWarning && warned === passkeyWarning ? "Save anyway" : "Save"}
            </button>
            {view.internet && view.approvedPasskeys === 0 && (
              <button type="button" onClick={() => setPasskeys(true)}>
                Add a passkey
              </button>
            )}
          </Actions>
        )}
      </form>
      <Modal open={passkeys} onClose={() => setPasskeys(false)} title="Passkeys">
        <Passkeys cloudAvailable={cloudAvailable} onClose={() => setPasskeys(false)} />
      </Modal>
    </section>
  );
}
