import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Job } from "./api";
import { App } from "./App";
import { job } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets, terms } from "./test/fakeTerminal";
import { fakeResizeObserver } from "./test/resizeObserver";
import { screenWidth } from "./test/screen";

// Spotlight: the window in front big, the others in a column on its right, arranged again as windows come and go and
// as another comes to the front, until it's turned off.

const LAYOUT_KEY = "code-factory.desktop.v1";

type Rect = { x: number; y: number; w: number; h: number };
type Kept = Rect & { z?: number; max?: boolean; min?: boolean };

// Four jobs, whose keys' order isn't their names'.
const ant = job({ id: "j4", name: "ant" });
const bee = job({ id: "j3", name: "bee" });
const cat = job({ id: "j2", name: "cat" });
const dog = job({ id: "j1", name: "dog" });

// Places on a 1200 by 800 desk: the column takes the least width, 460, and the big window the rest.
const whole = { x: 12, y: 12, w: 1176, h: 776 };
const big = { x: 12, y: 12, w: 704, h: 776 };
const beside = { x: 728, y: 12, w: 460, h: 776 };
const upper = { x: 728, y: 12, w: 460, h: 382 };
const lower = { x: 728, y: 406, w: 460, h: 382 };
// Tile's, for two.
const top = { x: 12, y: 12, w: 1176, h: 382 };
const bottom = { x: 12, y: 406, w: 1176, h: 382 };

// Where three windows were left by hand, bee in front.
const scattered = {
  j4: { x: 40, y: 50, w: 500, h: 300 },
  j3: { x: 600, y: 60, w: 520, h: 320, z: 3 },
  j2: { x: 100, y: 400, w: 500, h: 300, z: 2 },
};
// Those three arranged by Spotlight, bee big.
const arranged = { j4: { ...upper, z: 1 }, j3: { ...big, z: 3 }, j2: { ...lower, z: 2 } };
const spotlit = { spotlight: true, column: ["j4", "j2"] };

// keep puts an arrangement in this browser's storage, as an earlier visit left it.
function keep(wins: Record<string, Kept>, more: object = {}) {
  const stored = Object.fromEntries(Object.entries(wins).map(([k, w]) => [k, { z: 1, used: 1, ...w }]));
  window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ wins: stored, opened: [], ...more }));
}
const kept = () => JSON.parse(window.localStorage.getItem(LAYOUT_KEY) ?? "{}");

function open(jobs: Job[]) {
  const api = installFakeApi({ repos: [], jobs });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  return { api, ...render(<App />) };
}
// refresh has the page read the state again, as its next poll would.
const refresh = () => fireEvent.click(screen.getByRole("button", { name: /^(Pause all starting|Resume starting)$/ }));

const windowOf = (name: string) => screen.findByRole("article", { name });
const rectOf = (el: HTMLElement): Rect => {
  const s = el.style;
  return { x: parseFloat(s.left), y: parseFloat(s.top), w: parseFloat(s.width), h: parseFloat(s.height) };
};
// places waits until each window named is at its place.
const places = (want: Record<string, Rect>) =>
  waitFor(() => {
    const now = Object.fromEntries(Object.keys(want).map((n) => [n, rectOf(screen.getByRole("article", { name: n }))]));
    expect(now).toEqual(want);
  });
const spotlight = () => within(screen.getByRole("toolbar", { name: "Arrange" })).getByRole("checkbox", { name: "Spotlight" });
const autoTile = () => screen.getByRole("checkbox", { name: "Auto tile" });
const task = (name: string) =>
  within(screen.getByRole("toolbar", { name: "Windows" })).getByRole("button", { name: new RegExp(`^${name}`) });
const press = (win: HTMLElement, name: string) => fireEvent.click(within(win).getByRole("button", { name }));
const titleBar = (win: HTMLElement) => win.querySelector("header") as HTMLElement;
const end = (id: string) => act(() => sockets.find((s) => s.job === id && !s.socket.closed)!.socket.onclose?.({ code: 4000 }));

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

