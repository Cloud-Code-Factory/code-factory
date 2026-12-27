import { type FormEvent, type ReactNode, useCallback, useEffect, useId, useRef, useState } from "react";
import { type CloudStatus, getRemoteAccess, type PendingElsewhere, proposeDisplayToken, sendDisplayLink, type RelayStatus, type RemoteAccess, type RemoteChange, type RemoteSettings, revokeDisplayToken, saveRemoteAccess } from "./api";
import { CopyButton } from "./CopyButton";
import { Cost } from "./Cost";
import { DOCS } from "./docs";
import { Actions, CheckField, Field } from "./Field";
import { Modal } from "./Modal";
import { NightHours } from "./NightHours";
import { errorMessage, PendingButton } from "./Pending";
import { Passkeys } from "./Remote";
import { SettingsTabLink } from "./SettingsTabLink";
import { token } from "./token";
import { TunnelIngress } from "./TunnelIngress";
import { and } from "./WorkerProblems";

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

// isInternet is whether level turns the Internet level on.
function isInternet(level: string): boolean {
  return level === "Internet" || level === "LAN and Internet";
}

// Anywhere is the settings' From anywhere choice: nothing, the Relay level, or the Internet level at the operator's own
// hostname. With On this network, the LAN level, it makes the six levels.
type Anywhere = "off" | "relay" | "internet";

function anywhereOf(level: string): Anywhere {
  return isRelay(level) ? "relay" : isInternet(level) ? "internet" : "off";
}

function levelOf(lan: boolean, anywhere: Anywhere): string {
  const name = { off: "", relay: "Relay", internet: "Internet" }[anywhere];
  if (!lan) return name;
  return name ? `LAN and ${name}` : "LAN";
}

// TUNNEL_PORT is the port on the Mac behind a tunnel when none is given and the public one is below 1024: macOS gives
// those to a listener on every address, and refuses them on the loopback addresses a tunnel's is on.
const TUNNEL_PORT = 8443;

// macPort is the port the Internet level listens on with s.
const macPort = (s: RemoteSettings) => s.listenPort || s.port || 443;

// portRefused is whether macOS refuses s's port on the Mac: a tunnel on one below 1024.
const portRefused = (s: RemoteSettings) => s.trustForwardedFor && macPort(s) < 1024;

// Form is the settings as edited: ownCert is whether the certificate files in them are used.
interface Form {
  settings: RemoteSettings;
  ownCert: boolean;
}

const formOf = (v: RemoteAccess): Form => ({ settings: v.settings, ownCert: v.ownCert });

// INTERNET_FIELDS are the settings that are the Internet level's alone.
const INTERNET_FIELDS = ["hostname", "port", "listenPort", "certFile", "keyFile", "trustForwardedFor"] as const;

function internetOf(s: RemoteSettings): Pick<RemoteSettings, (typeof INTERNET_FIELDS)[number]> {
  const { hostname, port, listenPort, certFile, keyFile, trustForwardedFor } = s;
  return { hostname, port, listenPort, certFile, keyFile, trustForwardedFor };
}

// adopt is the form once the server's settings are next, was being the ones before: next's, but with the Internet
// level off, what was typed for it and never saved stays.
function adopt(form: Form | null, was: RemoteAccess | null, next: RemoteAccess): Form {
  if (!form || !was || isInternet(next.settings.level)) return formOf(next);
  if (form.ownCert === was.ownCert && INTERNET_FIELDS.every((k) => form.settings[k] === was.settings[k])) return formOf(next);
  return { settings: { ...next.settings, ...internetOf(form.settings) }, ownCert: form.ownCert };
}

