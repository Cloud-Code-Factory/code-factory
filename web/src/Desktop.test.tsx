import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRow, jobRows, showView } from "./test/views";
import { resetTerminals, sizeTheDesk, sockets, terms } from "./test/fakeTerminal";
import { job, repo as repoOf } from "./test/builders";

const LAYOUT_KEY = "code-factory.desktop.v1";

const one = job({ id: "j1" });
const two = job({ id: "j2", status: "needs-you", waitsOnYou: true });

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

// keep puts an arrangement in this browser's storage, as an earlier visit left it.
function keep(wins: Record<string, { x: number; y: number; w: number; h: number; z?: number; max?: boolean }>) {
  const stored = Object.fromEntries(Object.entries(wins).map(([k, w]) => [k, { z: 1, used: 1, ...w }]));
  window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ wins: stored, opened: [] }));
}

// keepAutoTile turns Auto tile on in the arrangement kept, as an earlier visit left it.
function keepAutoTile() {
  const l = JSON.parse(window.localStorage.getItem(LAYOUT_KEY) ?? '{"wins":{},"opened":[]}');
  window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ ...l, autoTile: true }));
}

function kept(id: string) {
  return JSON.parse(window.localStorage.getItem(LAYOUT_KEY) ?? "{}").wins?.[id];
}

function rectOf(el: HTMLElement) {
  const s = el.style;
  return { x: parseFloat(s.left), y: parseFloat(s.top), w: parseFloat(s.width), h: parseFloat(s.height) };
}

async function windowOf(name: string) {
  return screen.findByRole("article", { name });
}

// termOf finds the terminal shown in a window.
function termOf(win: HTMLElement) {
  const t = terms.find((x) => x.helper && win.contains(x.helper));
  if (!t) throw new Error("no terminal in that window");
  return t;
}

function titleBar(win: HTMLElement) {
  return win.querySelector("header") as HTMLElement;
}

