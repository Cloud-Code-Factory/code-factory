import { vi } from "vitest";
import type { At } from "../socket";

// Stand-ins for xterm.js (it needs a canvas jsdom hasn't got) and the terminal's WebSocket. The test setup
// (test/setup.ts) puts them in place of @xterm/xterm, @xterm/addon-fit and ./socket for every test file, so no test
// mocks them itself: a test reads what the page did through terms, sockets and fit, and calls resetTerminals before
// each test.

export const terms: FakeTerm[] = [];

// sockets is every terminal socket the page opened, in order: a job's (job), a tmux window's code-factory doesn't own
// (window, on worker or none for the Mac's), a blank terminal's (terminal) or a first run's (worker alone), with the size it asked for and the URL the real one would open.
export const sockets: {
  job: string;
  window?: string;
  worker?: string;
  terminal?: string;
  cols: number;
  rows: number;
  background: boolean;
  url: string;
  socket: FakeSocket;
}[] = [];

// fit is the fit addon's state: propose, when set, is the size a terminal's box holds (the real one measures it; jsdom
// lays nothing out, so by default it proposes nothing), and fits counts how many times it was asked.
export const fit: {
  propose: ((t: FakeTerm) => { cols: number; rows: number } | undefined) | null;
  fits: number;
} = { propose: null, fits: 0 };

type Size = { cols: number; rows: number };

export class FakeTerm {
  cols = 100;
  rows = 30;
  options: { fontSize?: number; [k: string]: unknown };
  focused = 0; // how many times it was given the keyboard
  disposed = false;
  helper?: HTMLTextAreaElement;
  written: string[] = []; // what was written to the screen, decoded
  onDataFn?: (d: string) => void; // xterm's typed-input handler: a test types by calling it
  onResizeFns: ((s: Size) => void)[] = [];
  // the modes the app has asked for, as xterm reports them (a test sets them as the app would)
  modes = { applicationCursorKeysMode: false };
  // the OSC handlers addons registered (the clipboard addon's 52): a test sends an app's OSC sequence with osc
  oscHandlers = new Map<number, (data: string) => boolean | Promise<boolean>>();
  parser = {
    registerOscHandler: (id: number, fn: (data: string) => boolean | Promise<boolean>) => {
      this.oscHandlers.set(id, fn);
      return { dispose: () => this.oscHandlers.delete(id) };
    },
  };
  constructor(opts: { fontSize?: number; [k: string]: unknown } = {}) {
    this.options = { ...opts };
    terms.push(this);
  }
  loadAddon(a: { activate?: (t: FakeTerm) => void }) {
    a.activate?.(this);
  }
  open(el: HTMLElement) {
    this.helper = document.createElement("textarea");
    el.appendChild(this.helper);
  }
  // xterm's helper textarea, where its keyboard input goes
  get textarea() {
    return this.helper;
  }
  resize(cols: number, rows: number) {
    if (cols === this.cols && rows === this.rows) return;
    this.cols = cols;
    this.rows = rows;
    for (const fn of this.onResizeFns) fn({ cols, rows });
  }
  write(d: string | Uint8Array) {
    this.written.push(typeof d === "string" ? d : new TextDecoder().decode(d));
  }
  // osc is an app in the pane sending OSC id;data, as xterm's parser hands it to the handler registered for id.
  osc(id: number, data: string): boolean | Promise<boolean> | undefined {
    return this.oscHandlers.get(id)?.(data);
  }
  // input is data sent to the app as if typed (an OSC 52 query's reply): like xterm's, it goes out through onData.
  input(d: string) {
    this.onDataFn?.(d);
  }
  onData(fn: (d: string) => void) {
    this.onDataFn = fn;
    return { dispose() {} };
  }
  onResize(fn: (s: Size) => void) {
    this.onResizeFns.push(fn);
    return { dispose() {} };
  }
  onSelectionFns: (() => void)[] = [];
  selection = ""; // xterm's own selection: a test makes or clears it with select
  hasSelection() {
    return this.selection !== "";
  }
  onSelectionChange(fn: () => void) {
    this.onSelectionFns.push(fn);
    return { dispose() {} };
  }
  select(text: string) {
    this.selection = text;
    for (const fn of this.onSelectionFns) fn();
  }
  focus() {
    this.focused++;
    this.helper?.focus();
  }
  dispose() {
    this.disposed = true;
  }
}

