// What a live terminal is connected to: a job's session, a blank terminal, a tmux window code-factory doesn't own (on
// worker, or the Mac when none), or claude on a worker, for the account whose config folder there is dir, to finish its
// first-run setup. Everything that depends on the kind is decided here, each in a switch with no default, so that a new
// kind doesn't compile until all of them handle it.
export type TerminalTarget =
  | { kind: "job"; id: string }
  | { kind: "blank"; id: string }
  | { kind: "window"; id: string; worker?: string } // id is its tmux id, @3
  | { kind: "first-run"; worker: string; dir: string };

// terminalAddress is the path of target's terminal on the server (internal/term), and the query that names it. server is
// the tmux server a window was on, when connecting again (internal/term's server frame): another server's window with
// that id isn't it.
export function terminalAddress(target: TerminalTarget, server?: string): { path: string; query: Record<string, string> } {
  const path = "/api/term";
  switch (target.kind) {
    case "job":
      return { path, query: { job: target.id } };
    case "blank":
      return { path, query: { terminal: target.id } };
    case "window":
      return { path, query: { window: target.id, ...(target.worker && { worker: target.worker }), ...(server && { server }) } };
    case "first-run":
      // Each socket starts a claude of its own, which ends with it.
      return { path: "/api/term/first-run", query: { worker: target.worker, configDir: target.dir } };
  }
}

// targetKey is the same for two targets that mean the same terminal, as the page makes a new one at each read of its state.
export function targetKey(target: TerminalTarget): string {
  const { path, query } = terminalAddress(target);
  return `${path}?${new URLSearchParams(query)}`;
}

// imagePlace is where an image for target's prompt goes (addImage), or null when it can't take one: only a window
// code-factory opened can.
export function imagePlace(target: TerminalTarget): { job: string } | { terminal: string } | null {
  switch (target.kind) {
    case "job":
      return { job: target.id };
    case "blank":
      return { terminal: target.id };
    case "window":
    case "first-run":
      return null;
  }
}

// RECONNECT is the name of the button that connects a disconnected terminal again (LiveTerminal.tsx).
export const RECONNECT = "Reconnect the terminal";

// canReconnect is whether target's terminal has that button.
export function canReconnect(target: TerminalTarget): boolean {
  switch (target.kind) {
    case "job":
    case "blank":
    case "window":
      return true;
    case "first-run":
      return false; // each of its connections starts a new claude
  }
}

// afterFailedSetup is what to do when target's terminal couldn't be set up.
export function afterFailedSetup(target: TerminalTarget): string {
  return canReconnect(target) ? `use ${RECONNECT}, in the window's title bar, to try again` : "close it to try again";
}