// advancedSet is whether v has something under Advanced that isn't its default, or that needs changing.
function advancedSet(v: RemoteAccess): boolean {
  const s = v.settings;
  const usual = s.port === 443 && (macPort(s) === 443 || (s.trustForwardedFor && macPort(s) === TUNNEL_PORT));
  return v.ownCert || !usual || (isInternet(s.level) && portRefused(s));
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

// RelayLevel is the Relay level's part of Remote access settings while it is on: its status, and while it has a relay
// hostname the relay link, Copy and its QR code, hidden until asked for.
function RelayLevel({ view }: { view: RemoteAccess }) {
  const [qr, setQr] = useState(false);
  const relay = view.relay;
  if (!relay.state) return null;
  const link = relay.hostname ? `https://${relay.hostname}` : "";
  return (
    <div role="group" aria-label="Relay level" className="relay-level">
      <p>{relayLine(relay)}</p>
      {link && (
        <>
          <p className="link">
            <a href={link} target="_blank" rel="noopener noreferrer">
              {link}
            </a>
          </p>
          <div className="copy-row">
            <CopyButton text={link} />
            {view.relayQr && (
              <button type="button" aria-expanded={qr} onClick={() => setQr(!qr)}>
                {qr ? "Hide QR code" : "Show QR code"}
              </button>
            )}
          </div>
          {qr && view.relayQr && (
            <img className="qr" alt="QR code of the relay link" src={`data:image/svg+xml;utf8,${encodeURIComponent(view.relayQr)}`} />
          )}
        </>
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

// DISPLAY_CHANGES say what a change to the display token does, as the menu bar and the CLI ask to confirm it.
const DISPLAY_CHANGES = {
  create: "Create a display token, which opens the wall display and nothing else.",
  replace: "Replace the display token: every wall display stops until it is opened with the new display link.",
};
const DISPLAY_SHOWS =
  "A wall display shows what Code Factory is doing, private repos' titles included, to anyone who sees the screen. The LAN level sends the token and the titles unencrypted. It can't change anything.";

// WallDisplay is the wall display's part of Remote access settings, on the Mac's console only: its display link, on a
// page of the Mac's own, and the display token's making, replacing and revoking. It works only while the LAN level is
// on (lan). change makes a call and reads the settings again.
// old are the workers whose wall display has a link from before this one, nightHours the ones saved, and reload reads the
// settings again.
function WallDisplay({
  lan,
  made,
  madeAt,
  old,
  nightHours,
  busy,
  change,
  reload,
}: {
  lan: boolean;
  made: boolean;
  madeAt?: string; // when the display link there now was made
  old: string[];
  nightHours: RemoteAccess["nightHours"];
  busy: boolean;
  change: (what: "propose" | "revoke") => void;
  reload: () => Promise<void>;
}) {
  return (
    <section aria-labelledby="settings-display" className="wall-display">
      <h4 id="settings-display">Wall display</h4>
      <p className="field-hint">
        A screen on this network that shows what needs you, what is running and what is up next, and can't change anything.{" "}
        <a href={`${DOCS}wall-display/`} target="_blank" rel="noopener noreferrer">
          Learn more about the wall display
        </a>
      </p>
      <p className="field-hint">
        A Raspberry Pi with a screen that is a worker can show it: <SettingsTabLink tab="workers">set it up in its row under Workers</SettingsTabLink>.
      </p>
      {!lan && <p>It needs On this network: turn that on and save it first.</p>}
      {lan && made && (
        <p>
          <a href={`/display-link?token=${token() ?? ""}`} target="_blank" rel="noopener noreferrer">
            Show the display link and its QR code
          </a>
        </p>
      )}
      {(lan || made) && (
        <Actions>
          {lan && (
            <button type="button" disabled={busy} onClick={() => change("propose")}>
              {made ? "Replace the display link" : "Create a display link"}
            </button>
          )}
          {made && (
            <button type="button" disabled={busy} onClick={() => change("revoke")}>
              Revoke the display link
            </button>
          )}
        </Actions>
      )}
      {/* What was sent is said of this link only, not of one made since. */}
      <OldDisplays key={madeAt ?? ""} old={old} reload={reload} />
      {(lan || nightHours) && <NightHours hours={nightHours} reload={reload} />}
    </section>
  );
}

// OldDisplays offers to send the new display link to the workers whose wall display has an old one, and names those it
// couldn't be sent to, and why.
function OldDisplays({ old, reload }: { old: string[]; reload: () => Promise<void> }) {
  const [sent, setSent] = useState<Awaited<ReturnType<typeof sendDisplayLink>> | null>(null);
  const send = async () => {
    setSent(null);
    setSent(await sendDisplayLink());
    await reload();
  };
  return (
    <>
      {old.length > 0 && (
        <div role="group" aria-label="Send the new display link">
          <p>
            {old.length === 1 ? "The wall display" : "The wall displays"} on {and(old)} still {old.length === 1 ? "has" : "have"} the old display link.
          </p>
          <PendingButton busyLabel="Sending…" onClick={send}>
            {`Send the new link to ${and(old)}`}
          </PendingButton>
        </div>
      )}
      {sent && sent.sent.length > 0 && <p role="status">Sent to {and(sent.sent)}.</p>}
      {sent && sent.failed.length > 0 && (
        <ul role="alert" className="plain">
          {sent.failed.map((f) => (
            <li key={f.worker}>
              Not sent to {f.worker}: {f.error}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

// changeLines are a pending change's settings that change, as the menu bar's confirmation lists them.
function changeLines(c: RemoteChange): string[] {
  if (c.display) return [DISPLAY_CHANGES[c.display]];
  const out: string[] = [];
  const line = (what: string, from: string, to: string) => {
    if (from !== to) out.push(`${what}: ${from} → ${to}`);
  };
  const cert = (s: RemoteSettings) => (s.certFile ? `${s.certFile} and ${s.keyFile}` : s.trustForwardedFor ? "made by Code Factory" : "Let's Encrypt");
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

// Choice is one of From anywhere's: its radio button, what it costs, a line of help, and while it is chosen its own
// fields.
function Choice({ name, cost, help, checked, disabled, onChoose, children }: {
  name: string;
  cost?: string;
  help?: ReactNode;
  checked: boolean;
  disabled: boolean;
  onChoose: () => void;
  children?: ReactNode;
}) {
  const id = useId();
  return (
    <div className="choice">
      <label>
        <input type="radio" name="anywhere" checked={checked} disabled={disabled} onChange={onChoose} aria-describedby={help ? id : undefined} /> {name}
        {cost && (
          <>
            {" "}
            <Cost>{cost}</Cost>
          </>
        )}
      </label>
      {help && (
        <p id={id} className="field-hint">
          {help}
        </p>
      )}
      {checked && children && <div className="choice-fields">{children}</div>}
    </div>
  );
}

// RemoteAccessSettings is the Settings modal's Remote access tab (ADR 0006): whether devices on this network can open
// the console, how to open it from anywhere, each choice with only its own fields, and the live terminal. Only this
// machine's console edits them; a remote device sees them read-only. Saving a change that narrows access applies it; any
// other waits for this machine to confirm it in the menu bar or with `code-factory remote confirm`, which this section
// watches for. mac: the page is the Mac's own console, where cloud (the Code Factory Cloud account's status, which
// Settings keeps; cloudProblem is why it couldn't be read) says whether Relay can be chosen. cloudAvailable: Code Factory
// Cloud has an address; without one, Relay isn't listed (unless it is on already) and nothing is called paid.
export function RemoteAccessSettings({
  mac = false,
  cloud: macCloud = null,
  cloudProblem = "",
  cloudAvailable,
}: {
  mac?: boolean;
  cloud?: CloudStatus | null;
  cloudProblem?: string;
  cloudAvailable: boolean;
}) {
  const [view, setView] = useState<RemoteAccess | null>(null);
  const [form, setForm] = useState<Form | null>(null);
  const [advanced, setAdvanced] = useState(false);
  const [problem, setProblem] = useState("");
  const [note, setNote] = useState("");
  const [warned, setWarned] = useState("");
  const [saving, setSaving] = useState(false);
  const [passkeys, setPasskeys] = useState(false);
  const waitingFor = useRef<RemoteChange | null>(null);
  const madeBefore = useRef<string | undefined>(undefined); // displayTokenMade while a change to the display token waits
  const adopted = useRef<RemoteAccess | null>(null); // the settings the form last started from
  const lanHint = useId();

  const load = useCallback(async (reset: boolean) => {
    const v = await getRemoteAccess();
    setView(v);
    const take = () => {
      const was = adopted.current;
      adopted.current = v;
      setForm((f) => adopt(f, was, v));
      if (advancedSet(v)) setAdvanced(true);
    };
    if (reset) take();
    const waited = waitingFor.current;
    const now = v.pending && isChange(v.pending) ? v.pending.id : undefined;
    if (waited && now !== waited.id) {
      waitingFor.current = null;
      const s = v.settings;
      const confirmed = waited.display ? v.displayTokenMade !== undefined && v.displayTokenMade !== madeBefore.current : s.level === waited.to.level && s.allowTerminal === waited.to.allowTerminal && INTERNET_FIELDS.every((k) => s[k] === waited.to[k]);
      setNote(confirmed ? (waited.display ? "Confirmed on the Mac: the display link is ready." : "Confirmed on the Mac: applied.") : "Not confirmed (declined, replaced or lapsed): nothing changed.");
      if (!reset) take();
    }
  }, []);

  useEffect(() => {
    load(true).catch((err: unknown) => setProblem(errorMessage(err)));
  }, [load]);
  // Signing out on the Cloud tab turns the Relay level off on the server (and a sign-in may change what is offered): the
  // settings are read again when the signed-in state changes, not only on opening.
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
    if (isChange(pending)) {
      if (waitingFor.current?.id !== pending.id) madeBefore.current = view?.displayTokenMade;
      waitingFor.current = pending;
    }
    const t = setInterval(() => load(false).catch(() => {}), POLL_MS);
    return () => clearInterval(t);
  }, [pending, view?.displayTokenMade, load]);

  if (!view || !form) {
    return (
      <section aria-labelledby="settings-remote">
        <h3 id="settings-remote">Remote access</h3>
        {problem ? <p role="alert">{problem}</p> : <p>Loading…</p>}
      </section>
    );
  }
  const cur = view.settings;
  const edit = form.settings;
  const ownCert = form.ownCert;
  const lan = hasLAN(edit.level);
  const anywhere = anywhereOf(edit.level);
  const tunnel = edit.trustForwardedFor;
  // A tunnel already on with a port macOS refuses is shown as it is: only a new one gets TUNNEL_PORT, or is refused.
  const refusedNow = isInternet(cur.level) && portRefused(cur);
  const port = edit.port || 443;
  const listenDefault = tunnel && port < 1024 && !refusedNow ? TUNNEL_PORT : port;
  const listenPort = edit.listenPort || (listenDefault === port ? 0 : listenDefault);
  // What Save asks for: with Relay or Off, the Internet level's settings as they are saved, not as half typed.
  const req: RemoteSettings = {
    ...edit,
    ...(anywhere === "internet"
      ? {
          hostname: edit.hostname.trim(),
          port,
          listenPort,
          certFile: ownCert ? edit.certFile : "",
          keyFile: ownCert ? edit.keyFile : "",
        }
      : internetOf(cur)),
  };
  const badPort =
    anywhere === "internet" && portRefused(req)
      ? `macOS doesn't let Code Factory use port ${macPort(req)} behind a tunnel. Set Port on the Mac to 1024 or above, such as ${TUNNEL_PORT}.`
      : "";
  const passkeyWarning =
    view.passkeys > 0 && cur.hostname !== "" && (req.hostname !== cur.hostname || req.port !== cur.port)
      ? `${view.passkeys} ${view.passkeys === 1 ? "passkey" : "passkeys"} made for ${cur.hostname} will stop signing in`
      : "";
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setProblem("");
    setNote("");
    // The saved port, left as it is, doesn't stop another setting's change.
    if (badPort && !(refusedNow && macPort(req) === macPort(cur))) {
      setAdvanced(true); // the alert says why
      return;
    }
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
  const changeDisplay = async (what: "propose" | "revoke") => {
    setProblem("");
    setNote("");
    setSaving(true);
    try {
      if (what === "propose") {
        await proposeDisplayToken();
      } else {
        await revokeDisplayToken();
        if (waitingFor.current?.display) waitingFor.current = null; // the revoke dropped it
        setNote("Revoked: wall displays no longer work with the display link.");
      }
      await load(false);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    } finally {
      setSaving(false);
    }
  };
  const set = (change: Partial<RemoteSettings>) => setForm({ ...form, settings: { ...edit, ...change } });
  // A port the browser refuses (above 65535) stops Save before submit, and it can't say so in a closed Advanced.
  const showAdvanced = () => setAdvanced(true);
  const choose = (a: Anywhere) => set({ level: levelOf(lan, a) });
  const ro = !view.canEdit;
  // The Mac's Code Factory Cloud account says whether Relay can be chosen: on the Mac's console only, since a remote
  // device can't turn it on or propose it, and the API refuses it the account.
  const asksCloud = cloudAvailable && mac && !ro;
  const why = asksCloud && macCloud ? relayUnavailable(macCloud) : "";
  const relayReady = isRelay(cur.level) || (asksCloud && (macCloud ? why === "" : cloudProblem !== ""));
  const ingressSaved =
    isInternet(cur.level) && cur.trustForwardedFor && cur.certFile === "" && cur.hostname === req.hostname && macPort(cur) === macPort(req);
  return (
    <section aria-labelledby="settings-remote" className="remote-settings">
      <h3 id="settings-remote">Remote access</h3>
      <form aria-label="Remote access" onSubmit={submit}>
        <p className="remote-intro">
          {ro && "Only the Mac's console can change remote access. "}
          <a href={`${DOCS}remote-access/`} target="_blank" rel="noopener noreferrer">
            Learn more about remote access
          </a>
        </p>
        <div className="choice">
          <label>
            <input type="checkbox" role="switch" checked={lan} disabled={ro} aria-describedby={lan ? lanHint : undefined}
              onChange={(e) => set({ level: levelOf(e.target.checked, anywhere) })} />{" "}
            On this network <Cost>Free</Cost>
          </label>
          {lan && (
            <p id={lanHint} className="field-hint">
              It isn't encrypted: use it only on a network you trust.
            </p>
          )}
        </div>
        <fieldset className="plain choices">
          <legend>From anywhere</legend>
          <Choice name="Off" checked={anywhere === "off"} disabled={ro} onChoose={() => choose("off")} />
          {(cloudAvailable || isRelay(cur.level)) && (
            <Choice
              name="Relay"
              cost={cloudAvailable ? "Paid" : undefined}
              help={
                why === "signedOut" ? (
                  <SettingsTabLink tab="cloud">Sign in on the Cloud tab</SettingsTabLink>
                ) : why === "noRelay" ? (
                  <a href={macCloud?.accountPage} target="_blank" rel="noopener noreferrer">
                    Subscribe on your account page
                  </a>
                ) : (
                  "Through Code Factory's relay, with nothing to set up on your router."
                )
              }
              checked={anywhere === "relay"}
              disabled={ro || !relayReady}
              onChoose={() => choose("relay")}
            >
              {view.relay.state && <RelayLevel view={view} />}
            </Choice>
          )}
          <Choice
            name="Your own hostname"
            cost="Free"
            help="Through your router, or a tunnel such as cloudflared."
            checked={anywhere === "internet"}
            disabled={ro}
            onChoose={() => choose("internet")}
          >
            <Field label="Hostname">
              {(id) => (
                <input id={id} type="text" placeholder="console.example.net" spellCheck={false} autoCapitalize="off" disabled={ro} value={edit.hostname}
                  onChange={(e) => set({ hostname: e.target.value })} />
              )}
            </Field>
            <Field
              label="Reaches the Mac through"
              hint={tunnel ? undefined : `Forward port ${port} on your router to port ${macPort(req)} on this Mac.`}
            >
              {(id) => (
                <select id={id} disabled={ro} value={tunnel ? "tunnel" : "router"} onChange={(e) => set({ trustForwardedFor: e.target.value === "tunnel" })}>
                  <option value="router">Router</option>
                  <option value="tunnel">Tunnel</option>
                </select>
              )}
            </Field>
            {tunnel && !ownCert && !badPort && view.tunnelIngress && (
              <TunnelIngress template={view.tunnelIngress} hostname={req.hostname} port={macPort(req)} saved={ingressSaved} />
            )}
            {badPort && <p role="alert">{badPort}</p>}
            <details open={advanced} onToggle={(e) => setAdvanced(e.currentTarget.open)}>
              <summary>Advanced</summary>
              <Field
                label="Port"
                hint={!tunnel && !ownCert && port !== 443 ? "Let's Encrypt needs port 443: with another, use your own certificate files." : undefined}
              >
                {(id) => (
                  <input id={id} type="number" min={1} max={65535} disabled={ro} onInvalid={showAdvanced} value={edit.port || ""} placeholder="443"
                    onChange={(e) => set({ port: Number(e.target.value) || 0 })} />
                )}
              </Field>
              <Field label="Port on the Mac">
                {(id) => (
                  <input id={id} type="number" min={1} max={65535} disabled={ro} onInvalid={showAdvanced} value={edit.listenPort || ""} placeholder={String(listenDefault)}
                    onChange={(e) => set({ listenPort: Number(e.target.value) || 0 })} />
                )}
              </Field>
              <CheckField>
                <input type="checkbox" checked={ownCert} disabled={ro} onChange={(e) => setForm({ ...form, ownCert: e.target.checked })} /> Use
                my own certificate files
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
            </details>
          </Choice>
        </fieldset>
        <div className="choice">
          <label>
            <input type="checkbox" checked={edit.allowTerminal} disabled={ro} onChange={(e) => set({ allowTerminal: e.target.checked })} /> Allow the
            live terminal from other devices
          </label>
        </div>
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
                {pending.passkeyWarning && <p>{pending.passkeyWarning}.</p>}
                {pending.display && <p>{DISPLAY_SHOWS}</p>}
                {!pending.display && hasLAN(pending.to.level) && pending.to.allowTerminal && <p>{LAN_TERMINAL_WARNING}</p>}
              </>
            )}
          </div>
        )}
        {!pending && note && <p role="status">{note}</p>}
        {!ro && (
          <Actions>
            <button type="submit" disabled={saving}>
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
      {mac && !ro && <WallDisplay lan={hasLAN(cur.level)} made={view.displayTokenMade !== undefined} madeAt={view.displayTokenMade} old={view.oldDisplays ?? []} nightHours={view.nightHours} busy={saving} change={changeDisplay} reload={() => load(false)} />}
      <Modal open={passkeys} onClose={() => setPasskeys(false)} title="Passkeys">
        <Passkeys cloudAvailable={cloudAvailable} onClose={() => setPasskeys(false)} />
      </Modal>
    </section>
  );
}