describe("turning Spotlight on and off", () => {
  it("makes the window in front big, the others a column on its right, A to Z", async () => {
    keep(scattered);
    open([cat, bee, ant]);
    await places({ ant: { x: 40, y: 50, w: 500, h: 300 } });
    expect(spotlight()).not.toBeChecked();
    fireEvent.click(spotlight());
    await places({ bee: big, ant: upper, cat: lower });
    expect(spotlight()).toBeChecked();
  });

  it("arranges a maximized window too when turned on", async () => {
    keep({ ...scattered, j3: { ...scattered.j3, max: true } });
    open([ant, bee, cat]);
    await places({ bee: { x: 0, y: 0, w: 1200, h: 800 } });
    fireEvent.click(spotlight());
    await places({ bee: big, ant: upper, cat: lower });
  });

  it("fills the desktop with one window alone", async () => {
    keep({ j4: scattered.j4 });
    open([ant]);
    await windowOf("ant");
    fireEvent.click(spotlight());
    await places({ ant: whole });
  });

  it("tiles once when turned off by its toggle", async () => {
    keep({ j4: beside, j3: { ...big, z: 2 } }, { spotlight: true, column: ["j4"] });
    open([ant, bee]);
    await places({ bee: big });
    fireEvent.click(spotlight());
    await places({ ant: top, bee: bottom });
    expect(spotlight()).not.toBeChecked();
    fireEvent.click(task("ant")); // to the front: nothing is arranged again
    await waitFor(() => expect(task("ant")).toHaveAttribute("aria-current", "true"));
    await places({ ant: top, bee: bottom });
  });

  it("turns Auto tile off, and Auto tile turns it off", async () => {
    keep({ j4: top, j3: { ...bottom, z: 2 } }, { autoTile: true });
    open([ant, bee]);
    await places({ ant: top });
    fireEvent.click(spotlight());
    await places({ bee: big, ant: beside });
    expect(autoTile()).not.toBeChecked();
    fireEvent.click(autoTile());
    await places({ ant: top, bee: bottom });
    expect(autoTile()).toBeChecked();
    expect(spotlight()).not.toBeChecked();
  });

  it.each(["Tile the windows", "Cascade the windows"])("is turned off by %s", async (name) => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    fireEvent.click(screen.getByRole("button", { name }));
    await waitFor(() => expect(spotlight()).not.toBeChecked());
    expect(rectOf(await windowOf("bee"))).not.toEqual(big);
    const before = rectOf(await windowOf("ant"));
    press(await windowOf("cat"), "Minimize cat");
    await waitFor(() => expect(screen.queryByRole("article", { name: "cat" })).not.toBeInTheDocument());
    expect(rectOf(await windowOf("ant"))).toEqual(before);
  });
});

