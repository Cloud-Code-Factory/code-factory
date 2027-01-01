import { act, cleanup, render, screen, within } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Display, DisplayWait } from "../generated/server";
import * as reload from "../reload";
import { token as consoleToken } from "../token";
import { START_MS } from "./newPage";
import { POLL_MS } from "./useSummary";
import { WallDisplay } from "./WallDisplay";

const TOKEN = "d".repeat(64);
const NEW_TOKEN = "e".repeat(64);

const summary = (more: Partial<Display> = {}): Display => ({
  answeredAt: "2026-03-10T14:30:00-05:00",
  dimmed: false,
  theme: "device",
  page: "abc",
  needsYou: [], needsYouCount: 0,
  running: [], runningCount: 0,
  failed: [], failedCount: 0,
  upNext: [], upNextCount: 0,
  autoPaused: false,
  accounts: [], accountCount: 0,
  workers: [], workerCount: 0,
  ...more,
});
const wait = (more: Partial<DisplayWait> = {}): DisplayWait => ({ repo: "acme/shop", numbers: [12], title: "Saved carts", wait: "permission", seconds: 300, ...more });
const running: Partial<Display> = {
  running: [{ repo: "acme/shop", numbers: [7], title: "Gift cards", status: "turn-ended", seconds: 3900 }],
  runningCount: 1,
};

// The Mac: what it answers next, and the tokens it was asked with.
let answer: () => Response | Promise<Response>;
let asked: string[];
const ok = (d: Display) => () => Response.json(d);

