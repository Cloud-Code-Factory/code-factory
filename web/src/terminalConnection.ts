import { openTerminalSocket, terminalAccessEnded } from "./socket";
import type { TerminalTarget } from "./terminalTarget";

// A live terminal's connection to the server (internal/term): it opens the target's socket, keeps it open, and passes on
// what comes. It knows nothing of the screen it is for (LiveTerminal.tsx), so it imports neither xterm nor React. A lost
// connection (a phone that suspended the page, a network drop, a worker that can't be reached) connects again by itself.
const ENDED = 4000; // internal/term CloseEnded: the session ended, and its window closes
const SETUP = 4001; // internal/term CloseSetup: the terminal couldn't be set up (the reason says why); the window stays
// internal/term CloseUnreachable: the job's worker can't be reached. Its session carries on there: the terminal
// connects again, as after a close with none of these codes, which is a lost connection.
const UNREACHABLE = 4002;
const CANT_REACH = "the worker can't be reached"; // internal/term CantReach: its reason, unless the worker refused
const ACCESS = 4003; // internal/term CloseAccess: this device's access ended (signed out, revoked); the session carries on
// Connecting again waits longer each time: RETRY_FIRST doubled, up to RETRY_LAST, started over once the screen is back.
const RETRY_FIRST = 2000;
const RETRY_LAST = 30000;
// How long a socket has to show it is alive once the page is back: with a frame (the answer to a ping), or, before its
// first screen, by opening or with a frame. On a worker that can take several seconds: the server opens the socket
// before it attaches, and answers no ping until it has.
const ALIVE_MS = 5000;
const CONNECTING_MS = 15000;
// How long any socket has to open, and then to send its first screen, before it is given up and another tried: on a
// network that drops everything, a browser can take minutes to say so. Longer than the server takes to say a worker
// can't be reached (internal/tmux callLimit), which it does before it opens the socket.
const OPEN_MS = 30000;

export type Size = { cols: number; rows: number };

// Closed is why the terminal isn't connected: for good, or, when lost or unreachable, until it has connected again. After
// a failed setup, only reconnect connects it again.
// Unreachable has a why when the worker refused the connection.
export type Closed =
  | { how: "ended" | "setup" | "access" | "unreachable"; why?: string }
  | { how: "lost"; why?: undefined };

// Events is what to do with what comes.
export type Events = {
  screen: (bytes: Uint8Array) => void;
  copyMode: (on: boolean) => void; // the server says whether tmux's copy mode is on in the pane; a worker's never does
  closed: (closed: Closed | null) => void; // null once the screen is back
  trying: (on: boolean) => void; // a try to connect again is under way, or over: connected, or closed says why not
  ready: () => void; // standing may have become alive, or over: whoever waits to type should look again
};

export type Connection = {
  // type sends d to the session as typed. False when it was dropped, as everything typed while disconnected is.
  type: (d: string) => boolean;
  send: (message: { type: "scroll"; lines: number } | { type: "leave" }) => void;
  // resized says the terminal has a new size here; inUse, that it is in use here, so it takes the size.
  resized: (size: Size) => void;
  inUse: (size: Size) => void;
  // reconnect tries to connect a disconnected terminal again now, in use here at that size, and starts the retry wait
  // over. It does nothing while connected or during a try, nor once the session or this device's access has ended.
  reconnect: (at: Size) => void;
  // standing is whether what is typed now gets there: alive; unsure, connected as far as the browser says, but not heard
  // from since the page came back; away, until the terminal has connected again; or over, never by itself.
  standing: () => "alive" | "unsure" | "away" | "over";
  close: () => void;
};