describe("Spotlight as windows come and go", () => {
  it("arranges them again when one opens, is minimized, comes back or closes", async () => {
    keep(arranged, spotlit);
    const { api } = open([ant, bee, cat]);
    await places({ bee: big, ant: upper, cat: lower });
    // Four: three in the column is more than it holds at the least height, 270, so they overlap.
    api.state = { ...api.state, jobs: [ant, bee, cat, dog] };
    refresh();
    await windowOf("dog");
    const column = [12, 265, 518].map((y) => ({ x: 728, y, w: 460, h: 270 }));
    await places({ dog: big, ant: column[0]!, bee: column[2]!, cat: column[1]! });

    press(await windowOf("dog"), "Minimize dog"); // bee, used last of the rest, is in front again
    await places({ bee: big, ant: upper, cat: lower });
    fireEvent.click(task("dog"));
    await places({ dog: big });
    end("j1");
    await places({ bee: big, ant: upper, cat: lower });
  });

  it("makes a window that comes to the front big, in place of the one before it, reconnecting no terminal", async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    await waitFor(() => expect(sockets).toHaveLength(3));
    fireEvent.click(task("ant"));
    await places({ ant: big, bee: upper, cat: lower });
    fireEvent.click(task("cat"));
    await places({ cat: big, bee: upper, ant: lower });
    expect(sockets).toHaveLength(3);
    expect(sockets.some((s) => s.socket.closed)).toBe(false);
    expect(terms.filter((t) => !t.disposed)).toHaveLength(3);
  });

  it("moves and resizes nothing when a window starts to need you", async () => {
    keep(arranged, spotlit);
    const { api } = open([ant, bee, cat]);
    await places({ bee: big, ant: upper, cat: lower });
    api.state = {
      ...api.state,
      jobs: [{ ...ant, status: "needs-you", waitsOnYou: true }, bee, cat],
      needsYou: [{ job: "j4", name: "ant", repo: "acme/widgets", why: "asks a question" }],
    };
    refresh();
    await waitFor(() => expect(task("ant")).toHaveAccessibleName(/needs you/));
    await places({ bee: big, ant: upper, cat: lower });
  });
});

describe("a window placed by hand in Spotlight", () => {
  it("stays there, a banner coming or not, until the windows are next arranged", async () => {
    const deskResized = fakeResizeObserver();
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    drag(titleBar(await windowOf("bee")), [100, 20], [200, 120]);
    const dragged = { x: 112, y: 112, w: 704, h: 776 };
    await places({ bee: dragged, ant: upper });
    deskResized(1200, 760); // a banner coming
    await places({ bee: { ...dragged, h: 760 }, ant: upper });
    press(await windowOf("cat"), "Minimize cat");
    await waitFor(() => expect(rectOf(screen.getByRole("article", { name: "ant" })).h).toBe(736));
  });

  it("stays there when it was a small one, dragged or resized", async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ ant: upper });
    const small = await windowOf("ant");
    drag(titleBar(small), [900, 20], [700, 120]);
    await places({ ant: { ...upper, x: 528, y: 112 } });
    const other = await windowOf("cat");
    drag(other.querySelector<HTMLElement>('.win-rz[data-edge="w"]')!, [728, 500], [628, 500]);
    await places({ cat: { ...lower, x: 628, w: 560 } });
  });

  it("stays snapped to a side until then", async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    drag(titleBar(await windowOf("bee")), [400, 20], [5, 400]);
    await places({ bee: { x: 0, y: 0, w: 600, h: 800 }, ant: upper });
    press(await windowOf("cat"), "Minimize cat");
    await places({ bee: big, ant: beside });
  });
});

describe("maximized and full window in Spotlight", () => {
  it("keeps a maximized window maximized as the others are arranged, and restores it to its place", async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    press(await windowOf("bee"), "Maximize bee");
    await places({ bee: { x: 0, y: 0, w: 1200, h: 800 } });
    end("j2");
    await places({ ant: beside, bee: { x: 0, y: 0, w: 1200, h: 800 } });
    press(await windowOf("bee"), "Restore bee");
    await places({ bee: big, ant: beside });
  });

  it("restores a window maximized by dragging it to the top to its place, and moves no other", async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    drag(titleBar(await windowOf("bee")), [400, 20], [600, 2]);
    await places({ bee: { x: 0, y: 0, w: 1200, h: 800 } });
    press(await windowOf("bee"), "Restore bee");
    await places({ bee: big, ant: upper, cat: lower });
  });

  it("takes a window full window and back to its place", async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    const win = await windowOf("bee");
    press(win, "bee full window");
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    press(win, "Exit full window, back to the desktop");
    await waitFor(() => expect(win).not.toHaveAttribute("data-full"));
    await places({ bee: big, ant: upper, cat: lower });
    expect(sockets).toHaveLength(3);
  });
});

