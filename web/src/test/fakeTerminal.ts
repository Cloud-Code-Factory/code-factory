import { vi } from "vitest";

// Stand-ins for xterm.js (it needs a canvas jsdom hasn't got) and the browser's WebSocket. The test setup
// (test/setup.ts) puts them in place of @xterm/xterm, @xterm/addon-fit and WebSocket for every test file, so no test
// mocks them itself: a test reads what the page did through terms, sockets and fit, and calls resetTerminals before
// each test.

export const terms: FakeTerm[] = [];

// sockets is every terminal socket the page opened, in order, as its address says: a job's (job), a tmux window's
// code-factory doesn't own (window, on worker or none for the Mac's), a blank terminal's (terminal) or a first run's
// (worker alone), with the size it asked for. address is what the browser was given, and url its path and query,
// decoded so that a test reads easily.
export const sockets: {
  job: string;
  window?: string;
  worker?: string;
  terminal?: string;
  cols: number;
  rows: number;
  background: boolean;
  address: string;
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
  static readonly OPEN = 1; // the only state the page reads
  binaryType = "blob";
  readyState = 1;
  closed = false;
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: ((e: { code: number; reason?: string }) => void) | null = null;
  sent: (string | Uint8Array)[] = [];
  constructor(address: string) {
    const { pathname, search, searchParams: q } = new URL(address);
    const named = (name: string) => q.get(name) ?? undefined;
    sockets.push({
      job: named("job") ?? "",
      window: named("window"),
      worker: named("worker"),
      terminal: named("terminal"),
      cols: Number(q.get("cols")),
      rows: Number(q.get("rows")),
      background: q.get("background") === "1",
      address,
      url: pathname + decodeURIComponent(search),
      socket: this,
    });
  }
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
