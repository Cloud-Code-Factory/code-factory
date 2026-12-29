import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The installable console's files in web/public (ADR 0008), which the build copies to web/dist for the server.
// The tests run in web/ (npm test).
const pub = (name: string) => resolve("public", name);

describe("the web app manifest", () => {
  it("makes the console installable: a name, standalone, the start URL, and 192 and 512 pixel icons that exist", () => {
    const m = JSON.parse(readFileSync(pub("manifest.webmanifest"), "utf8")) as {
      name: string;
      short_name: string;
      start_url: string;
      display: string;
      icons: { src: string; sizes: string; type: string }[];
    };
    expect(m.name).toBe("Code Factory");
    expect(m.short_name).toBeTruthy();
    expect(m.start_url).toBe("/");
    expect(m.display).toBe("standalone");
    for (const size of ["192x192", "512x512"]) {
      const icon = m.icons.find((i) => i.sizes === size);
      expect(icon?.type).toBe("image/png");
      expect(existsSync(pub(icon!.src.slice(1)))).toBe(true);
    }
  });
});

type Listener = (event: { waitUntil: (p: Promise<unknown>) => void } & Record<string, unknown>) => void;

// worker runs sw.js against a stand-in for the service worker's global scope, on https://cf.example.net or origin, where
// fetch is the network.
function worker(
  windows: { url: string; focus: () => Promise<unknown>; navigate: (u: string) => Promise<unknown> }[] = [],
  { origin = "https://cf.example.net", fetch = () => Promise.reject(new TypeError("Failed to fetch")) }: { origin?: string; fetch?: () => Promise<unknown> } = {},
) {
  const on: Record<string, Listener> = {};
  const shown: { title: string; options: { body: string; data: { url: string } } }[] = [];
  const opened: string[] = [];
  const self = {
    location: new URL(origin),
    fetch,
    addEventListener: (type: string, f: Listener) => (on[type] = f),
    skipWaiting: () => {},
    registration: {
      showNotification: async (title: string, options: { body: string; data: { url: string } }) => shown.push({ title, options }),
    },
    clients: {
      claim: async () => {},
      matchAll: async () => windows,
      openWindow: async (u: string) => opened.push(u),
    },
  };
  new Function("self", readFileSync(pub("sw.js"), "utf8"))(self);
  const fire = async (type: string, event: Record<string, unknown>) => {
    let wait: Promise<unknown> = Promise.resolve();
    on[type]!({ ...event, waitUntil: (p) => (wait = p) });
    await wait;
  };
  // load is a request the browser hands the worker: what it answers with, or undefined when it leaves it alone.
  const load = async (path: string, request: { mode?: string; method?: string } = {}) => {
    let answer: Promise<Response> | undefined;
    on.fetch!({ request: { url: new URL(path, origin).href, method: "GET", mode: "navigate", ...request }, respondWith: (r: Promise<Response>) => (answer = r), waitUntil: () => {} });
    return answer;
  };
  return { fire, shown, opened, load };
}

describe("the service worker", () => {
  it("shows a push and opens the job's window at a tap", async () => {
    const w = worker();
    const data = { json: () => ({ title: "Code Factory: j1 failed", body: "its window closed", url: "/#/job/j1" }) };
    await w.fire("push", { data });
    expect(w.shown).toEqual([{ title: "Code Factory: j1 failed", options: expect.objectContaining({ body: "its window closed" }) }]);
    const notification = { data: w.shown[0]!.options.data, close: vi.fn() };
    await w.fire("notificationclick", { notification });
    expect(w.opened).toEqual(["https://cf.example.net/#/job/j1"]);
  });

  it("brings an open console forward at the route, and never leaves its own origin", async () => {
    const navigate = vi.fn(async () => {});
    const focus = vi.fn(async () => undefined);
    const w = worker([{ url: "https://cf.example.net/", focus, navigate }]);
    await w.fire("notificationclick", { notification: { data: { url: "/" }, close: () => {} } });
    expect(focus).toHaveBeenCalled();
    expect(navigate).toHaveBeenCalledWith("https://cf.example.net/");
    const away = worker();
    await away.fire("notificationclick", { notification: { data: { url: "//evil.example/x" }, close: () => {} } });
    expect(away.opened).toEqual(["https://cf.example.net/"]);
  });
});

