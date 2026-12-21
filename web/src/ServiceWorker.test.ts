import { existsSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it, vi } from "vitest";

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

// worker runs sw.js against a stand-in for the service worker's global scope, on https://cf.example.net.
function worker(windows: { url: string; focus: () => Promise<unknown>; navigate: (u: string) => Promise<unknown> }[] = []) {
  const on: Record<string, Listener> = {};
  const shown: { title: string; options: { body: string; data: { url: string } } }[] = [];
  const opened: string[] = [];
  const self = {
    location: { origin: "https://cf.example.net" },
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
  return { fire, shown, opened };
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
