import { useCallback, useEffect, useRef, useState } from "react";
import { getRemoteAccess, type PendingElsewhere, type RemoteAccess, type RemoteChange, type RemoteSettings } from "./api";

// The remote access settings as Settings' Remote access and Wall display both read them, and the change to them that waits
// for the Mac to confirm it.

const POLL_MS = 2000; // how often a pending change is checked on while it waits

const levelLabels: Record<string, string> = { "": "Off", LAN: "LAN", Internet: "Internet", "LAN and Internet": "LAN + Internet", Relay: "Relay", "LAN and Relay": "LAN + Relay" };

// hasLAN is whether level has the LAN level on: it sends the remote token over plain HTTP.
export function hasLAN(level: string): boolean {
  return level === "LAN" || level === "LAN and Internet" || level === "LAN and Relay";
}

// INTERNET_FIELDS are the settings that are the Internet level's alone.
export const INTERNET_FIELDS = ["hostname", "port", "listenPort", "certFile", "keyFile", "trustForwardedFor"] as const;

// useRemoteAccess holds the settings as last read; read reads them again, as it does by itself while a change waits.
// onEnded runs once a change seen waiting no longer does: whether it was confirmed, and the settings since.
export function useRemoteAccess(onEnded: (change: RemoteChange, confirmed: boolean, now: RemoteAccess) => void): { view: RemoteAccess | null; read: () => Promise<RemoteAccess> } {
  const [view, setView] = useState<RemoteAccess | null>(null);
  const waitingFor = useRef<RemoteChange | null>(null);
  const madeBefore = useRef<string | undefined>(undefined); // displayTokenMade while a change to the display token waits
  const ended = useRef(onEnded);
  ended.current = onEnded;
  const read = useCallback(async () => {
    const v = await getRemoteAccess();
    setView(v);
    const waited = waitingFor.current;
    const now = v.pending && isChange(v.pending) ? v.pending.id : undefined;
    if (waited && now !== waited.id) {
      waitingFor.current = null;
      const s = v.settings;
      const confirmed = waited.display
        ? v.displayTokenMade !== undefined && v.displayTokenMade !== madeBefore.current
        : s.level === waited.to.level && s.allowTerminal === waited.to.allowTerminal && INTERNET_FIELDS.every((k) => s[k] === waited.to[k]);
      ended.current(waited, confirmed, v);
    }
    return v;
  }, []);
  const pending = view?.pending ?? null;
  const made = view?.displayTokenMade;
  useEffect(() => {
    if (!pending) return;
    if (isChange(pending)) {
      if (waitingFor.current?.id !== pending.id) madeBefore.current = made;
      waitingFor.current = pending;
    }
    const t = setInterval(() => read().catch(() => {}), POLL_MS);
    return () => clearInterval(t);
  }, [pending, made, read]);
  return { view, read };
}

// endText says how a change that waited ended.
export function endText(change: RemoteChange, confirmed: boolean): string {
  if (!confirmed) return "Not confirmed (declined, replaced or lapsed): nothing changed.";
  return change.display ? "Confirmed on the Mac: the display link is ready." : "Confirmed on the Mac: applied.";
}

// LAN_TERMINAL_WARNING is the confirmation's line for a change that leaves the LAN level on with the live terminal
// allowed, as the menu bar and the CLI show it.
const LAN_TERMINAL_WARNING =
  "The LAN level sends the remote token unencrypted: anyone on the network who takes the remote token gets a shell on the Mac.";

// isChange is whether a pending change says what it changes: on this machine's console, never on a remote device.
export function isChange(p: RemoteChange | PendingElsewhere): p is RemoteChange {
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

// RemotePending is the change that waits, with what it does where the page may say it.
export function RemotePending({ pending }: { pending: RemoteChange | PendingElsewhere }) {
  return (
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
  );
}
