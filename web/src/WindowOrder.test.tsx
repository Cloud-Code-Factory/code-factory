import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Job, NeedsYou } from "./api";
import { App } from "./App";
import { job, terminal } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";

// The order of the desktop's windows: the taskbar, a phone's Windows list and tiling go A to Z by the name shown,
// ignoring case, numbers in names compared as numbers.

const LAYOUT_KEY = "code-factory.desktop.v1";

type Kept = { x: number; y: number; w: number; h: number; z?: number };

// keep puts an arrangement in this browser's storage, as an earlier visit left it.
function keep(wins: Record<string, Kept>, more: { opened?: string[]; autoTile?: boolean } = {}) {
  const stored = Object.fromEntries(Object.entries(wins).map(([k, w]) => [k, { z: 1, used: 1, ...w }]));
  window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ wins: stored, opened: [], ...more }));
}

function open() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
}

const named = (id: string, name: string, more: Partial<Job> = {}) => job({ id, name, ...more });
const waits = (id: string, name: string): NeedsYou => ({ job: id, name, repo: "acme/widgets", why: "asks a question" });
const windowOf = (name: string) => screen.findByRole("article", { name });
const top = (el: HTMLElement) => parseFloat(el.style.top);
const rectOf = (el: HTMLElement) => [el.style.left, el.style.top, el.style.width, el.style.height].map(parseFloat);
const tasks = () =>
  within(screen.getByRole("toolbar", { name: "Windows" }))
    .getAllByRole("button")
    .map((b) => b.getAttribute("aria-label"));
const rowNames = () =>
  [...screen.getByRole("list", { name: "Windows" }).querySelectorAll(".win-row-name")].map((n) => n.textContent);
// refresh has the page read the state again, as its next poll would.
const refresh = () => fireEvent.click(screen.getByRole("button", { name: /^(Pause all starting|Resume starting)$/ }));

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("the taskbar's order", () => {
  it("is A to Z ignoring case, jobs, blank terminals and unowned windows, open or not, mixed", async () => {
    keep({}, { opened: ["tmux:@1"] });
    installFakeApi({
      repos: [],
      jobs: [named("j1", "Zebra"), named("j2", "banana")],
      terminals: [terminal({ id: "t1", name: "Cherry" })],
      unknownWindows: [
        { id: "@1", name: "Date", dead: false },
        { id: "@2", name: "apple", dead: false },
        { id: "@3", name: "Elder", dead: false },
      ],
    });
    open();
    await windowOf("Date");
    await waitFor(() => expect(tasks()).toEqual(["apple, not open", "banana", "Cherry", "Date", "Elder, not open", "Zebra"]));
    // Minimizing and focusing move no button.
    fireEvent.click(within(await windowOf("banana")).getByRole("button", { name: "Minimize banana" }));
    fireEvent.click(screen.getByRole("button", { name: "Cherry" }));
    await waitFor(() =>
      expect(tasks()).toEqual(["apple, not open", "banana, minimized", "Cherry", "Date", "Elder, not open", "Zebra"]),
    );
  });

  it("is by the name alone, not the worker a button adds, as on a phone", async () => {
    keep({}, { opened: ["tmux:mini:@1"] });
    const resize = screenWidth(1200);
    installFakeApi({
      repos: [],
      jobs: [named("j1", "c", { worker: "mini" }), named("j2", "c 2")],
      terminals: [terminal({ id: "t1", name: "b", worker: "mini" }), terminal({ id: "t2", name: "b 2" }), terminal({ id: "t3", name: "a" })],
      unknownWindows: [
        { id: "@1", name: "d", dead: false, worker: "mini" },
        { id: "@2", name: "d 2", dead: false },
        { id: "@3", name: "e", dead: false, worker: "mini" },
      ],
    });
    open();
    await waitFor(() => expect(tasks()).toEqual(["a", "b on mini", "b 2", "c on mini", "c 2", "d on mini", "d 2, not open", "e on mini, not open"]));
    resize(390);
    fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
    await waitFor(() => expect(rowNames()).toEqual(["a", "b", "b 2", "c", "c 2", "d", "d 2", "e"]));
    // The list names a job's and a terminal's worker, and a tmux window's never.
    const rows = [...screen.getByRole("list", { name: "Windows" }).querySelectorAll(".win-row")];
    expect(rows.filter((r) => r.textContent?.includes("on mini")).map((r) => r.querySelector(".win-row-name")?.textContent)).toEqual(["b", "c"]);
  });

  it("compares numbers as numbers, and orders equal names the same whatever order the server lists them in", async () => {
    const same = [named("j8", "same", { status: "needs-you" }), named("j9", "Same")];
    const jobs = [named("j1", "widgets-spec-10"), named("j2", "widgets-spec-2")];
    const api = installFakeApi({ repos: [], jobs: [...jobs, ...same] });
    open();
    await windowOf("same");
    expect(tasks()).toEqual(["same", "Same", "widgets-spec-2", "widgets-spec-10"]);
    api.state = { ...api.state, jobs: [...same.reverse(), ...jobs, named("j3", "widgets-spec-3")] };
    refresh();
    await windowOf("widgets-spec-3");
    expect(tasks()).toEqual(["same", "Same", "widgets-spec-2", "widgets-spec-3", "widgets-spec-10"]);
  });
});