// drag presses at from, moves to to, and lets go, as a pointer would.
function drag(el: HTMLElement, from: [number, number], to: [number, number]) {
  fireEvent.pointerDown(el, { button: 0, pointerId: 1, clientX: from[0], clientY: from[1] });
  fireEvent.pointerMove(window, { pointerId: 1, clientX: to[0], clientY: to[1] });
  fireEvent.pointerUp(window, { pointerId: 1, clientX: to[0], clientY: to[1] });
}

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("the desktop", () => {
  it("shows a window with its terminal for each live job, and none for a merged or failed one", async () => {
    installFakeApi({
      repos: [],
      jobs: [one, two, job({ id: "j3", status: "merged" }), job({ id: "j4", status: "failed" })],
    });
    openLink();
    render(<App />);
    const desk = await screen.findByRole("region", { name: "Desktop" });
    await waitFor(() => expect(within(desk).getAllByRole("article")).toHaveLength(2));
    expect(within(desk).getAllByRole("article").map((a) => a.getAttribute("aria-label"))).toEqual([
      "widgets-spec-1",
      "widgets-spec-2",
    ]);
    expect(within(await windowOf("widgets-spec-1")).getByRole("region", { name: "Terminal: widgets-spec-1" })).toBeInTheDocument();
    expect(sockets.map((s) => s.job).sort()).toEqual(["j1", "j2"]);
    expect(sockets.map((s) => s.background)).toEqual([true, true]); // shown by the page itself
  });

  it("shows the job's name and status in the title bar", async () => {
    installFakeApi({ repos: [], jobs: [two] });
    openLink();
    render(<App />);
    const bar = titleBar(await windowOf("widgets-spec-2"));
    expect(bar).toHaveTextContent("widgets-spec-2");
    expect(bar.querySelector("[data-status]")).toHaveTextContent("needs you");
  });

  it("names a job's worker in its title bar, and marks it when the worker can't be reached", async () => {
    installFakeApi({
      repos: [],
      jobs: [
        job({ id: "j1", worker: "cf-linux" }),
        job({ id: "j2", worker: "mini", unreachable: "2026-12-19T10:00:00Z" }),
        job({ id: "j3" }),
      ],
    });
    openLink();
    render(<App />);
    const up = titleBar(await windowOf("widgets-spec-1"));
    expect(within(up).getByText("on cf-linux")).toHaveAttribute("title", "Runs on the worker cf-linux");
    expect(up).not.toHaveTextContent("unreachable");
    const down = titleBar(await windowOf("widgets-spec-2"));
    expect(within(down).getByText("on mini")).toBeInTheDocument();
    expect(within(down).getByText("worker unreachable")).toHaveAttribute("title", expect.stringMatching(/mini can't be reached.*kept/));
    expect(down.querySelector("[data-status]")).toHaveTextContent("working");
    const here = titleBar(await windowOf("widgets-spec-3"));
    expect(here).not.toHaveTextContent(/ on |unreachable/);
  });

  it("starts tiled when this browser kept no arrangement", async () => {
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    // Two windows on a 1200 by 800 desktop: one above the other, the gaps 12 pixels.
    await waitFor(async () => expect(rectOf(await windowOf("widgets-spec-1"))).toEqual({ x: 12, y: 12, w: 1176, h: 382 }));
    expect(rectOf(await windowOf("widgets-spec-2"))).toEqual({ x: 12, y: 406, w: 1176, h: 382 });
    expect(kept("j1")).toMatchObject({ x: 12, y: 12, w: 1176, h: 382 });
  });

  it("restores the arrangement this browser kept", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 }, j2: { x: 600, y: 60, w: 520, h: 320, z: 2 } });
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await waitFor(async () => expect(rectOf(await windowOf("widgets-spec-1"))).toEqual({ x: 40, y: 50, w: 500, h: 300 }));
    expect(rectOf(await windowOf("widgets-spec-2"))).toEqual({ x: 600, y: 60, w: 520, h: 320 });
  });

  it("moves a window by its title bar and keeps where it was left", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 } });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(win).x).toBe(40));
    drag(titleBar(win), [100, 60], [200, 160]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 140, y: 150, w: 500, h: 300 }));
    expect(kept("j1")).toMatchObject({ x: 140, y: 150, w: 500, h: 300 });
  });

  it("resizes a window by its edges", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 } });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(win).x).toBe(40));
    drag(win.querySelector('[data-edge="se"]') as HTMLElement, [540, 350], [600, 390]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 40, y: 50, w: 560, h: 340 }));
    drag(win.querySelector('[data-edge="w"]') as HTMLElement, [40, 200], [20, 200]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 20, y: 50, w: 580, h: 340 }));
  });

  it("snaps a window dragged to a side to that half, and to the top to the whole desktop", async () => {
    keep({ j1: { x: 300, y: 200, w: 500, h: 300 } });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(win).x).toBe(300));
    drag(titleBar(win), [400, 210], [5, 400]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 0, y: 0, w: 600, h: 800 }));
    drag(titleBar(win), [300, 10], [1195, 400]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 600, y: 0, w: 600, h: 800 }));
    drag(titleBar(win), [900, 10], [700, 3]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 0, y: 0, w: 1200, h: 800 }));
  });

  it("maximizes a window and restores it", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 } });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(win).x).toBe(40));
    fireEvent.click(within(win).getByRole("button", { name: "Maximize widgets-spec-1" }));
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 0, y: 0, w: 1200, h: 800 }));
    expect(kept("j1")).toMatchObject({ max: true });
    fireEvent.click(within(win).getByRole("button", { name: "Restore widgets-spec-1" }));
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 40, y: 50, w: 500, h: 300 }));
  });

  it("gives a window's terminal the keyboard after Maximize, Restore, Full window and Exit full window", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 }, j2: { x: 600, y: 60, w: 520, h: 320, z: 2 } });
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await windowOf("widgets-spec-2");
    const term = termOf(win);
    // Each button is pressed as a pointer would: it takes the keyboard first, then the click hands it on.
    const press = async (name: string) => {
      const button = within(win).getByRole("button", { name });
      const before = term.focused;
      button.focus();
      fireEvent.click(button);
      await waitFor(() => expect(term.focused).toBe(before + 1));
      expect(document.activeElement).toBe(term.helper);
    };
    await press("Maximize widgets-spec-1");
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 0, y: 0, w: 1200, h: 800 }));
    await press("Restore widgets-spec-1");
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 40, y: 50, w: 500, h: 300 }));
    await press("widgets-spec-1 full window");
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    await press("Exit full window, back to the desktop");
    await waitFor(() => expect(win).not.toHaveAttribute("data-full", "true"));
    // The other window's terminal never took the keyboard.
    expect(termOf(await windowOf("widgets-spec-2")).focused).toBe(0);
  });

  it("gives a window's terminal the keyboard when its title is double-clicked to maximize and restore", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 } });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    const term = termOf(win);
    fireEvent.click(titleBar(win));
    fireEvent.doubleClick(titleBar(win));
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 0, y: 0, w: 1200, h: 800 }));
    await waitFor(() => expect(document.activeElement).toBe(term.helper));
    fireEvent.click(titleBar(win));
    fireEvent.doubleClick(titleBar(win));
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 40, y: 50, w: 500, h: 300 }));
    expect(document.activeElement).toBe(term.helper);
  });

  it("maximizes and restores a window whose terminal couldn't connect, with nothing to give the keyboard to", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 } });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    const s = sockets.find((x) => x.job === "j1")!.socket;
    act(() => s.onclose?.({ code: 4001, reason: "couldn't open that window" }));
    await within(win).findByRole("status");
    fireEvent.click(within(win).getByRole("button", { name: "Maximize widgets-spec-1" }));
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 0, y: 0, w: 1200, h: 800 }));
    fireEvent.click(within(win).getByRole("button", { name: "Restore widgets-spec-1" }));
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 40, y: 50, w: 500, h: 300 }));
    expect(screen.getByRole("article", { name: "widgets-spec-1" })).toBe(win);
  });

  it("tiles and cascades every window", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 }, j2: { x: 600, y: 60, w: 520, h: 320, z: 2 } });
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(a).x).toBe(40));
    fireEvent.click(screen.getByRole("button", { name: "Cascade the windows" }));
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 720, h: 520 }));
    expect(rectOf(b)).toEqual({ x: 44, y: 44, w: 720, h: 520 });
    fireEvent.click(screen.getByRole("button", { name: "Tile the windows" }));
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 1176, h: 382 }));
    expect(rectOf(b)).toEqual({ x: 12, y: 406, w: 1176, h: 382 });
  });

  it("takes a window full window at its own address, and back", async () => {
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-2");
    fireEvent.click(within(win).getByRole("button", { name: "widgets-spec-2 full window" }));
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    expect(window.location.hash).toBe("#/job/j2");
    expect(await windowOf("widgets-spec-1")).not.toHaveAttribute("data-full", "true");
    fireEvent.click(within(win).getByRole("button", { name: "Exit full window, back to the desktop" }));
    await waitFor(() => expect(win).not.toHaveAttribute("data-full", "true"));
    expect(window.location.hash).toBe("#/");
  });

  it("keeps the taskbar in full window: another window's button takes full window there, its own leaves", async () => {
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await windowOf("widgets-spec-1");
    const b = await windowOf("widgets-spec-2");
    fireEvent.click(within(b).getByRole("button", { name: "widgets-spec-2 full window" }));
    await waitFor(() => expect(b).toHaveAttribute("data-full", "true"));
    const taskbar = screen.getByRole("toolbar", { name: "Windows" });
    // the taskbar is in the desktop, beside the full window, not inside it
    expect(b).not.toContainElement(taskbar);
    expect(within(taskbar).getByRole("button", { name: /^widgets-spec-2/ })).toHaveAttribute("aria-current", "true");

    fireEvent.click(within(taskbar).getByRole("button", { name: /^widgets-spec-1/ }));
    await waitFor(async () => expect(await windowOf("widgets-spec-1")).toHaveAttribute("data-full", "true"));
    expect(window.location.hash).toBe("#/job/j1");
    expect(screen.queryByRole("article", { name: "widgets-spec-2" })).not.toBeInTheDocument();
    expect(kept("j2")).toMatchObject({ min: true });
    expect(within(taskbar).getByRole("button", { name: /^widgets-spec-2.*minimized/ })).toBeInTheDocument();

    fireEvent.click(within(taskbar).getByRole("button", { name: /^widgets-spec-1/ }));
    await waitFor(() => expect(window.location.hash).toBe("#/"));
    expect(screen.queryByRole("article", { name: "widgets-spec-1" })).not.toBeInTheDocument();
    expect(kept("j1")).toMatchObject({ min: true });
    expect(screen.queryByRole("article", { name: "widgets-spec-2" })).not.toBeInTheDocument();
    expect(screen.getByRole("toolbar", { name: "Windows" })).toBeInTheDocument();
  });

  it("opens full window from the address", async () => {
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    const first = render(<App />);
    await windowOf("widgets-spec-1");
    first.unmount();
    window.history.replaceState(null, "", "/#/job/j1");
    render(<App />);
    await waitFor(async () => expect(await windowOf("widgets-spec-1")).toHaveAttribute("data-full", "true"));
  });

  it("stops a job from its title bar", async () => {
    const api = installFakeApi({ repos: [repoOf("acme/widgets", { queue: [] })], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    fireEvent.click(within(win).getByRole("button", { name: "Stop widgets-spec-1" }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-1" })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/stop", token: FAKE_TOKEN, body: { id: "j1" } });
  });

  it("merges from the title bar when the job waits for the click", async () => {
    const awaiting = job({ id: "j1", status: "awaiting-merge", canMerge: true, waitsOnYou: true });
    const api = installFakeApi({ repos: [], jobs: [awaiting, two] });
    openLink();
    render(<App />);
    expect(within(await windowOf("widgets-spec-2")).queryByRole("button", { name: /Merge/ })).not.toBeInTheDocument();
    const win = await windowOf("widgets-spec-1");
    fireEvent.click(within(win).getByRole("button", { name: "Merge widgets-spec-1" }));
    await waitFor(() => expect(titleBar(win).querySelector("[data-status]")).toHaveTextContent("merging"));
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/merge", token: FAKE_TOKEN, body: { id: "j1" } });
    expect(within(win).queryByRole("button", { name: /Merge/ })).not.toBeInTheDocument();
  });

  it("places a new job's window without taking the keyboard", async () => {
    const api = installFakeApi({
      repos: [repoOf("acme/widgets", { queue: [{ kind: "spec", number: 7, title: "Spec: next" }] })],
      jobs: [one],
    });
    openLink();
    render(<App />);
    await windowOf("widgets-spec-1");
    expect(terms[0]!.focused).toBe(0);
    const typing = terms[0]!.helper!;
    typing.focus();
    fireEvent.click(screen.getByRole("button", { name: "Start #7" }));
    const fresh = await windowOf("widgets-spec-7");
    expect(api.state.jobs).toHaveLength(2);
    expect(terms).toHaveLength(2);
    expect(terms[1]!.focused).toBe(0);
    expect(fresh).not.toContainElement(document.activeElement as HTMLElement);
    // The first keeps its place: a new window is placed among the others, not tiled with them.
    expect(rectOf(await windowOf("widgets-spec-1"))).toEqual({ x: 12, y: 12, w: 1176, h: 776 });
    expect(rectOf(fresh)).toEqual({ x: 12, y: 12, w: 600, h: 460 });
  });

  it("closes a window once its session has ended", async () => {
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await windowOf("widgets-spec-1");
    const s = sockets.find((x) => x.job === "j1")!.socket;
    act(() => s.onclose?.({ code: 4000 }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-1" })).not.toBeInTheDocument());
    expect(await windowOf("widgets-spec-2")).toBeInTheDocument();
    // The job is still listed.
    expect(await jobRow("widgets-spec-1")).toBeInTheDocument();
  });

  it("keeps a window, and says why, when its terminal couldn't be set up", async () => {
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    const s = sockets.find((x) => x.job === "j1")!.socket;
    act(() => s.onclose?.({ code: 4001, reason: "couldn't open that window" }));
    expect(await within(win).findByRole("status")).toHaveTextContent(
      "The terminal couldn't connect (couldn't open that window): reload the page to connect again.",
    );
    expect(screen.getByRole("article", { name: "widgets-spec-1" })).toBe(win);
  });

  it("brings a job's window forward, with the keyboard, from Needs you and the Jobs list", async () => {
    installFakeApi({
      repos: [],
      jobs: [one, two],
      needsYou: [{ job: "j2", name: "widgets-spec-2", repo: "acme/widgets", why: "Claude needs your permission" }],
    });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(Number(b.style.zIndex)).toBeGreaterThan(Number(a.style.zIndex)));
    const rows = (await jobRows());
    fireEvent.click(within(rows[0]!).getByRole("button", { name: "Show window" }));
    await waitFor(() => expect(Number(a.style.zIndex)).toBeGreaterThan(Number(b.style.zIndex)));
    expect(a).toContainElement(document.activeElement as HTMLElement);
    fireEvent.click(within(screen.getByRole("region", { name: "Needs you" })).getByRole("button", { name: "Show window widgets-spec-2" }));
    await waitFor(() => expect(Number(b.style.zIndex)).toBeGreaterThan(Number(a.style.zIndex)));
    expect(b).toContainElement(document.activeElement as HTMLElement);
  });
});

describe("auto tile", () => {
  const top = { x: 12, y: 12, w: 1176, h: 382 };
  const bottom = { x: 12, y: 406, w: 1176, h: 382 };
  const whole = { x: 12, y: 12, w: 1176, h: 776 };
  const autoTile = () => screen.getByRole("checkbox", { name: "Auto tile" });
  const taskbar = () => screen.getByRole("toolbar", { name: "Windows" });

  it("tiles the windows when checked, moves nothing when unchecked, and is kept for the next visit", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 }, j2: { x: 600, y: 60, w: 520, h: 320, z: 2 } });
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    const first = render(<App />);
    const a = await windowOf("widgets-spec-1");
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(a).x).toBe(40));
    const box = within(screen.getByRole("toolbar", { name: "Arrange" })).getByRole("checkbox", { name: "Auto tile" });
    expect(box).not.toBeChecked();
    fireEvent.click(box);
    await waitFor(() => expect(rectOf(a)).toEqual(top));
    expect(rectOf(b)).toEqual(bottom);
    expect(autoTile()).toBeChecked();
    first.unmount();

    render(<App />);
    await waitFor(() => expect(autoTile()).toBeChecked());
    fireEvent.click(autoTile());
    await waitFor(() => expect(autoTile()).not.toBeChecked());
    expect(rectOf(await windowOf("widgets-spec-1"))).toEqual(top);
    expect(JSON.parse(window.localStorage.getItem(LAYOUT_KEY) ?? "{}").autoTile).toBeFalsy();
  });

  it("tiles a new window in with the rest", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 } });
    keepAutoTile();
    installFakeApi({ repos: [repoOf("acme/widgets", { queue: [{ kind: "spec", number: 7, title: "Spec: next" }] })], jobs: [one] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(a).x).toBe(40));
    fireEvent.click(screen.getByRole("button", { name: "Start #7" }));
    const fresh = await windowOf("widgets-spec-7");
    await waitFor(() => expect(rectOf(a)).toEqual(top));
    expect(rectOf(fresh)).toEqual(bottom);
  });

  it("tiles the rest again when a window goes", async () => {
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(b)).toEqual(bottom));
    act(() => sockets.find((x) => x.job === "j1")!.socket.onclose?.({ code: 4000 }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-1" })).not.toBeInTheDocument());
    await waitFor(() => expect(rectOf(b)).toEqual(whole));
  });

  it("tiles the others when one is minimized, and all again when it comes back from the taskbar", async () => {
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(a)).toEqual(top));
    fireEvent.click(within(await windowOf("widgets-spec-2")).getByRole("button", { name: "Minimize widgets-spec-2" }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-2" })).not.toBeInTheDocument());
    await waitFor(() => expect(rectOf(a)).toEqual(whole));
    fireEvent.click(within(taskbar()).getByRole("button", { name: /^widgets-spec-2/ }));
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(a)).toEqual(top));
    expect(rectOf(b)).toEqual(bottom);
  });

  it("keeps a window where it was dragged, still checked, until the next window opens or closes", async () => {
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(a)).toEqual(top));
    drag(titleBar(a), [100, 20], [200, 120]);
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 112, y: 112, w: 1176, h: 382 }));
    expect(autoTile()).toBeChecked();
    fireEvent.click(within(await windowOf("widgets-spec-2")).getByRole("button", { name: "Minimize widgets-spec-2" }));
    await waitFor(() => expect(rectOf(a)).toEqual(whole));
  });

  it("moves nothing else when a window is minimized while it's unchecked", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300 }, j2: { x: 600, y: 60, w: 520, h: 320, z: 2 } });
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(a).x).toBe(40));
    fireEvent.click(within(await windowOf("widgets-spec-2")).getByRole("button", { name: "Minimize widgets-spec-2" }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-2" })).not.toBeInTheDocument());
    expect(rectOf(a)).toEqual({ x: 40, y: 50, w: 500, h: 300 });
  });
});