beforeEach(() => {
  vi.useFakeTimers();
  window.localStorage.clear();
  window.history.replaceState(null, "", `/display#token=${TOKEN}`);
  asked = [];
  answer = ok(summary());
  vi.stubGlobal("fetch", (path: string, init: RequestInit) => {
    expect(path).toBe("/api/display");
    asked.push(new Headers(init.headers).get("Authorization")!.replace("Bearer ", ""));
    return new Promise<Response>((resolve, reject) => {
      init.signal!.addEventListener("abort", () => reject(new Error("aborted")));
      Promise.resolve().then(answer).then(resolve, reject);
    });
  });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
async function open(d?: Partial<Display>) {
  if (d) answer = ok(summary(d));
  render(<WallDisplay />);
  await pass(0);
}

describe("the wall display's token", () => {
  it("is kept apart from the console's, and taken out of the address", async () => {
    window.localStorage.setItem("code-factory.token", "c".repeat(64));
    await open();
    expect(asked).toEqual([TOKEN]);
    expect(window.location.hash).toBe("");
    expect(consoleToken()).toBe("c".repeat(64));
    cleanup();
    await open(); // opened again without the link
    expect(asked).toEqual([TOKEN, TOKEN]);
  });

  it("asks nothing without a display link", async () => {
    window.history.replaceState(null, "", "/display");
    await open();
    expect(screen.getByRole("heading", { name: "Open the display link" })).toBeInTheDocument();
    await pass(10 * POLL_MS);
    expect(asked).toEqual([]);
  });

  it("stops asking once refused, a reload included, until a new display link is opened", async () => {
    await open(running);
    answer = () => Response.json({ error: "no" }, { status: 401 });
    await pass(POLL_MS);
    expect(screen.getByRole("heading", { name: "This display link no longer works" })).toBeInTheDocument();
    expect(screen.queryByText("Gift cards")).not.toBeInTheDocument();
    await pass(20 * POLL_MS);
    expect(asked).toHaveLength(2);
    cleanup();
    await open();
    await pass(20 * POLL_MS);
    expect(asked).toHaveLength(2);

    answer = ok(summary(running));
    window.history.replaceState(null, "", `/display#token=${NEW_TOKEN}`);
    act(() => void window.dispatchEvent(new HashChangeEvent("hashchange")));
    await pass(0);
    expect(asked.at(-1)).toBe(NEW_TOKEN);
    expect(screen.getByText("Gift cards")).toBeInTheDocument();
  });

  it("keeps a new display link's token, opened in another tab, when its own is refused", async () => {
    await open(running);
    window.localStorage.setItem("code-factory.display-token", NEW_TOKEN);
    answer = () => Response.json({ error: "no" }, { status: 401 });
    await pass(POLL_MS);
    expect(screen.getByRole("heading", { name: "This display link no longer works" })).toBeInTheDocument();
    cleanup();
    await open(running);
    expect(asked.at(-1)).toBe(NEW_TOKEN);
  });
});

describe("Needs you on the wall display", () => {
  const kinds: [DisplayWait["wait"], RegExp][] = [
    ["permission", /permission/], ["question", /question/], ["input", /your input/], ["screen", /on its screen/], ["trust", /trust/],
    ["setup", /first-run setup/], ["merge", /waits for your Merge/], ["merge-stuck", /merge is stuck/], ["stalled", /Stalled/],
    ["nothing-to-build", /nothing to build/], ["other", /Waits on you/],
  ];
  it.each(kinds)("takes the screen over for %s", async (kind, words) => {
    await open({ needsYou: [wait({ wait: kind })], needsYouCount: 1, runningCount: 2, upNextCount: 3 });
    expect(screen.getByRole("heading", { name: "Needs you" })).toBeInTheDocument();
    const longest = screen.getByRole("region", { name: "Waiting longest" });
    expect(longest).toHaveTextContent("acme/shop #12");
    expect(longest).toHaveTextContent("Saved carts");
    expect(longest).toHaveTextContent(words);
    expect(longest).toHaveTextContent("for 5 min");
    expect(screen.getByText("2 running")).toBeInTheDocument();
    expect(screen.queryByText(/Up next/)).not.toBeInTheDocument();
  });

  it("shows the longest waiting large, the others below it, and counts the rest", async () => {
    await open({
      needsYou: [wait(), wait({ title: "Checkout", pullRequest: 20, wait: "merge" }), wait({ title: "shop-claude-1", numbers: [] }), wait({ title: "Search" })],
      needsYouCount: 7,
      failedCount: 1,
    });
    expect(within(screen.getByRole("region", { name: "Waiting longest" })).getByText("Saved carts")).toBeInTheDocument();
    const others = within(screen.getByRole("list", { name: "Also waiting" })).getAllByRole("listitem");
    expect(others.map((o) => o.querySelector(".title")!.textContent)).toEqual(["Checkout", "shop-claude-1", "Search"]);
    expect(others[0]).toHaveTextContent("PR #20");
    expect(screen.getByText("+3 more")).toBeInTheDocument();
    expect(screen.getByText("1 failed")).toBeInTheDocument();
  });
});

describe("the wall display with nothing waiting", () => {
  it("shows what runs, in the console's words, and where", async () => {
    await open({
      running: [
        ...running.running!,
        { repo: "acme/api", numbers: [1, 2, 3, 4], title: "Webhooks", worker: "forge", status: "working", seconds: 20, unreachable: true },
      ],
      runningCount: 6,
    });
    const rows = within(screen.getByRole("region", { name: /Running now/ })).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("Gift cards1 h 5 minacme/shop #7 · the Macturn ended");
    expect(rows[1]).toHaveTextContent("acme/api #1, #2 +2 · forge");
    expect(rows[1]).toHaveTextContent("worker unreachable");
    expect(screen.getByText("+4 more")).toBeInTheDocument();
  });

  it("has a cloud or a server before the title of a job on a worker, by its kind, and an Apple logo on the Mac's", async () => {
    const on = (worker: string, workerKind?: "cloud" | "own") => ({ ...running.running![0]!, worker, workerKind });
    await open({ running: [...running.running!, on("nimbus", "cloud"), on("forge", "own"), on("gone")], runningCount: 4 });
    const rows = within(screen.getByRole("region", { name: /Running now/ })).getAllByRole("listitem");
    const icons = rows.map((row) => row.querySelector(".title")!.firstElementChild!);
    for (const icon of icons) {
      expect(icon).toHaveClass("runs-on");
      expect(icon).toHaveAttribute("aria-hidden", "true"); // the machine is named under the title
    }
    expect(icons.map((icon) => [icon.getAttribute("data-icon"), icon.getAttribute("title")])).toEqual([
      ["apple", "Runs on the Mac"],
      ["cloud", "Runs on the cloud worker nimbus"],
      ["server", "Runs on your worker forge"],
      ["server", "Runs on the worker gone"],
    ]);
  });

  it("shows failed jobs on a line, without taking over, until they are dismissed", async () => {
    await open({ ...running, failed: [{ repo: "acme/shop", title: "Broken" }], failedCount: 2 });
    expect(screen.getByRole("region", { name: "Failed" })).toHaveTextContent("2 failedBroken acme/shop +1 more");
    expect(screen.getByText("Gift cards")).toBeInTheDocument();
    answer = ok(summary(running));
    await pass(POLL_MS);
    expect(screen.queryByRole("region", { name: "Failed" })).not.toBeInTheDocument();
  });

  it("shows what is up next in each repo, whether Auto is on there, and Auto paused", async () => {
    await open({
      upNext: [
        { repo: "acme/api", numbers: [3], title: "Plans", auto: "paused" },
        { repo: "acme/shop", numbers: [9], title: "Coupons", auto: "off" },
      ],
      upNextCount: 2,
      autoPaused: true,
    });
    expect(screen.getByRole("heading", { name: /All quiet/ })).toBeInTheDocument();
    const next = screen.getByRole("region", { name: /Up next in each repo/ });
    expect(next).toHaveTextContent("Auto is paused");
    expect(within(next).getAllByRole("listitem").map((l) => l.textContent)).toEqual(["Auto pausedacme/api#3 Plans", "Auto offacme/shop#9 Coupons"]);
  });

  it("has the accounts, the workers and the Mac with a dot at its foot, and nothing to press", async () => {
    await open({
      accounts: [{ name: "", left: [{ window: "five_hour", percent: 62 }, { window: "seven_day", percent: 48 }] }, { name: "work", left: [] }],
      accountCount: 2,
      workers: [{ name: "forge", kind: "own", health: "ok" }, { name: "anvil", kind: "own", health: "problem" }, { name: "box", kind: "own", health: "setting-up" }],
      workerCount: 3,
    });
    expect(screen.getByRole("list", { name: "Accounts" })).toHaveTextContent("Default account 5 h 62%, 7 d 48% leftwork usage not known");
    expect(screen.getByRole("list", { name: "Workers" })).toHaveTextContent(/^forgeanvil problembox being set up$/);
    const mac = screen.getByText("The Mac").closest<HTMLElement>(".mac")!;
    expect(mac).toHaveTextContent(/^The Mac$/);
    expect(mac.querySelector(".dot")).toBeInTheDocument();
    expect(screen.queryByText(/answered/)).not.toBeInTheDocument();
    expect(document.querySelectorAll("a, button, input, select, [tabindex]")).toHaveLength(0);
  });
});

// The summary answers at 14:30 in the Mac's zone, five hours behind UTC. The tests run in another zone, by another clock.
describe("the finish estimate on the wall display", () => {
  const heading = () => screen.getByRole("heading", { name: /^Running now/ });
  const takeover: Partial<Display> = { needsYou: [wait()], needsYouCount: 1 };

  it("is by Running now's count: the time in the Mac's zone and the time left by the Mac's clock, whatever the device's", async () => {
    vi.setSystemTime("2031-07-01T03:00:00Z");
    await open({ ...running, runningCount: 6, finish: "2026-03-10T23:17:00-05:00" });
    expect(heading()).toHaveTextContent("Running now 6 +5 more done ~11:17 PM (in 8h 47m)");
    cleanup();
    await open({ ...running, finish: "2026-03-10T15:04:00-05:00" });
    expect(heading()).toHaveTextContent("Running now 1 done ~3:04 PM (in 34m)");
  });

  it("has its date first when that isn't today by the Mac's date", async () => {
    await open({ ...running, answeredAt: "2026-12-22T18:55:00-05:00", finish: "2026-12-23T09:05:00-05:00" });
    expect(heading()).toHaveTextContent("done ~Dec 23, 9:05 AM (in 14h 10m)");
    cleanup();
    await open({ ...running, answeredAt: "2026-12-22T18:55:00-05:00", finish: "2026-12-22T19:05:00-05:00" }); // the next day in UTC
    expect(heading()).toHaveTextContent("done ~7:05 PM (in 10m)");
  });

  it("has midnight's hour and noon's as 12", async () => {
    for (const [time, says] of [["00:05", "12:05 AM"], ["11:59", "11:59 AM"], ["12:00", "12:00 PM"], ["13:00", "1:00 PM"]]) {
      await open({ ...running, answeredAt: "2026-03-10T00:00:00-05:00", finish: `2026-03-10T${time}:00-05:00` });
      expect(heading()).toHaveTextContent(`done ~${says} (in `);
      cleanup();
    }
  });

  it("is by the running count in a takeover", async () => {
    await open({ ...takeover, runningCount: 2, failedCount: 1, finish: "2026-03-10T15:04:00-05:00" });
    expect(screen.getByText(/^2 running/)).toHaveTextContent(/^2 running, done ~3:04 PM \(in 34m\)$/);
    expect(screen.getByText("1 failed")).toBeInTheDocument();
  });

  it("isn't there with nothing running, nor when the Mac sends none", async () => {
    const finish = "2026-03-10T15:04:00-05:00";
    for (const d of [{ finish }, { finish, failed: [{ repo: "acme/shop", title: "Broken" }], failedCount: 1 }, { ...takeover, finish }, running, { ...takeover, runningCount: 2 }]) {
      await open(d);
      expect(screen.getByRole("main")).not.toHaveTextContent(/done|~|\(in/);
      cleanup();
    }
  });

  it("stays as last sent while the Mac is slow to answer", async () => {
    await open({ ...running, finish: "2026-03-10T15:04:00-05:00" });
    answer = () => Promise.reject(new TypeError("network"));
    await pass(74_000);
    expect(screen.getByText(/slow to answer/)).toBeInTheDocument();
    expect(heading()).toHaveTextContent("done ~3:04 PM (in 34m)");
  });
});

describe("CPU and memory on the wall display", () => {
  const history = (...last: (number | null)[]) => [...Array<null>(60 - last.length).fill(null), ...last];
  const machines: Partial<Display> = {
    mac: { cpu: 12, memory: 41 },
    workers: [
      { name: "forge", kind: "own", health: "ok", figures: { cpu: 23, memory: 58, level: "warn" } },
      { name: "anvil", kind: "own", health: "ok", figures: { memory: 97, level: "critical" } },
      { name: "box", kind: "own", health: "problem" },
    ],
    workerCount: 3,
  };
  const graph = { worker: "forge", cpu: history(10, 20, null, 40, 23), memory: history(50, 50, null, 60, 58) };

  const workers = () => within(screen.getByRole("list", { name: "Workers" })).getAllByRole("listitem");
  const graphs = () => screen.queryAllByRole("img", { name: /^(CPU|Memory)/ });

  it("shows every machine's current figures, a placeholder for a CPU not known yet, and its health alone without any", async () => {
    await open(machines);
    const rows = workers();
    expect(rows.map((r) => r.textContent)).toEqual(["forge CPU 23% mem 58%", "anvil CPU – mem 97%", "box problem"]);
    expect(within(rows[0]!).getByText("CPU 23% mem 58%")).toHaveAttribute("data-level", "warn");
    expect(within(rows[1]!).getByText("CPU – mem 97%")).toHaveAttribute("data-level", "critical");
    expect(screen.getByText("CPU 12% mem 41%").parentElement).toHaveTextContent("The Mac CPU 12% mem 41%");
    expect(graphs()).toEqual([]);
  });

  it("says what a cloud worker has used this month, however it is, and nothing for a worker whose usage isn't known", async () => {
    const cloud: Partial<Display> = {
      workers: [
        { name: "forge", kind: "cloud", health: "ok", figures: { cpu: 23, memory: 58 }, usageCents: 1840 },
        { name: "anvil", kind: "cloud", health: "problem", usageCents: 0 },
        { name: "mini", kind: "own", health: "ok", figures: { cpu: 5, memory: 40 } },
      ],
      workerCount: 3,
    };
    await open(cloud);
    expect(workers().map((r) => r.textContent)).toEqual(["forge CPU 23% mem 58% $18.40 this month", "anvil problem $0.00 this month", "mini CPU 5% mem 40%"]);
    cleanup();
    await open({ ...cloud, graph });
    expect(screen.getByRole("region", { name: /^forge/ })).toHaveTextContent(/Memory 58% \$18\.40 this month$/);
  });

  it("draws the last half hour of the worker it is on, with a gap where there were no figures", async () => {
    await open({ ...machines, graph });
    const own = screen.getByRole("region", { name: "forge, the last 30 minutes" });
    const cpu = within(own).getByRole("img", { name: "CPU 23%" });
    expect(within(own).getByRole("img", { name: "Memory 58%" })).toBeInTheDocument();
    // Two lines: the points before the gap, and those after it, at the right edge. 100% is at the top.
    expect(cpu.querySelector("path")).toHaveAttribute("d", "M55 90L56 80M58 60L59 77");
  });

  it.each([
    ["ok", "", "OK"],
    ["problem", " problem", undefined],
    ["checking", " checking", undefined],
    ["setting-up", " being set up", undefined],
  ] as const)("has a dot by a worker that is %s, on the workers line and by its graphs, and says OK only to assistive technology", async (health, word, label) => {
    const one: Partial<Display> = { workers: [{ name: "forge", kind: "own", health }], workerCount: 1 };
    const check = (place: HTMLElement) => {
      expect(place).toHaveAttribute("data-health", health);
      expect(place.querySelectorAll(".dot")).toHaveLength(1);
      expect(within(place).queryByRole("img", { name: "OK" }) !== null).toBe(label === "OK");
      expect(screen.queryByText("OK")).not.toBeInTheDocument();
    };
    await open(one);
    expect(workers()[0]!.textContent).toBe(`forge${word}`);
    check(workers()[0]!);
    cleanup();
    await open({ ...one, graph: { worker: "forge", cpu: history(), memory: history() } }); // too few points to draw
    const own = screen.getByRole("region", { name: /^forge/ });
    expect(own).toHaveTextContent(`forge${word}CPU –Memory –`);
    check(own);
  });

  it("has an icon for each machine's kind between its dot and its name: at the foot, by the graphs and in a takeover", async () => {
    // marks are what a name is made of, in the page's order.
    const marks = (place: Element) => {
      const [dot, icon, name] = place.querySelector("b")!.children;
      expect(icon).toHaveAttribute("aria-hidden", "true");
      return [dot!.className, icon!.getAttribute("data-icon"), name!.textContent];
    };
    const mac = () => marks(screen.getByText("The Mac").closest(".mac")!);
    const fleet: Partial<Display> = {
      workers: [{ name: "forge", kind: "own", health: "ok" }, { name: "nimbus", kind: "cloud", health: "checking" }],
      workerCount: 2,
    };
    await open(fleet);
    expect(workers().map(marks)).toEqual([["dot", "server", "forge"], ["dot", "cloud", "nimbus"]]);
    expect(mac()).toEqual(["dot", "apple", "The Mac"]);
    cleanup();
    await open({ ...fleet, graph: { ...graph, worker: "nimbus" }, needsYou: [wait()], needsYouCount: 1 });
    expect(marks(screen.getByRole("region", { name: /^nimbus/ }))).toEqual(["dot", "cloud", "nimbus"]);
    expect(within(screen.getByRole("main")).getByText("The Mac")).toBeInTheDocument();
    expect(mac()).toEqual(["dot", "apple", "The Mac"]);
    cleanup();
    await open(); // no workers
    expect(mac()).toEqual(["dot", "apple", "The Mac"]);
  });

  it("names the worker it is on once, by its graphs, and the others on the workers line", async () => {
    await open({ ...machines, workerCount: 5, graph });
    expect(screen.getAllByText("forge")).toHaveLength(1);
    expect(within(screen.getByRole("region", { name: /^forge/ })).getByText("forge")).toBeInTheDocument();
    expect(workers().map((r) => r.textContent)).toEqual(["anvil CPU – mem 97%", "box problem", "+2 more"]);
  });

  it("has no workers line on the only worker's screen", async () => {
    await open({ workers: machines.workers!.slice(0, 1), workerCount: 1, graph });
    expect(screen.getByRole("region", { name: /^forge/ })).toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Workers" })).not.toBeInTheDocument();
  });

  it("shows the current figures alone with too little history, and no old figure as current", async () => {
    await open({ ...machines, graph: { worker: "forge", cpu: history(23), memory: history(58) } });
    const own = screen.getByRole("region", { name: "forge, the last 30 minutes" });
    expect(own).toHaveTextContent("CPU 23%");
    expect(own).toHaveTextContent("Memory 58%");
    expect(graphs()).toEqual([]);
    cleanup();
    await open({ workers: [{ name: "forge", kind: "own", health: "problem" }], workerCount: 1, graph });
    expect(screen.getByRole("img", { name: "CPU not known now" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: /^forge/ })).toHaveTextContent("CPU –");
  });

  it("keeps the graph while Needs you takes the screen over, its worker named once, and the Mac on the takeover's last line", async () => {
    const takeover = { ...machines, needsYou: [wait()], needsYouCount: 1 };
    await open({ ...takeover, graph });
    const own = screen.getByRole("region", { name: "forge, the last 30 minutes" });
    expect(own).toHaveTextContent("forgeCPU 23%Memory 58%");
    expect(within(own).getByRole("img", { name: "OK" })).toBeInTheDocument();
    expect(graphs()).toHaveLength(2);
    expect(screen.getAllByText("forge")).toHaveLength(1);
    expect(workers().map((r) => r.textContent)).toEqual(["anvil CPU – mem 97%", "box problem"]);
    expect(screen.getAllByText("The Mac")).toHaveLength(1);
    expect(screen.getByRole("main")).toHaveTextContent(/The Mac CPU 12% mem 41%$/);
    cleanup();
    await open(takeover); // on a screen that is no worker's
    expect(graphs()).toEqual([]);
    expect(workers()[0]).toHaveTextContent("forge CPU 23% mem 58%");
  });
});

describe("the wall display when the Mac doesn't answer", () => {
  const broken: [string, () => Response | Promise<Response>][] = [
    ["can't be reached", () => Promise.reject(new TypeError("network"))],
    ["never answers", () => new Promise<Response>(() => {})],
    ["fails", () => new Response("", { status: 502 })],
  ];
  const slow = () => screen.queryByText(/slow to answer/)?.textContent;
  const late = (ms: number, d: Partial<Display>) => () => new Promise<Response>((resolve) => setTimeout(() => resolve(Response.json(summary(d))), ms));

  it.each(broken)("keeps the last data up when it %s, says how old it is, and gives way to a message after 75 seconds", async (_, answers) => {
    await open(running);
    answer = answers;
    await pass(15_000);
    expect(screen.getByText("Gift cards")).toBeInTheDocument();
    expect(slow()).toBeUndefined();
    await pass(1000);
    expect(slow()).toBe("The Mac is slow to answer. Last updated 16s ago.");
    await pass(24_000);
    expect(slow()).toBe("The Mac is slow to answer. Last updated 40s ago.");
    await pass(1000);
    expect(slow()).toBe("The Mac is slow to answer. Last updated 41s ago.");
    await pass(33_000);
    expect(slow()).toBe("The Mac is slow to answer. Last updated 74s ago.");
    expect(screen.getByText("Gift cards")).toBeInTheDocument();

    await pass(1000);
    expect(screen.getByRole("heading", { name: "Can't reach the Mac" })).toBeInTheDocument();
    expect(screen.getByRole("main")).toHaveTextContent("It last answered at 2:30 PM, 1 min ago. Trying again.");
    expect(screen.queryByText("Gift cards")).not.toBeInTheDocument();
    expect(slow()).toBeUndefined();
    await pass(3 * 60_000);
    expect(screen.getByRole("main")).toHaveTextContent(/2:30 PM, 4 min ago/);

    answer = ok(summary(running));
    await pass(35_000);
    expect(screen.getByText("Gift cards")).toBeInTheDocument();
    expect(slow()).toBeUndefined();
  });

  it("keeps what needs you up", async () => {
    await open({ needsYou: [wait()], needsYouCount: 1 });
    answer = broken[0]![1];
    await pass(74_000);
    expect(within(screen.getByRole("region", { name: "Waiting longest" })).getByText("Saved carts")).toBeInTheDocument();
    expect(slow()).toBe("The Mac is slow to answer. Last updated 74s ago.");
  });

  it("takes an answer that comes after 29 seconds, and is back to normal with it", async () => {
    await open(running);
    answer = late(29_000, { running: [{ ...running.running![0]!, title: "Coupons" }], runningCount: 1 });
    await pass(33_000);
    expect(slow()).toMatch(/33s ago/);
    await pass(1000);
    expect(screen.getByText("Coupons")).toBeInTheDocument();
    expect(slow()).toBeUndefined();
  });

  it("gives a request up after 30 seconds, and asks again", async () => {
    await open(running);
    answer = broken[1]![1];
    await pass(POLL_MS + 29_000);
    expect(asked).toHaveLength(2);
    await pass(1000 + POLL_MS);
    expect(asked).toHaveLength(3);
  });

  it.each(broken)("is connecting for 75 seconds when it %s from the start", async (_, answers) => {
    answer = answers;
    await open();
    await pass(74_000);
    expect(screen.getByRole("heading", { name: "Connecting to the Mac…" })).toBeInTheDocument();
    await pass(1000);
    expect(screen.getByRole("heading", { name: "Can't reach the Mac" })).toBeInTheDocument();
    expect(screen.getByRole("main")).toHaveTextContent("It hasn't answered since this page opened.");
  });

  it("says at once that it is blocked, and keeps trying", async () => {
    await open(running);
    answer = () => Response.json({ error: "too many" }, { status: 429 });
    await pass(POLL_MS);
    expect(screen.getByRole("heading", { name: /blocked this screen/ })).toBeInTheDocument();
    expect(screen.queryByText("Gift cards")).not.toBeInTheDocument();
    answer = ok(summary(running));
    await pass(POLL_MS);
    expect(screen.getByText("Gift cards")).toBeInTheDocument();
  });

  it("still says it is blocked when the next request fails, until the Mac hasn't answered for 75 seconds", async () => {
    answer = () => Response.json({ error: "too many" }, { status: 429 });
    await open();
    answer = broken[0]![1];
    await pass(74_000);
    expect(screen.getByRole("heading", { name: /blocked this screen/ })).toBeInTheDocument();
    await pass(1000);
    expect(screen.getByRole("heading", { name: "Can't reach the Mac" })).toBeInTheDocument();
  });
});

describe("the wall display dimmed", () => {
  const dimmed = () => document.documentElement.hasAttribute("data-dimmed");
  const unreachable = () => Promise.reject(new TypeError("network"));
  afterEach(() => document.documentElement.removeAttribute("data-dimmed"));

  it("is dimmed and bright as the Mac says, within one poll, showing the same", async () => {
    await open(running);
    expect(dimmed()).toBe(false);
    answer = ok(summary({ ...running, dimmed: true }));
    await pass(POLL_MS);
    expect(dimmed()).toBe(true);
    expect(screen.getByText("Gift cards")).toBeInTheDocument();
    answer = ok(summary({ needsYou: [wait()], needsYouCount: 1 }));
    await pass(POLL_MS);
    expect(dimmed()).toBe(false);
  });

  it.each([true, false])("stays as it was while the Mac is slow or can't be reached (dimmed: %s), until it answers", async (was) => {
    await open({ dimmed: was });
    answer = unreachable;
    await pass(40_000);
    expect(screen.getByText(/slow to answer/)).toBeInTheDocument();
    expect(dimmed()).toBe(was);
    await pass(35_000);
    expect(screen.getByRole("heading", { name: "Can't reach the Mac" })).toBeInTheDocument();
    expect(dimmed()).toBe(was);
    await pass(60 * 60_000);
    expect(dimmed()).toBe(was);
    answer = ok(summary({ dimmed: !was }));
    await pass(POLL_MS);
    expect(dimmed()).toBe(!was);
  });

  it("is bright once its link is refused: that needs doing", async () => {
    await open({ dimmed: true });
    answer = () => Response.json({ error: "no" }, { status: 401 });
    await pass(POLL_MS);
    expect(dimmed()).toBe(false);
  });

  it("fades where the browser can, and changes though the fade is skipped", async () => {
    const fade = vi.fn((change: () => void) => {
      change();
      return { ready: Promise.reject(new Error("skipped")) };
    });
    Object.assign(document, { startViewTransition: fade });
    try {
      await open();
      expect(fade).not.toHaveBeenCalled();
      answer = ok(summary({ dimmed: true }));
      await pass(3 * POLL_MS);
      expect(fade).toHaveBeenCalledTimes(1);
      expect(dimmed()).toBe(true);
    } finally {
      Reflect.deleteProperty(document, "startViewTransition");
    }
  });
});

describe("the wall display's theme", () => {
  const theme = () => document.documentElement.getAttribute("data-theme");
  const clear = () => document.documentElement.removeAttribute("data-theme");
  afterEach(clear);
  const next = async (d: Partial<Display>) => {
    answer = ok(summary(d));
    await pass(POLL_MS);
  };

  it("is the device's until the Mac says light or dark, and again once it says to match it", async () => {
    await open();
    expect(theme()).toBeNull();
    await next({ theme: "dark" });
    expect(theme()).toBe("dark");
    await next({ theme: "light" });
    expect(theme()).toBe("light");
    await next({ theme: "device" });
    expect(theme()).toBeNull();
  });

  it("stays while the Mac can't be reached", async () => {
    await open({ theme: "dark" });
    answer = () => Promise.reject(new TypeError("network"));
    await pass(80_000);
    expect(screen.getByRole("heading", { name: "Can't reach the Mac" })).toBeInTheDocument();
    expect(theme()).toBe("dark");
  });

  it("is there after a reload before the first answer, matching the device included", async () => {
    await open({ theme: "dark" });
    const reopen = async () => {
      cleanup();
      clear();
      answer = () => new Promise<Response>(() => {});
      await open();
      expect(screen.getByRole("heading", { name: "Connecting to the Mac…" })).toBeInTheDocument();
    };
    await reopen();
    expect(theme()).toBe("dark");
    cleanup();
    await open({ theme: "device" });
    await reopen();
    expect(theme()).toBeNull();
  });

  it("works with storage off, without being remembered", async () => {
    const off = () => {
      throw new Error("storage is off");
    };
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(off);
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(off);
    await open({ theme: "dark" });
    expect(theme()).toBe("dark");
    await next({ theme: "dark" });
    expect(theme()).toBe("dark");
  });

  it("is kept while dimmed, for when it brightens", async () => {
    await open({ theme: "light", dimmed: true });
    expect(theme()).toBe("light");
    expect(document.documentElement).toHaveAttribute("data-dimmed");
    await next({ theme: "light" });
    expect(theme()).toBe("light");
    expect(document.documentElement).not.toHaveAttribute("data-dimmed");
  });

  it("has the shared palette's dark colours, and gives way to the dimmed ones", () => {
    const [palette, display] = ["src/palette.css", "src/display/display.css"].map((f) => readFileSync(f, "utf8")) as [string, string];
    const colours = (css: string, selector: string) => {
      const from = css.indexOf(`${selector} {`);
      expect(from, selector).toBeGreaterThan(-1);
      return css.slice(from, css.indexOf("}", from)).match(/--[\w-]+: [^;]+/g);
    };
    const dark = colours(palette, ':root:not([data-theme="light"])');
    expect(dark!.length).toBeGreaterThan(15);
    expect(colours(display, ':root[data-theme="dark"]')).toEqual(dark);
    // As specific as the themes, so it has to come after them.
    expect(display.indexOf(":root[data-dimmed] {")).toBeGreaterThan(display.indexOf(':root[data-theme="dark"] {'));
  });
});

describe("the wall display once Code Factory has another version of the page", () => {
  const html = (page: string, css = "new") =>
    `<!doctype html><html lang="en"><head><meta name="display-page" content="${page}"><script type="module" crossorigin src="/assets/display-1.js"></script>` +
    `<link rel="modulepreload" crossorigin href="/assets/chunk-1.js"><link rel="stylesheet" crossorigin href="/assets/${css}.css"></head><body><div id="root"></div></body></html>`;
  let serve: (path: string) => Response; // the page and its files
  let got: string[]; // what was asked for of them
  let reloaded: ReturnType<typeof vi.spyOn>;
  const good = (path: string) => new Response(path === "/display" ? html("def") : "");
  const shown = () => document.querySelector<HTMLMetaElement>('meta[name="display-page"]')?.content;
  const script = () => document.querySelector("script")!.getAttribute("src")!;

  beforeEach(() => {
    reloaded = vi.spyOn(reload, "reloadPage").mockImplementation(() => {});
    document.head.innerHTML = '<meta name="display-page" content="abc">'; // as summary()'s page
    got = [];
    serve = good;
    const api = fetch;
    vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
      if (path === "/api/display") return api(path, init);
      got.push(path);
      return serve(path);
    });
  });
  afterEach(() => {
    document.head.innerHTML = "";
    document.body.innerHTML = "";
  });

  it("puts the new page in its place without a navigation, and stops asking", async () => {
    await open(running);
    await pass(POLL_MS);
    expect(got).toEqual([]);
    expect(shown()).toBe("abc");

    answer = ok(summary({ page: "def" }));
    await pass(POLL_MS);
    expect(shown()).toBe("def");
    expect(document.compatMode).toBe("CSS1Compat");
    expect([...got].sort()).toEqual([script(), "/assets/chunk-1.js", "/assets/new.css", "/display"].sort());
    expect(window.location.href).not.toContain(TOKEN);
    expect(window.localStorage.getItem("code-factory.display-token")).toBe(TOKEN);

    // The old page is done: neither its polls nor a new link has it ask again.
    const before = asked.length;
    document.getElementById("root")!.textContent = "started";
    window.history.replaceState(null, "", `/display#token=${NEW_TOKEN}`);
    window.dispatchEvent(new HashChangeEvent("hashchange"));
    await pass(20 * POLL_MS);
    expect(asked).toHaveLength(before);
    expect(reloaded).not.toHaveBeenCalled();
  });

  it("does so when the very first answer comes from another version than the page did", async () => {
    await open({ page: "def" });
    await pass(0);
    expect(shown()).toBe("def");
  });

  it("gives the page's script a new address each time, so it runs again when its name is the same", async () => {
    await open({ page: "def" });
    const first = script();
    expect(first).toMatch(/^\/assets\/display-1\.js\?at=\d+$/);
    cleanup();
    await pass(1000);
    serve = (path) => new Response(path === "/display" ? html("ghi", "newer") : "");
    render(<WallDisplay />, { container: document.getElementById("root")! });
    answer = ok(summary({ page: "ghi" }));
    await pass(POLL_MS);
    expect(shown()).toBe("ghi");
    expect(script()).toMatch(/^\/assets\/display-1\.js\?at=\d+$/);
    expect(script()).not.toBe(first);
  });

  const bad: [string, (path: string) => Response][] = [
    ["can't be fetched", () => { throw new TypeError("network"); }],
    ["is an error", () => new Response(html("def"), { status: 502 })],
    ["is something else", () => new Response("<p>Sign in to the network</p>")],
    ["is yet another version", (path) => new Response(path === "/display" ? html("xyz") : "")],
    ["has a script that isn't there", (path) => (path.includes(".js") ? new Response("", { status: 404 }) : good(path))],
    ["has a stylesheet that isn't there", (path) => (path.includes(".css") ? new Response("", { status: 404 }) : good(path))],
  ];
  it.each(bad)("keeps what it shows while the new page %s, and tries again", async (_, answers) => {
    await open(running);
    serve = answers;
    answer = ok(summary({ page: "def" }));
    await pass(2 * POLL_MS);
    expect(got.filter((p) => p === "/display")).toHaveLength(2);
    expect(shown()).toBe("abc");
    expect(within(document.body).getByText("Gift cards")).toBeInTheDocument(); // screen keeps to the body before a test's new page

    serve = good;
    await pass(POLL_MS);
    expect(shown()).toBe("def");
    expect(reloaded).not.toHaveBeenCalled();
  });

  it("says it is loading the new page, not that the Mac is away, for as long as the Mac answers", async () => {
    await open(running);
    serve = () => { throw new TypeError("network"); };
    answer = ok(summary({ page: "def" }));
    await pass(40 * POLL_MS);
    expect(within(document.body).getByText("Gift cards")).toBeInTheDocument();
    expect(within(document.body).getByText(/^Code Factory was updated: loading its new page\. Last updated/)).toBeInTheDocument();

    answer = () => { throw new TypeError("network"); };
    await pass(20 * POLL_MS);
    expect(within(document.body).getByRole("heading", { name: "Can't reach the Mac" })).toBeInTheDocument();
  });

  it("reloads when the new page shows nothing, once the Mac has a good page", async () => {
    await open({ page: "def" });
    expect(shown()).toBe("def");
    serve = () => { throw new TypeError("network"); };
    await pass(START_MS + 2 * POLL_MS);
    expect(reloaded).not.toHaveBeenCalled();
    serve = good;
    await pass(POLL_MS);
    expect(reloaded).toHaveBeenCalledTimes(1);
    await pass(10 * POLL_MS);
    expect(reloaded).toHaveBeenCalledTimes(1);
  });
});