describe("Spotlight as the desktop changes size", () => {
  it("fits the windows to it, the browser window resized or not", async () => {
    const deskResized = fakeResizeObserver();
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    deskResized(1440, 800); // the side panel hidden
    await places({
      bee: { x: 12, y: 12, w: 936, h: 776 },
      ant: { x: 960, y: 12, w: 468, h: 382 },
      cat: { x: 960, y: 406, w: 468, h: 382 },
    });
    drag(titleBar(await windowOf("bee")), [100, 20], [200, 120]);
    await waitFor(async () => expect(rectOf(await windowOf("bee")).x).toBe(112));
    fireEvent(window, new Event("resize"));
    deskResized(1440, 700);
    await places({ bee: { x: 12, y: 12, w: 936, h: 676 } });
  });

  it("has no column on a narrow one: the big window takes it, in front of the others", async () => {
    const deskResized = fakeResizeObserver();
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    deskResized(950, 800);
    const all = { x: 12, y: 12, w: 926, h: 776 };
    await places({ bee: all });
    const z = async (name: string) => Number((await windowOf(name)).style.zIndex);
    expect(await z("bee")).toBeGreaterThan(Math.max(await z("ant"), await z("cat")));
    fireEvent.click(task("cat"));
    await places({ cat: all });
    expect(await z("cat")).toBeGreaterThan(Math.max(await z("ant"), await z("bee")));
    deskResized(1200, 800);
    await places({ cat: big, ant: upper, bee: lower });
  });
});

describe("Spotlight kept by this browser", () => {
  it("is still on after a reload, the column in its order, and the reload moves nothing", async () => {
    keep(arranged, spotlit);
    const first = open([ant, bee, cat]);
    await places({ bee: big });
    fireEvent.click(task("ant"));
    await places({ ant: big, bee: upper, cat: lower });
    fireEvent.click(task("cat"));
    await places({ cat: big, bee: upper, ant: lower });
    drag(titleBar(await windowOf("cat")), [100, 20], [200, 120]);
    await waitFor(async () => expect(rectOf(await windowOf("cat")).x).toBe(112));
    const left = kept();
    first.unmount();

    open([ant, bee, cat]);
    await places({ cat: { x: 112, y: 112, w: 704, h: 776 }, bee: upper, ant: lower });
    expect(spotlight()).toBeChecked();
    expect(kept()).toEqual(left);
    end("j2");
    await waitFor(() => expect(screen.queryByRole("article", { name: "cat" })).not.toBeInTheDocument());
    await places({ ant: big, bee: beside });
  });

  it("is off in an arrangement kept before it, and the only one on when both were kept", async () => {
    keep(scattered);
    const first = open([ant, bee, cat]);
    await windowOf("ant");
    expect(spotlight()).not.toBeChecked();
    first.unmount();
    keep(scattered, { spotlight: true, autoTile: true });
    open([ant, bee, cat]);
    await windowOf("ant");
    expect(spotlight()).toBeChecked();
    expect(autoTile()).not.toBeChecked();
  });

  it("moves nothing while the screen is a phone's, nor when it's wide again", async () => {
    const resize = screenWidth(1400);
    keep(scattered, { spotlight: true });
    const { api } = open([ant, bee, cat]);
    await places({ bee: { x: 600, y: 60, w: 520, h: 320 } });
    resize(390);
    fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    expect(screen.queryByRole("checkbox", { name: "Spotlight" })).not.toBeInTheDocument();
    api.state = { ...api.state, jobs: [bee, cat] }; // ant's ends meanwhile
    refresh();
    await waitFor(() => expect(within(screen.getByRole("list", { name: "Windows" })).getAllByRole("button")).toHaveLength(2));
    expect(kept().wins.j3).toMatchObject({ x: 600, y: 60, w: 520, h: 320 });
    resize(1400);
    await places({ bee: { x: 600, y: 60, w: 520, h: 320 }, cat: { x: 100, y: 400, w: 500, h: 300 } });
    expect(spotlight()).toBeChecked();
  });
});