describe("the taskbar", () => {
  function taskbar() {
    return screen.getByRole("toolbar", { name: "Windows" });
  }

  it("has a button per window, and minimizing closes the terminal's connection until it is shown again", async () => {
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await waitFor(() => expect(within(taskbar()).getAllByRole("button")).toHaveLength(2));
    const first = sockets.find((s) => s.job === "j1")!.socket;
    fireEvent.click(within(win).getByRole("button", { name: "Minimize widgets-spec-1" }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-1" })).not.toBeInTheDocument());
    expect(first.closed).toBe(true);
    expect(kept("j1")).toMatchObject({ min: true });
    expect(within(taskbar()).getByRole("button", { name: /^widgets-spec-1.*minimized/ })).toBeInTheDocument();

    fireEvent.click(within(taskbar()).getByRole("button", { name: /^widgets-spec-1/ }));
    const back = await windowOf("widgets-spec-1");
    const again = sockets.filter((s) => s.job === "j1");
    expect(again).toHaveLength(2);
    expect(again[1]!.socket.closed).toBe(false);
    expect(back).toContainElement(document.activeElement as HTMLElement);
    expect(kept("j1").min).toBeFalsy();
  });

  it("minimizes the window in front when its button is clicked, and brings a covered one forward", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300, z: 1 }, j2: { x: 60, y: 70, w: 500, h: 300, z: 2 } });
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(Number(b.style.zIndex)).toBeGreaterThan(Number(a.style.zIndex)));
    fireEvent.click(within(taskbar()).getByRole("button", { name: /^widgets-spec-1/ }));
    await waitFor(() => expect(Number(a.style.zIndex)).toBeGreaterThan(Number(b.style.zIndex)));
    fireEvent.click(within(taskbar()).getByRole("button", { name: /^widgets-spec-1/ }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-1" })).not.toBeInTheDocument());
  });

  it("brings a minimized window back from Needs you, in front, with the keyboard", async () => {
    keep({ j1: { x: 40, y: 50, w: 500, h: 300, z: 3 }, j2: { x: 60, y: 70, w: 500, h: 300, z: 2, min: true } as never });
    installFakeApi({
      repos: [],
      jobs: [one, two],
      needsYou: [{ job: "j2", name: "widgets-spec-2", repo: "acme/widgets", why: "Claude needs your permission" }],
    });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    expect(screen.queryByRole("article", { name: "widgets-spec-2" })).not.toBeInTheDocument();
    fireEvent.click(within(screen.getByRole("region", { name: "Needs you" })).getByRole("button", { name: "Show window widgets-spec-2" }));
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(Number(b.style.zIndex)).toBeGreaterThan(Number(a.style.zIndex)));
    expect(b).toContainElement(document.activeElement as HTMLElement);
  });

  it("drops a request for the keyboard for a window that isn't on the desktop", async () => {
    const api = installFakeApi({
      repos: [repoOf("acme/widgets", { queue: [] })],
      jobs: [one, { ...two, live: false }],
      needsYou: [{ job: "j2", name: "widgets-spec-2", repo: "acme/widgets", why: "Claude needs your permission" }],
    });
    openLink();
    render(<App />);
    await windowOf("widgets-spec-1");
    fireEvent.click(within(screen.getByRole("region", { name: "Needs you" })).getByRole("button", { name: "Show window widgets-spec-2" }));
    expect(screen.queryByRole("article", { name: "widgets-spec-2" })).not.toBeInTheDocument();
    // Its window turning up later doesn't take the keyboard for that old request.
    api.state = { ...api.state, jobs: [one, two] };
    fireEvent.click(screen.getByRole("checkbox", { name: "Auto" }));
    const b = await windowOf("widgets-spec-2");
    expect(terms.at(-1)!.focused).toBe(0);
    expect(b).not.toContainElement(document.activeElement as HTMLElement);
  });

  it("flashes a window and its button, with a badge, when its job starts waiting on you", async () => {
    const api = installFakeApi({ repos: [repoOf("acme/widgets", { queue: [] })], jobs: [one, job({ id: "j2" })] });
    openLink();
    render(<App />);
    const b = await windowOf("widgets-spec-2");
    expect(b).not.toHaveAttribute("data-flash");
    expect(b.querySelector("[data-badge]")).toBeNull();
    api.state = {
      ...api.state,
      jobs: [one, two],
      needsYou: [{ job: "j2", name: "widgets-spec-2", repo: "acme/widgets", why: "Claude needs your permission" }],
    };
    // Any action reads the state again; Auto is one that needs no job.
    fireEvent.click(screen.getByRole("checkbox", { name: "Auto" }));
    await waitFor(() => expect(b).toHaveAttribute("data-flash"));
    expect(b.querySelector("[data-badge]")).not.toBeNull();
    const button = within(taskbar()).getByRole("button", { name: "widgets-spec-2, needs you" });
    expect(button).toHaveAttribute("data-flash");
    expect(button.querySelector("[data-badge]")).not.toBeNull();
    expect(within(taskbar()).getByRole("button", { name: "widgets-spec-1" })).not.toHaveAttribute("data-flash");
    // The flash goes; the badge stays while it waits.
    await waitFor(() => expect(b).not.toHaveAttribute("data-flash"), { timeout: 4000 });
    expect(b.querySelector("[data-badge]")).not.toBeNull();
  });

  it("lists a tmux window Code Factory doesn't own, opens it on click, and never stops or moves it", async () => {
    const api = installFakeApi({ repos: [], jobs: [one], unknownWindows: [{ id: "@7", name: "by-hand", dead: false }] });
    openLink();
    render(<App />);
    await windowOf("widgets-spec-1");
    expect(screen.queryByRole("article", { name: "by-hand" })).not.toBeInTheDocument();
    fireEvent.click(within(taskbar()).getByRole("button", { name: "by-hand, not open" }));
    const win = await windowOf("by-hand");
    expect(within(win).getByRole("region", { name: "Terminal: by-hand" })).toBeInTheDocument();
    const s = sockets.find((x) => x.window === "@7")!;
    expect(s).toBeDefined();
    expect(win).toContainElement(document.activeElement as HTMLElement);
    // A tmux window code-factory doesn't own has no Stop or Merge: only its X, which closes the view.
    expect(within(win).queryByRole("button", { name: /Stop|Merge/ })).not.toBeInTheDocument();
    fireEvent.click(within(win).getByRole("button", { name: "Close by-hand" }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "by-hand" })).not.toBeInTheDocument());
    expect(s.socket.closed).toBe(true);
    expect(within(taskbar()).getByRole("button", { name: "by-hand, not open" })).toBeInTheDocument();
    expect(api.calls.filter((c) => c.method !== "GET")).toEqual([]);
  });

  it("opens a worker's tmux window on its worker, apart from the Mac's window with the same id", async () => {
    installFakeApi({
      repos: [],
      jobs: [],
      unknownWindows: [
        { id: "@7", name: "by-hand", dead: false },
        { id: "@7", name: "by-hand-there", dead: false, worker: "cf-box" },
      ],
    });
    openLink();
    render(<App />);
    fireEvent.click(await within(await screen.findByRole("toolbar", { name: "Windows" })).findByRole("button", { name: "by-hand-there on cf-box, not open" }));
    await windowOf("by-hand-there");
    expect(sockets.filter((x) => x.window === "@7").map((x) => x.worker)).toEqual(["cf-box"]);
    expect(within(taskbar()).getByRole("button", { name: "by-hand, not open" })).toBeInTheDocument();
  });

  // button is a window's taskbar button, by its whole accessible name; its tag, the worker shown after the name.
  const button = (name: string) => within(taskbar()).findByRole("button", { name });
  const tag = (el: HTMLElement) => el.querySelector(".task-worker");

  it("tags a job's button with its worker, open, minimized and in full window, and no job on the Mac", async () => {
    installFakeApi({ repos: [], jobs: [job({ id: "j1", worker: "cf-linux" }), two] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    const open = await button("widgets-spec-1 on cf-linux");
    expect(open.querySelector(".task-label")).toHaveTextContent(/^widgets-spec-1$/);
    expect(tag(open)).toHaveTextContent(/^cf-linux$/);
    expect(open).toHaveAttribute("title", "widgets-spec-1 on cf-linux: show or minimize");
    const mac = await button("widgets-spec-2");
    expect(tag(mac)).toBeNull();
    expect(mac).toHaveAttribute("title", "widgets-spec-2: show or minimize");

    fireEvent.click(within(win).getByRole("button", { name: "Minimize widgets-spec-1" }));
    const minimized = await button("widgets-spec-1 on cf-linux, minimized");
    expect(tag(minimized)).toHaveTextContent("cf-linux");

    fireEvent.click(within(await windowOf("widgets-spec-2")).getByRole("button", { name: "widgets-spec-2 full window" }));
    fireEvent.click(minimized);
    await waitFor(async () => expect(await windowOf("widgets-spec-1")).toHaveAttribute("data-full", "true"));
    expect(tag(await button("widgets-spec-1 on cf-linux"))).toHaveTextContent("cf-linux");
  });

  it("says a job on a worker needs you after its name and worker", async () => {
    installFakeApi({
      repos: [],
      jobs: [job({ id: "j1", worker: "cf-linux", status: "needs-you", waitsOnYou: true })],
      needsYou: [{ job: "j1", name: "widgets-spec-1", repo: "acme/widgets", why: "asks a question" }],
    });
    openLink();
    render(<App />);
    await windowOf("widgets-spec-1");
    expect(tag(await button("widgets-spec-1 on cf-linux, needs you"))).toHaveTextContent("cf-linux");
  });

  it("tags an unowned tmux window's button with its worker, not open and open", async () => {
    installFakeApi({ repos: [], jobs: [], unknownWindows: [{ id: "@7", name: "by-hand", dead: false, worker: "cf-box" }] });
    openLink();
    render(<App />);
    await screen.findByRole("toolbar", { name: "Windows" });
    const closed = await button("by-hand on cf-box, not open");
    expect(tag(closed)).toHaveTextContent(/^cf-box$/);
    expect(closed).toHaveAttribute("title", "by-hand on cf-box: open (a tmux window Code Factory doesn't own)");
    fireEvent.click(closed);
    await windowOf("by-hand");
    expect(tag(await button("by-hand on cf-box"))).toHaveTextContent(/^cf-box$/);
  });

  it("keeps an opened tmux window open while tmux can't be read, and closes it once it's really gone", async () => {
    const api = installFakeApi({ repos: [], jobs: [], unknownWindows: [{ id: "@7", name: "by-hand", dead: false }] });
    openLink();
    render(<App />);
    fireEvent.click(await within(await screen.findByRole("toolbar", { name: "Windows" })).findByRole("button", { name: "by-hand, not open" }));
    await windowOf("by-hand");
    const s = sockets.find((x) => x.window === "@7")!.socket;
    // A read of the state that couldn't read tmux (unknownWindows null) isn't every window gone.
    api.state = { ...api.state, unknownWindows: null };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" }));
    await screen.findByRole("button", { name: "Resume starting" });
    expect(await windowOf("by-hand")).toBeInTheDocument();
    expect(s.closed).toBe(false);
    expect(within(await showView("Terminals")).getByRole("heading", { name: "Other windows" })).toBeInTheDocument();
    // Read again, it's still there; once tmux says it's gone, its window goes.
    api.state = { ...api.state, unknownWindows: [{ id: "@7", name: "by-hand", dead: false }] };
    fireEvent.click(screen.getByRole("button", { name: "Resume starting" }));
    await screen.findByRole("button", { name: "Pause all starting" });
    expect(await windowOf("by-hand")).toBeInTheDocument();
    api.state = { ...api.state, unknownWindows: [] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" }));
    await waitFor(() => expect(screen.queryByRole("article", { name: "by-hand" })).not.toBeInTheDocument());
    await waitFor(() => expect(JSON.parse(window.localStorage.getItem(LAYOUT_KEY) ?? "{}").opened).toEqual([]));
  });

  it("keeps an opened tmux window open across visits", async () => {
    installFakeApi({ repos: [], jobs: [], unknownWindows: [{ id: "@7", name: "by-hand", dead: false }] });
    openLink();
    const first = render(<App />);
    fireEvent.click(await within(await screen.findByRole("toolbar", { name: "Windows" })).findByRole("button", { name: "by-hand, not open" }));
    await windowOf("by-hand");
    first.unmount();
    render(<App />);
    expect(await windowOf("by-hand")).toBeInTheDocument();
  });
});

// fakeResizeObserver stands in for the browser's (jsdom has none): deskResized tells every observer its element
// changed size, as a browser does when the desk grows or shrinks.
function fakeResizeObserver() {
  const observers = new Set<() => void>();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      private cb: () => void;
      constructor(cb: () => void) {
        this.cb = () => cb();
      }
      observe() {
        observers.add(this.cb);
      }
      unobserve() {
        observers.delete(this.cb);
      }
      disconnect() {
        observers.delete(this.cb);
      }
    },
  );
  // also, when given, happens in the same render as the resize.
  return (width: number, height: number, also?: () => void) => {
    sizeTheDesk(width, height);
    act(() => {
      also?.();
      observers.forEach((f) => f());
    });
  };
}

