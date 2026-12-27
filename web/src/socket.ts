import { type TerminalTarget, terminalAddress } from "./terminalTarget";
import { passkeySessionMayExist, token } from "./token";

// At is the size a terminal opens at. background says the page opened it by itself: it leaves the size to another screen
// that has the terminal in use (internal/term sizes).
export type At = { cols: number; rows: number; background: boolean };

// openTerminalSocket is the WebSocket of target's terminal (terminalTarget.ts terminalAddress, which server is for). A
// browser can't set headers on a WebSocket, so the token goes as a subprotocol beside code-factory.v1, which the server
// answers with (internal/server guard.go, internal/term).
export function openTerminalSocket(target: TerminalTarget, { cols, rows, background }: At, server?: string): WebSocket {
  const scheme = window.location.protocol === "https:" ? "wss" : "ws";
  const { path, query } = terminalAddress(target, server);
  const q = new URLSearchParams({ ...query, cols: String(cols), rows: String(rows), ...(background && { background: "1" }) });
  return new WebSocket(`${scheme}://${window.location.host}${path}?${q}`, ["code-factory.v1", `token.${token() ?? ""}`]);
}

const ACCESS_MS = 5000; // the most terminalAccessEnded waits for an answer
const SHARED_MS = 1000; // how long a check is shared from its start: one from before the device slept may never answer

let checking: { at: number; ended: Promise<boolean> } | null = null;

// terminalAccessEnded is whether the server says this device may no longer open a terminal (GET /api/term/access). A
// browser reports a WebSocket refused for that as it does a network drop, so a terminal asks here before it connects
// again. True only on the server's own refusal: no answer, a 429 or a 5xx is no proof, nor is an error page from
// something in between. Terminals that ask together share one request: at the LAN level each one with a replaced
// token counts as a wrong token, and a few of those block the address.
export function terminalAccessEnded(): Promise<boolean> {
  const now = Date.now();
  if (!checking || now - checking.at >= SHARED_MS) checking = { at: now, ended: askAccess() };
  return checking.ended;
}

async function askAccess(): Promise<boolean> {
  const t = token();
  if (!t && !passkeySessionMayExist()) return true; // nothing could sign it in
  const stop = new AbortController();
  const timer = setTimeout(() => stop.abort(), ACCESS_MS);
  try {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (t) headers.Authorization = `Bearer ${t}`;
    const r = await fetch("/api/term/access", { headers, signal: stop.signal });
    // 404 is every route's answer at the Internet level once the last passkey is revoked.
    if (![401, 403, 404].includes(r.status)) return false;
    const body: unknown = await r.json();
    return typeof body === "object" && body !== null && "error" in body;
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}