describe("the phone's Windows list's order", () => {
  it("puts everything waiting on you first, A to Z, then everything else, A to Z", async () => {
    screenWidth(390);
    installFakeApi({
      repos: [],
      jobs: [
        named("j1", "Zulu"),
        named("j2", "yankee", { status: "needs-you", waitsOnYou: true }),
        named("j3", "Bravo"),
        named("j4", "Kilo", { status: "needs-you", waitsOnYou: true }),
      ],
      terminals: [terminal({ id: "t1", name: "alpha" })],
      unknownWindows: [{ id: "@1", name: "Mike", dead: false }],
      // november has no window on the desktop
      needsYou: [waits("j2", "yankee"), waits("j9", "November"), waits("j4", "Kilo")],
    });
    open();
    fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
    await screen.findByRole("list", { name: "Windows" });
    const order = ["Kilo", "November", "yankee", "alpha", "Bravo", "Mike", "Zulu"];
    expect(rowNames()).toEqual(order);
    // A running job whose window closed keeps its place.
    fireEvent.click(screen.getByRole("button", { name: /^Bravo/ }));
    await windowOf("Bravo");
    act(() => sockets.find((s) => s.job === "j3")!.socket.onclose?.({ code: 4000 }));
    await screen.findByRole("list", { name: "Windows" });
    expect(rowNames()).toEqual(order);
  });
});

describe("tiling's order", () => {
  const jobs = [named("j1", "zebra"), named("j2", "Mango"), named("j3", "apple")];
  const places = async () => [top(await windowOf("apple")), top(await windowOf("Mango")), top(await windowOf("zebra"))];
  const ascending = async () => {
    const p = await places();
    expect(p[0]).toBeLessThan(p[1]!);
    expect(p[1]).toBeLessThan(p[2]!);
  };
  // Tall and narrow, so that the windows tile in one column.
  beforeEach(() => sizeTheDesk(500, 1500));
  const jumbled = {
    j1: { x: 0, y: 0, w: 400, h: 300 },
    j2: { x: 20, y: 700, w: 400, h: 300, z: 2 },
    j3: { x: 40, y: 400, w: 400, h: 300, z: 3 },
  };

  it("is the taskbar's on a first visit", async () => {
    installFakeApi({ repos: [], jobs });
    open();
    await waitFor(ascending);
  });

  it.each([
    ["Tile", () => screen.getByRole("button", { name: "Tile the windows" })],
    ["Cascade", () => screen.getByRole("button", { name: "Cascade the windows" })],
    ["Auto tile", () => screen.getByRole("checkbox", { name: "Auto tile" })],
  ])("is the taskbar's for %s", async (_, control) => {
    keep(jumbled);
    installFakeApi({ repos: [], jobs });
    open();
    await windowOf("zebra");
    fireEvent.click(control());
    await waitFor(ascending);
  });

  it("is how Cascade stacks them too, so one in front covers no other's title", async () => {
    keep({ ...jumbled, j3: { ...jumbled.j3, z: 9 } });
    installFakeApi({ repos: [], jobs });
    open();
    await windowOf("zebra");
    fireEvent.click(screen.getByRole("button", { name: "Cascade the windows" }));
    const z = async (name: string) => Number((await windowOf(name)).style.zIndex);
    await waitFor(async () => expect([await z("apple"), await z("Mango"), await z("zebra")]).toEqual([1, 2, 3]));
  });

  it("is the taskbar's when Auto tile tiles a new window in", async () => {
    keep({ j1: jumbled.j1, j2: jumbled.j2 }, { autoTile: true });
    const api = installFakeApi({ repos: [], jobs: jobs.slice(0, 2) });
    open();
    await windowOf("zebra");
    api.state = { ...api.state, jobs };
    refresh();
    await windowOf("apple");
    await waitFor(ascending);
  });
});