// connectTerminal opens target's terminal at size, and keeps it open until close. using is whether it is in use here, so
// it takes the size (internal/term sizes): from the start when opened by hand, and after inUse, until the server is next
// heard from. If the socket turns out dead before that, the next one takes the size.
export function connectTerminal(target: TerminalTarget, size: Size, using: boolean, on: Events): Connection {
  let server: string | undefined; // the tmux server a window's terminal is on, once it has said (its server frame)
  // The socket in use, or null while disconnected: waiting to connect again, or for good (final). Events of any other
  // socket are late ones, and change nothing.
  let socket: WebSocket | null = null;
  let final: "ended" | "access" | "setup" | "closed" | null = null; // why it no longer connects again by itself
  let trying = false; // from asking about access for a reconnect until its screen, or its failure
  let away = false; // from a lost connection until the screen is back: what is typed meanwhile is dropped
  let retry: ReturnType<typeof setTimeout> | undefined;
  let alive: ReturnType<typeof setTimeout> | undefined;
  let checking = false; // the page is back, and the socket hasn't shown yet that it is alive (wake)
  let drawn = false; // whether the socket in use has sent its screen
  let wait = RETRY_FIRST;
  let attempt = 0; // the latest reconnect: one that was overtaken while it asked about access opens nothing
  const isOpen = (s: WebSocket | null) => s?.readyState === WebSocket.OPEN;
  const hidden = () => document.visibilityState === "hidden";

  const sendText = (m: object) => {
    if (socket && isOpen(socket)) socket.send(JSON.stringify(m));
  };
  const sendSize = (background: boolean) =>
    sendText({ type: "resize", cols: size.cols, rows: size.rows, ...(background && { background }) });

  const setTrying = (now: boolean) => {
    if (now === trying) return;
    trying = now;
    on.trying(now);
  };

  const connect = () => {
    const s = openTerminalSocket(target, { cols: size.cols, rows: size.rows, background: !using }, server);
    socket = s;
    drawn = false;
    s.binaryType = "arraybuffer";
    // Resized (a phone turned, its keyboard gone) or used while it connected, which couldn't be sent then.
    const { cols, rows } = size;
    const used = using;
    s.onopen = () => {
      if (s !== socket) return;
      expectScreen(s);
      if (using && !used) sendSize(false);
      else if (size.cols !== cols || size.rows !== rows) sendSize(true);
    };
    s.onmessage = (e: MessageEvent) => {
      if (s !== socket) return;
      const checked = drawn || typeof e.data !== "string";
      if (checked) {
        clearTimeout(alive);
        checking = false;
        using = false;
      }
      // Text frames: {"type":"mode"} says whether copy mode is on ({"type":"pong"} needs nothing); the rest is the
      // screen.
      if (typeof e.data === "string") {
        const m = parseFrame(e.data);
        if (m?.type === "mode") on.copyMode(m.in_mode === true);
        else if (m?.type === "server") server = m.server;
      } else {
        wait = RETRY_FIRST;
        away = false;
        drawn = true;
        setTrying(false);
        on.closed(null);
        on.screen(new Uint8Array(e.data as ArrayBuffer));
      }
      if (checked) on.ready();
    };
    s.onclose = (e: CloseEvent) => {
      if (s !== socket) return;
      if (e.code === ENDED) finish({ how: "ended" });
      else if (e.code === ACCESS) finish({ how: "access" });
      else if (e.code === SETUP) finish({ how: "setup", why: e.reason });
      else if (e.code !== UNREACHABLE) retryLater({ how: "lost" });
      else retryLater({ how: "unreachable", why: e.reason === CANT_REACH ? undefined : e.reason });
    };
    expectScreen(s);
  };
  const expectScreen = (s: WebSocket) => {
    clearTimeout(alive);
    alive = setTimeout(() => {
      if (s !== socket || hidden()) return; // hidden, it is left to wake
      retryLater({ how: "lost" });
      s.close();
    }, OPEN_MS);
  };
  const retryLater = (closed: Closed & { how: "lost" | "unreachable" }) => {
    disconnect(closed);
    retry = setTimeout(reconnect, wait);
    wait = Math.min(2 * wait, RETRY_LAST);
  };
  const finish = (closed: Closed & { how: "ended" | "access" | "setup" }) => {
    final = closed.how;
    socket = null;
    clearTimeout(alive);
    setTrying(false);
    on.closed(closed);
    on.ready();
  };
  const disconnect = (closed: Closed & { how: "lost" | "unreachable" }) => {
    socket = null;
    away = true;
    checking = false;
    clearTimeout(alive);
    setTrying(false);
    on.closed(closed);
  };
  // reconnect opens a new socket, unless this device's access has ended. Not while the page is hidden: wake does it
  // once the page is back.
  const reconnect = () => {
    clearTimeout(retry);
    if (hidden()) return;
    const n = ++attempt;
    setTrying(true);
    void terminalAccessEnded().then((ended) => {
      if (n !== attempt) return;
      if (hidden()) setTrying(false);
      else if (ended) finish({ how: "access" });
      else connect();
    });
  };
  // wake is the page back in view, or the browser back online: a terminal that is disconnected connects at once, and
  // one whose socket reads as open has to show that it is, since a phone that slept isn't told of a dead connection.
  const wake = () => {
    if (final || hidden()) return;
    if (!socket) {
      wait = RETRY_FIRST;
      reconnect();
      return;
    }
    const s = socket;
    const opened = isOpen(s);
    checking = true;
    if (opened) sendText({ type: "ping" });
    clearTimeout(alive);
    alive = setTimeout(
      () => {
        if (s !== socket || hidden()) return;
        disconnect({ how: "lost" });
        s.close();
        wait = RETRY_FIRST;
        reconnect();
      },
      opened && drawn ? ALIVE_MS : CONNECTING_MS,
    );
  };

  connect();
  document.addEventListener("visibilitychange", wake);
  window.addEventListener("online", wake);
  const enc = new TextEncoder();
  return {
    type: (d) => {
      if (!socket || away || !isOpen(socket)) return false;
      socket.send(enc.encode(d));
      return true;
    },
    send: sendText,
    resized: (to) => {
      size = to;
      sendSize(true);
    },
    inUse: (at) => {
      size = at;
      using = true;
      sendSize(false);
    },
    reconnect: (at) => {
      if (socket || trying || (final && final !== "setup")) return;
      final = null;
      away = true;
      size = at;
      using = true;
      wait = RETRY_FIRST;
      reconnect();
    },
    standing: () => (final ? "over" : away || !isOpen(socket) ? "away" : checking ? "unsure" : "alive"),
    close: () => {
      document.removeEventListener("visibilitychange", wake);
      window.removeEventListener("online", wake);
      clearTimeout(retry);
      clearTimeout(alive);
      attempt++;
      final = "closed";
      const last = socket;
      socket = null;
      last?.close();
    },
  };
}

// parseFrame is a text frame from the server, or null for one that isn't JSON.
function parseFrame(data: string): { type?: string; in_mode?: boolean; server?: string } | null {
  try {
    return JSON.parse(data) as { type?: string; in_mode?: boolean; server?: string };
  } catch {
    return null;
  }
}
