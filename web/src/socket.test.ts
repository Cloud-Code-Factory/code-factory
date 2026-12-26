import { beforeEach, describe, expect, it, vi } from "vitest";

// Whether the server says this device's access to the terminal ended: only its own refusal does.
describe("terminalAccessEnded", () => {
  const TOKEN = "a".repeat(64);
  let ask: () => Promise<boolean>;
  const answers = (fn: () => Promise<Response>) => {
    const f = vi.fn((_url: string, _init: RequestInit) => fn());
    vi.stubGlobal("fetch", f);
    return f;
  };
  const json = (status: number, body: object) => () => Promise.resolve(new Response(JSON.stringify(body), { status }));

  beforeEach(async () => {
    vi.resetModules();
    window.localStorage.setItem("code-factory.token", TOKEN);
    ask = (await vi.importActual<typeof import("./socket")>("./socket")).terminalAccessEnded;
  });

  it.each([401, 403, 404])("is true on the server's %i", async (status) => {
    const f = answers(json(status, { error: "no" }));
    expect(await ask()).toBe(true);
    expect(f.mock.calls[0]![0]).toBe("/api/term/access");
    expect(f.mock.calls[0]![1].headers).toMatchObject({ Authorization: `Bearer ${TOKEN}` });
  });

  it.each([429, 500, 502, 503])("is false on a %i", async (status) => {
    answers(json(status, { error: "later" }));
    expect(await ask()).toBe(false);
  });

  it("is false when access stands, nothing answers, or something in between refuses", async () => {
    for (const fn of [
      json(200, {}),
      () => Promise.reject(new TypeError("Failed to fetch")),
      () => Promise.resolve(new Response("<html>Forbidden</html>", { status: 403 })),
    ]) {
      vi.resetModules();
      const { terminalAccessEnded } = await vi.importActual<typeof import("./socket")>("./socket");
      answers(fn);
      expect(await terminalAccessEnded()).toBe(false);
    }
  });

  it("asks once for terminals that ask together, and again later", async () => {
    const f = answers(json(200, {}));
    const now = vi.spyOn(Date, "now").mockReturnValue(1_000_000);
    await Promise.all([ask(), ask(), ask()]);
    expect(f).toHaveBeenCalledTimes(1);
    now.mockReturnValue(1_002_000);
    await ask();
    expect(f).toHaveBeenCalledTimes(2);
  });

  it("gives up on an answer that never comes", async () => {
    vi.useFakeTimers();
    try {
      vi.stubGlobal("fetch", (_url: string, init: RequestInit) =>
        new Promise((_, reject) => init.signal!.addEventListener("abort", () => reject(new Error("aborted")))),
      );
      const ended = ask();
      await vi.advanceTimersByTimeAsync(5000);
      expect(await ended).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it("is true with no token over http, without asking", async () => {
    window.localStorage.clear();
    const f = answers(json(200, {}));
    expect(await ask()).toBe(true);
    expect(f).not.toHaveBeenCalled();
  });
});

it("opens an account's first-run terminal at its own path, naming the worker and the folder", async () => {
  const opened: string[] = [];
  vi.stubGlobal("WebSocket", class {
    constructor(url: string) {
      opened.push(url);
    }
  });
  const { openFirstRunSocket } = await vi.importActual<typeof import("./socket")>("./socket");
  openFirstRunSocket("box", "~/.claude-ci", { cols: 100, rows: 30, background: false });
  const url = new URL(opened[0]!);
  expect(url.pathname).toBe("/api/term/first-run");
  expect(Object.fromEntries(url.searchParams)).toEqual({ worker: "box", configDir: "~/.claude-ci", cols: "100", rows: "30" });
});

it("says in the address when the page opened a terminal by itself", async () => {
  const opened: string[] = [];
  vi.stubGlobal("WebSocket", class {
    constructor(url: string) {
      opened.push(url);
    }
  });
  const { openTerminalSocket } = await vi.importActual<typeof import("./socket")>("./socket");
  openTerminalSocket("j1", { cols: 100, rows: 30, background: true });
  openTerminalSocket("j1", { cols: 100, rows: 30, background: false });
  expect(opened.map((u) => Object.fromEntries(new URL(u).searchParams))).toEqual([
    { job: "j1", cols: "100", rows: "30", background: "1" },
    { job: "j1", cols: "100", rows: "30" },
  ]);
});