describe("a change of order", () => {
  const wins = { j1: { x: 40, y: 50, w: 500, h: 300 }, j2: { x: 600, y: 60, w: 520, h: 320, z: 2 } };

  it("by a new window sorting first neither moves the others nor reconnects their terminals", async () => {
    keep(wins);
    const jobs = [named("j1", "mango"), named("j2", "zebra")];
    const api = installFakeApi({ repos: [], jobs });
    open();
    const a = await windowOf("mango");
    const b = await windowOf("zebra");
    await waitFor(() => expect(sockets).toHaveLength(2));
    const before = [rectOf(a), rectOf(b)];
    api.state = { ...api.state, jobs: [...jobs, named("j0", "Apple")] };
    refresh();
    await windowOf("Apple");
    expect(tasks()).toEqual(["Apple", "mango", "zebra"]);
    expect([rectOf(a), rectOf(b)]).toEqual(before);
    expect(a).toBeInTheDocument();
    expect(b).toBeInTheDocument();
    expect(sockets.map((s) => s.job).sort()).toEqual(["j0", "j1", "j2"]);
    expect(sockets.some((s) => s.socket.closed)).toBe(false);
  });

  // A tmux window renamed, say. Auto tile is on: only the set of windows changing tiles them again.
  it("alone moves no window, in the page or on the desk, and leaves the keyboard and the connections", async () => {
    const placed = { "tmux:@1": wins.j1, "tmux:@2": wins.j2 };
    keep(placed, { opened: ["tmux:@1", "tmux:@2"], autoTile: true });
    const windows = (first: string) => [
      { id: "@1", name: first, dead: false },
      { id: "@2", name: "mango", dead: false },
    ];
    const api = installFakeApi({ repos: [], jobs: [], unknownWindows: windows("apple") });
    open();
    const a = await windowOf("apple");
    const b = await windowOf("mango");
    await waitFor(() => expect(sockets).toHaveLength(2));
    const before = [rectOf(a), rectOf(b)];
    const helper = a.querySelector("textarea")!;
    act(() => helper.focus());
    const blurred = vi.fn();
    helper.addEventListener("blur", blurred);
    const moved = new MutationObserver(() => {});
    moved.observe(a.parentElement!, { childList: true });

    // The server lists them the other way round too.
    api.state = { ...api.state, unknownWindows: windows("zebra").reverse() };
    refresh();
    await waitFor(() => expect(tasks()).toEqual(["mango", "zebra"]));
    expect(moved.takeRecords()).toEqual([]);
    moved.disconnect();
    expect(await windowOf("zebra")).toBe(a);
    expect([rectOf(a), rectOf(b)]).toEqual(before);
    expect(document.activeElement).toBe(helper);
    expect(blurred).not.toHaveBeenCalled();
    expect(sockets).toHaveLength(2);
    expect(sockets.some((s) => s.socket.closed)).toBe(false);
  });
});