describe("the service worker when Code Factory doesn't answer", () => {
  const MAC = "Code Factory isn't running. Open it from Applications to continue.";
  const mac = { origin: "http://127.0.0.1:7390" };
  // shown is the page the worker answers the console's with, as a document.
  const shown = async (r: Response | undefined) => new DOMParser().parseFromString(await r!.text(), "text/html");
  const text = (d: Document, selector: string) => d.querySelector(selector)!.textContent!.replace(/\s+/g, " ").trim();
  const words = (d: Document) => text(d, "[role=status]");

  it.each(["http://127.0.0.1:7390", "http://localhost:7390", "http://[::1]:7390"])("says it isn't running, on the Mac's own console at %s", async (origin) => {
    expect(words(await shown(await worker([], { origin }).load("/")))).toBe(MAC);
  });

  it("says elsewhere that it can't be reached, without claiming why", async () => {
    expect(words(await shown(await worker().load("/")))).toBe(
      "Can't reach Code Factory The Mac may be asleep or offline, Code Factory may not be running there, or this device may be offline.",
    );
  });

  it.each(["http://127.0.0.1:7390", "https://cf.example.net"])("says that it checks by itself, with a Refresh button, at %s", async (origin) => {
    const d = await shown(await worker([], { origin }).load("/"));
    expect(text(d, "main")).toMatch(/This page checks again every few seconds\. Refresh$/);
    expect(d.querySelector("button")!.textContent).toBe("Refresh");
  });

  it.each([502, 503, 504, 520, 522, 530])("counts a gateway's own %i as no answer", async (status) => {
    const w = worker([], { fetch: async () => new Response("<h1>Bad gateway</h1>", { status }) });
    expect(words(await shown(await w.load("/")))).toMatch(/^Can't reach Code Factory/);
  });

  it("gives up on a load that never ends", async () => {
    vi.useFakeTimers();
    try {
      const answer = worker([], { ...mac, fetch: () => new Promise(() => {}) }).load("/");
      await vi.advanceTimersByTimeAsync(30_000);
      expect(words(await shown(await answer))).toBe(MAC);
    } finally {
      vi.useRealTimers();
    }
  });

  it.each([
    ["the console", new Response("<!doctype html>", { status: 200 })],
    ["Code Factory's own refusal", new Response('{"error":"not addressed to this console"}', { status: 403 })],
    ["Code Factory's own error with a gateway's status", new Response('{"error":"disk full"}', { status: 503 })],
    ["the way to the sign-in page", { type: "opaqueredirect", status: 0 }],
  ])("passes on %s as it came", async (_, answer) => {
    expect(await worker([], { fetch: async () => answer }).load("/")).toBe(answer);
  });

  it("leaves every other request alone", async () => {
    const w = worker();
    for (const path of ["/login", "/enroll", "/display", "/api/state", "/assets/index-abc.js", "/remote-link", "https://other.example/"]) {
      expect(await w.load(path), path).toBeUndefined();
    }
    expect(await w.load("/", { mode: "cors" })).toBeUndefined(); // the page's own reads, the message's among them
    expect(await w.load("/", { method: "POST" })).toBeUndefined();
  });

  it("is a page of its own, that loads nothing, runs under its own policy and is never kept", async () => {
    const r = (await worker([], mac).load("/"))!;
    const csp = r.headers.get("Content-Security-Policy")!;
    expect(r.headers.get("Content-Type")).toBe("text/html; charset=utf-8");
    expect(r.headers.get("Cache-Control")).toBe("no-store");
    const d = await shown(r);
    expect(d.querySelectorAll("[src], link[rel=stylesheet]")).toHaveLength(0);
    expect(csp).toContain("default-src 'none'");
    expect(csp).toContain(`script-src 'nonce-${d.querySelector("script")!.getAttribute("nonce")}'`);
    expect(csp).toContain("connect-src 'self'");
    expect(readFileSync(pub("sw.js"), "utf8")).not.toMatch(/\bcaches\b|indexedDB/);
  });

  // The message's script, run on its page as the browser would: fetch is the network and reload its own.
  async function watching(fetch: (path: string) => Promise<unknown>) {
    const d = await shown(await worker([], mac).load("/"));
    const reload = vi.fn();
    new Function("fetch", "location", "document", d.querySelector("script")!.textContent!)(fetch, { reload }, d);
    return { reload, button: d.querySelector("button")!, main: () => text(d, "main") };
  }

  it("loads the console again once Code Factory answers, and not before", async () => {
    vi.useFakeTimers();
    try {
      let answer: () => Promise<unknown> = () => Promise.reject(new TypeError("Failed to fetch"));
      const { reload } = await watching(() => answer());
      await vi.advanceTimersByTimeAsync(10_000);
      answer = async () => new Response("<h1>Bad gateway</h1>", { status: 502 });
      await vi.advanceTimersByTimeAsync(10_000);
      expect(reload).not.toHaveBeenCalled();
      answer = async () => new Response("<!doctype html>");
      await vi.advanceTimersByTimeAsync(5000);
      expect(reload).toHaveBeenCalledTimes(1);
    } finally {
      vi.useRealTimers();
    }
  });

  describe("Refresh", () => {
    const STILL = "Still no answer.";
    const refused = () => Promise.reject(new TypeError("Failed to fetch"));
    beforeEach(() => void vi.useFakeTimers());
    afterEach(() => void vi.useRealTimers());

    it("asks for the console's page at once, and loads the console once there is an answer", async () => {
      const fetch = vi.fn(async (_: string) => new Response("<!doctype html>"));
      const { reload, button } = await watching(fetch);
      button.click();
      expect(fetch).toHaveBeenCalledTimes(1);
      expect(fetch.mock.calls[0]![0]).toBe("/");
      await vi.advanceTimersByTimeAsync(100); // sooner than the half second
      expect(reload).toHaveBeenCalledTimes(1);
      await vi.advanceTimersByTimeAsync(10_000);
      expect(reload).toHaveBeenCalledTimes(1);
      expect(button.disabled).toBe(true); // till the console has loaded
    });

    it("says Checking… for half a second though refused at once, then that there is still no answer, until the next click", async () => {
      const { reload, button, main } = await watching(refused);
      button.click();
      await vi.advanceTimersByTimeAsync(400);
      expect(button.disabled).toBe(true);
      expect(button.textContent).toBe("Checking…");
      expect(main()).not.toContain(STILL);
      await vi.advanceTimersByTimeAsync(200);
      expect(button.disabled).toBe(false);
      expect(button.textContent).toBe("Refresh");
      expect(main()).toContain(STILL);
      button.click();
      expect(main()).not.toContain(STILL);
      await vi.advanceTimersByTimeAsync(600);
      expect(main()).toContain(STILL);
      expect(reload).not.toHaveBeenCalled();
    });

    it.each([502, 503, 504, 520, 522, 530])("counts a gateway's own %i as no answer", async (status) => {
      const { reload, button, main } = await watching(async () => new Response("<h1>Bad gateway</h1>", { status }));
      button.click();
      await vi.advanceTimersByTimeAsync(600);
      expect(main()).toContain(STILL);
      expect(reload).not.toHaveBeenCalled();
    });

    it("stays as it is through the automatic checks", async () => {
      const fetch = vi.fn(refused);
      const { button, main } = await watching(fetch);
      for (let i = 0; i < 50; i++) {
        await vi.advanceTimersByTimeAsync(200);
        expect(button.disabled).toBe(false);
        expect(button.textContent).toBe("Refresh");
        expect(main()).not.toContain(STILL);
      }
      expect(fetch).toHaveBeenCalled();
    });
  });
});