// The desk takes the height the page leaves it: Needs you appearing or going away resizes it, with no window
// resize, and the windows snapped to it or maximized follow.
describe("the desktop, when the desk changes size", () => {
  it("keeps a window snapped to a side on that half, and a maximized one on the whole desk", async () => {
    const deskResized = fakeResizeObserver();
    keep({ j1: { x: 300, y: 200, w: 500, h: 300 }, j2: { x: 40, y: 50, w: 500, h: 300, z: 2 } });
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const left = await windowOf("widgets-spec-1");
    const big = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(left).x).toBe(300));
    drag(titleBar(left), [400, 210], [5, 400]);
    await waitFor(() => expect(rectOf(left)).toEqual({ x: 0, y: 0, w: 600, h: 800 }));
    fireEvent.click(within(big).getByRole("button", { name: "Maximize widgets-spec-2" }));
    await waitFor(() => expect(rectOf(big)).toEqual({ x: 0, y: 0, w: 1200, h: 800 }));

    deskResized(1000, 600);
    await waitFor(() => expect(rectOf(left)).toEqual({ x: 0, y: 0, w: 500, h: 600 }));
    expect(rectOf(big)).toEqual({ x: 0, y: 0, w: 1000, h: 600 });

    deskResized(1200, 800);
    await waitFor(() => expect(rectOf(left)).toEqual({ x: 0, y: 0, w: 600, h: 800 }));
    expect(rectOf(big)).toEqual({ x: 0, y: 0, w: 1200, h: 800 });
  });

  it("tiles the windows again, every one inside the desk, when Auto tile is on and the desk shrinks", async () => {
    const deskResized = fakeResizeObserver();
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(b)).toEqual({ x: 12, y: 406, w: 1176, h: 382 }));

    deskResized(1200, 600);
    await waitFor(() => expect(rectOf(b)).toEqual({ x: 606, y: 12, w: 582, h: 576 }));
    expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 582, h: 576 });
    for (const r of [rectOf(a), rectOf(b)]) {
      expect(r.x + r.w).toBeLessThanOrEqual(1200);
      expect(r.y + r.h).toBeLessThanOrEqual(600);
    }
  });

  it("keeps a window where it was dragged when the desk changes size, Auto tile on, until the windows on show change", async () => {
    const deskResized = fakeResizeObserver();
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 1176, h: 382 }));
    drag(titleBar(a), [100, 20], [200, 120]);
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 112, y: 112, w: 1176, h: 382 }));
    deskResized(1200, 700); // Needs you coming, as another window is selected
    expect(rectOf(a)).toEqual({ x: 112, y: 112, w: 1176, h: 382 });
    fireEvent.click(within(await windowOf("widgets-spec-2")).getByRole("button", { name: "Minimize widgets-spec-2" }));
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 1176, h: 676 }));
  });

  it("tiles a window moved by hand again when the browser window itself changes size, Auto tile on", async () => {
    const deskResized = fakeResizeObserver();
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 1176, h: 382 }));
    drag(titleBar(a), [100, 20], [200, 120]);
    await waitFor(() => expect(rectOf(a).x).toBe(112));
    deskResized(1185, 700); // Needs you coming, and with it the page's scrollbar
    expect(rectOf(a).x).toBe(112);
    fireEvent(window, new Event("resize"));
    deskResized(1185, 600);
    await waitFor(() => expect(rectOf(a).x).toBe(12));
  });

  it("tiles a window maximized by dragging it to the top back in when it's restored, Auto tile on", async () => {
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(b)).toEqual({ x: 12, y: 406, w: 1176, h: 382 }));
    drag(titleBar(b), [600, 420], [600, 2]);
    fireEvent.click(within(b).getByRole("button", { name: "Restore widgets-spec-2" }));
    await waitFor(() => expect(rectOf(b)).toEqual({ x: 12, y: 406, w: 1176, h: 382 }));
  });

  it("tiles a restored window in with the others, tiled without it meanwhile, Auto tile on", async () => {
    const deskResized = fakeResizeObserver();
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    const b = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(b)).toEqual({ x: 12, y: 406, w: 1176, h: 382 }));
    fireEvent.click(within(b).getByRole("button", { name: "Maximize widgets-spec-2" }));
    deskResized(1200, 780); // Needs you going
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 1176, h: 756 }));
    fireEvent.click(within(b).getByRole("button", { name: "Restore widgets-spec-2" }));
    await waitFor(() => expect(rectOf(a).h).toBeLessThan(400));
    expect(rectOf(b).y).toBeGreaterThanOrEqual(rectOf(a).y + rectOf(a).h);
  });

  it("still tiles again when the desk changes size after a press on a window's edge that resized nothing", async () => {
    const deskResized = fakeResizeObserver();
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 1176, h: 382 }));
    drag(a.querySelector<HTMLElement>('.win-rz[data-edge="s"]')!, [300, 394], [301, 394]);
    deskResized(1200, 600);
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 582, h: 576 }));
  });

  it("keeps a maximized window maximized when Auto tile tiles again, the windows on show changing too or not", async () => {
    const deskResized = fakeResizeObserver();
    keepAutoTile();
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    const a = await windowOf("widgets-spec-1");
    const big = await windowOf("widgets-spec-2");
    await waitFor(() => expect(rectOf(big)).toEqual({ x: 12, y: 406, w: 1176, h: 382 }));
    fireEvent.click(within(big).getByRole("button", { name: "Maximize widgets-spec-2" }));
    await waitFor(() => expect(rectOf(big)).toEqual({ x: 0, y: 0, w: 1200, h: 800 }));

    deskResized(1200, 600);
    await waitFor(() => expect(rectOf(a)).toEqual({ x: 12, y: 12, w: 1176, h: 576 }));
    expect(rectOf(big)).toEqual({ x: 0, y: 0, w: 1200, h: 600 });

    // A window minimized as the desk grows back, in one render: still maximized.
    deskResized(1200, 800, () =>
      fireEvent.click(within(a).getByRole("button", { name: "Minimize widgets-spec-1" })),
    );
    await waitFor(() => expect(screen.queryByRole("article", { name: "widgets-spec-1" })).not.toBeInTheDocument());
    expect(rectOf(big)).toEqual({ x: 0, y: 0, w: 1200, h: 800 });
    expect(kept("j2")).toMatchObject({ max: true });
  });

  it("loads a window snapped before sides were kept as a plain window where it was", async () => {
    window.localStorage.setItem(
      LAYOUT_KEY,
      JSON.stringify({
        wins: { j1: { x: 0, y: 0, w: 600, h: 800, z: 1, used: 1, restore: { x: 40, y: 50, w: 500, h: 300 } } },
        opened: [],
      }),
    );
    const deskResized = fakeResizeObserver();
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 0, y: 0, w: 600, h: 800 }));
    // not snapped: dragged, it keeps its size, rather than taking back one from before
    drag(titleBar(win), [300, 10], [400, 110]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 100, y: 100, w: 600, h: 800 }));
    expect(kept("j1").restore).toBeUndefined();
    deskResized(1000, 600);
    expect(rectOf(win).w).toBe(600);
  });

  it("lets a snapped window go once it's dragged off its side", async () => {
    const deskResized = fakeResizeObserver();
    keep({ j1: { x: 300, y: 200, w: 500, h: 300 } });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    const win = await windowOf("widgets-spec-1");
    await waitFor(() => expect(rectOf(win).x).toBe(300));
    drag(titleBar(win), [400, 210], [1195, 400]);
    await waitFor(() => expect(rectOf(win)).toEqual({ x: 600, y: 0, w: 600, h: 800 }));
    drag(titleBar(win), [900, 10], [700, 200]);
    await waitFor(() => expect(rectOf(win).w).toBe(500));
    const was = rectOf(win);
    deskResized(1000, 600);
    await waitFor(() => expect(rectOf(win)).toEqual(was));
  });
});
