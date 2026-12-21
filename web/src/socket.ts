import { token } from "./token";

// The terminal's WebSocket to a job's session. A browser can't set headers on a WebSocket, so the token goes as a
// subprotocol beside code-factory.v1, which the server answers with (internal/server guard.go, internal/term).
export function openTerminalSocket(job: string, cols: number, rows: number): WebSocket {
  return openTermSocket({ job }, cols, rows);
}

// openWindowSocket is the terminal on a tmux window code-factory doesn't own (its tmux id, @3, on worker, or the Mac
// when none): viewed and typed into, never stopped or moved.
export function openWindowSocket(tmuxWindow: string, cols: number, rows: number, worker?: string): WebSocket {
  return openTermSocket(worker ? { window: tmuxWindow, worker } : { window: tmuxWindow }, cols, rows);
}

// openBlankSocket is the terminal on a blank terminal (its id): a shell or a Claude (with no prompt, or a triage
// terminal's /triage <n>): a shell in a repo's checkout, a Claude in a worktree of its own.
export function openBlankSocket(terminal: string, cols: number, rows: number): WebSocket {
  return openTermSocket({ terminal }, cols, rows);
}

// openTermSocket is /api/term on what target names (job, window or terminal), at cols × rows.
function openTermSocket(target: { job: string } | { window: string; worker?: string } | { terminal: string }, cols: number, rows: number): WebSocket {
  const scheme = window.location.protocol === "https:" ? "wss" : "ws";
  const q = new URLSearchParams({ ...target, cols: String(cols), rows: String(rows) });
  return new WebSocket(`${scheme}://${window.location.host}/api/term?${q}`, ["code-factory.v1", `token.${token() ?? ""}`]);
}