export class FakeFit {
  term?: FakeTerm;
  activate(t: FakeTerm) {
    this.term = t;
  }
  fit() {}
  proposeDimensions() {
    fit.fits++;
    return this.term && fit.propose ? fit.propose(this.term) : undefined;
  }
}

export class FakeSocket {
  binaryType = "blob";
  readyState = 1;
  closed = false;
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: ((e: { code: number; reason?: string }) => void) | null = null;
  sent: (string | Uint8Array)[] = [];
  send(d: string | Uint8Array) {
    this.sent.push(d);
  }
  close() {
    this.closed = true;
  }
}

// frames is what the page sent on a socket as text frames (resize, scroll and the like), parsed.
export function frames(s: FakeSocket): Record<string, unknown>[] {
  return s.sent.filter((d): d is string => typeof d === "string").map((d) => JSON.parse(d) as Record<string, unknown>);
}

const sizeOf = ({ cols, rows, background }: At) => `cols=${cols}&rows=${rows}${background ? "&background=1" : ""}`;

export function openFakeSocket(job: string, at: At): FakeSocket {
  const socket = new FakeSocket();
  sockets.push({ job, ...at, url: `/api/term?job=${job}&${sizeOf(at)}`, socket });
  return socket;
}

// openFakeWindowSocket stands for the terminal on a tmux window code-factory doesn't own.
// worker is the worker it is on; none for the Mac's.
export function openFakeWindowSocket(window: string, at: At, worker?: string, server?: string): FakeSocket {
  const socket = new FakeSocket();
  const on = (worker ? `&worker=${worker}` : "") + (server ? `&server=${server}` : "");
  sockets.push({ job: "", window, worker, ...at, url: `/api/term?window=${window}${on}&${sizeOf(at)}`, socket });
  return socket;
}

// openFakeBlankSocket stands for the terminal on a blank terminal.
export function openFakeBlankSocket(terminal: string, at: At): FakeSocket {
  const socket = new FakeSocket();
  sockets.push({
    job: "",
    terminal,
    ...at,
    url: `/api/term?terminal=${terminal}&${sizeOf(at)}`,
    socket,
  });
  return socket;
}

// openFakeFirstRunSocket stands for the terminal that finishes an account's first-run setup on a worker.
export function openFakeFirstRunSocket(worker: string, configDir: string, at: At): FakeSocket {
  const socket = new FakeSocket();
  sockets.push({ job: "", worker, ...at, url: `/api/term/first-run?worker=${worker}&configDir=${configDir}&${sizeOf(at)}`, socket });
  return socket;
}

// access is the server's answer to whether this device's access to the terminal ended, asked before a terminal connects
// again; asked counts the times.
export const access = { ended: false, asked: 0 };

export function fakeAccessEnded(): Promise<boolean> {
  access.asked++;
  return Promise.resolve(access.ended);
}

export function resetTerminals() {
  access.ended = false;
  access.asked = 0;
  terms.length = 0;
  sockets.length = 0;
  fit.propose = null;
  fit.fits = 0;
}

// The desktop measured at width by height (jsdom lays nothing out): only the desk element has a size.
export function sizeTheDesk(width = 1200, height = 800) {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockImplementation(function (this: Element) {
    return this.classList.contains("desk") ? width : 0;
  });
  vi.spyOn(Element.prototype, "clientHeight", "get").mockImplementation(function (this: Element) {
    return this.classList.contains("desk") ? height : 0;
  });
}
