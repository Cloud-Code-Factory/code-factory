import { passkeySessionMayExist, token } from "./token";

// At is the size a terminal opens at. background says the page opened it by itself: it leaves the size to another screen
// that has the terminal in use (internal/term sizes).
export type At = { cols: number; rows: number; background: boolean };

// The terminal's WebSocket to a job's session. A browser can't set headers on a WebSocket, so the token goes as a
// subprotocol beside code-factory.v1, which the server answers with (internal/server guard.go, internal/term).
export function openTerminalSocket(job: string, at: At): WebSocket {
  return openTermSocket({ job }, at);
}

// openWindowSocket is the terminal on a tmux window code-factory doesn't own (its tmux id, @3, on worker, or the Mac
// when none): viewed and typed into, never stopped or moved. server is the tmux server it was on, when connecting again
// (internal/term's server frame): another server's window with that id isn't it.
export function openWindowSocket(tmuxWindow: string, at: At, worker?: string, server?: string): WebSocket {
  return openTermSocket({ window: tmuxWindow, ...(worker && { worker }), ...(server && { server }) }, at);
}

// openBlankSocket is the terminal on a blank terminal (its id): a shell or a Claude (with no prompt, or a triage
// terminal's /triage <n>): a shell in a repo's checkout, a Claude in a worktree of its own.
export function openBlankSocket(terminal: string, at: At): WebSocket {
  return openTermSocket({ terminal }, at);
}

// openFirstRunSocket is the terminal that finishes an account's first-run setup: claude on worker, for the account whose
// config folder there is configDir. Each socket starts a claude of its own, which ends with it.
export function openFirstRunSocket(worker: string, configDir: string, at: At): WebSocket {
  return openTermSocket({ worker, configDir }, at, "/api/term/first-run");
}

type Target = { job: string } | { window: string; worker?: string; server?: string } | { terminal: string } | { worker: string; configDir: string };

// openTermSocket is a terminal's path, /api/term unless given, on what target names.
function openTermSocket(target: Target, { cols, rows, background }: At, path = "/api/term"): WebSocket {
  const scheme = window.location.protocol === "https:" ? "wss" : "ws";
  const q = new URLSearchParams({ ...target, cols: String(cols), rows: String(rows), ...(background && { background: "1" }) });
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
