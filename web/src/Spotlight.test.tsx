import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Job, RepoState } from "./api";
import { App } from "./App";
import { job, repo, terminal } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets, terms } from "./test/fakeTerminal";
import { fakeResizeObserver } from "./test/resizeObserver";
import { screenWidth } from "./test/screen";
import { needsYouList, repoCard } from "./test/views";

// Spotlight: the window in front big, the others in a column on its right, arranged again as windows come and go and
// as another comes to the front, until it's turned off.

const LAYOUT_KEY = "code-factory.desktop.v1";

type Rect = { x: number; y: number; w: number; h: number };
type Kept = Rect & { bySpotlight?: boolean; z?: number; used?: number; max?: boolean; min?: boolean };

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

function open(jobs: Job[], repos: RepoState[] = []) {
  const api = installFakeApi({ repos, jobs });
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
// showing waits until the windows on show are those of want, each at its place.
const showing = (want: Record<string, Rect>) =>
  waitFor(() => {
    const now = screen.queryAllByRole("article").map((a) => [a.getAttribute("aria-label"), rectOf(a)]);
    expect(Object.fromEntries(now)).toEqual(want);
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

// click presses and lets go in one place, as a mouse does; more is what else is so of the press (a finger's, a key held).
function click(el: HTMLElement, at: [number, number], more: object = {}) {
  const pointer = { button: 0, pointerId: 1, clientX: at[0], clientY: at[1], ...more };
  fireEvent.pointerDown(el, pointer);
  fireEvent.pointerUp(el, pointer);
  fireEvent.click(el, pointer);
}
const screenOf = (win: HTMLElement) => win.querySelector<HTMLElement>(".terminal-screen")!;
const keyboardIn = (win: HTMLElement) => waitFor(() => expect(win).toContainElement(document.activeElement as HTMLElement));
// settled waits long enough for a swap to have come, where none should.
const settled = () => act(() => new Promise((r) => setTimeout(r, 30)));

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
    // Four: one more than fits. Of ant and cat, both last used at once, ant is further back.
    api.state = { ...api.state, jobs: [ant, bee, cat, dog] };
    refresh();
    await windowOf("dog");
    await showing({ bee: big, dog: upper, cat: lower });

    press(await windowOf("dog"), "Minimize dog");
    await showing({ bee: big, ant: upper, cat: lower });
    fireEvent.click(task("dog"));
    await showing({ dog: big, bee: upper, cat: lower });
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

describe("a click on a small window", () => {
  const inThree = async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big, ant: upper, cat: lower });
    await waitFor(() => expect(terms.filter((t) => t.helper)).toHaveLength(3));
  };

  it.each([
    ["title bar", titleBar],
    ["terminal", screenOf],
  ])("in its %s makes it trade places with the big one once let go, with the keyboard, and back", async (_where, part) => {
    await inThree();
    const ant = await windowOf("ant");
    fireEvent.pointerDown(part(ant), { button: 0, pointerId: 1, clientX: 900, clientY: 30 });
    await settled();
    await places({ bee: big, ant: upper, cat: lower });
    fireEvent.pointerUp(part(ant), { button: 0, pointerId: 1, clientX: 900, clientY: 30 });
    fireEvent.click(part(ant), { clientX: 900, clientY: 30 });
    await places({ ant: big, bee: upper, cat: lower });
    await keyboardIn(ant);
    expect(task("ant")).toHaveAttribute("aria-current", "true");

    click(part(await windowOf("bee")), [1000, 30]);
    await places({ bee: big, ant: upper, cat: lower });
    await keyboardIn(await windowOf("bee"));
    expect(sockets).toHaveLength(3);
    expect(sockets.some((s) => s.socket.closed)).toBe(false);
  });

  it("works with a finger too, once its tap's click has come", async () => {
    await inThree();
    const part = screenOf(await windowOf("cat"));
    const finger = { button: 0, pointerId: 5, pointerType: "touch", clientX: 900, clientY: 600 };
    fireEvent.pointerDown(part, finger);
    fireEvent.pointerUp(part, finger);
    await settled(); // a swipe has no click
    await places({ bee: big, cat: lower });
    fireEvent.pointerDown(part, finger);
    await act(() => new Promise((r) => setTimeout(r, 550))); // a long press
    fireEvent.pointerUp(part, finger);
    fireEvent.click(part, finger);
    await settled();
    await places({ bee: big, cat: lower });
    click(part, [900, 600], finger);
    await places({ cat: big, ant: upper, bee: lower });
  });

  it("works with a finger that wobbles as far as a tap in a terminal may, but no further", async () => {
    await inThree();
    const part = screenOf(await windowOf("cat"));
    const finger = { button: 0, pointerId: 5, pointerType: "touch", clientX: 900, clientY: 600 };
    const wobble = (x: number) => {
      fireEvent.pointerDown(part, finger);
      fireEvent.pointerMove(part, { ...finger, clientX: x });
      fireEvent.pointerUp(part, { ...finger, clientX: x });
      fireEvent.click(part, { ...finger, clientX: x });
    };
    wobble(908);
    await settled();
    await places({ bee: big, cat: lower });
    wobble(906);
    await places({ cat: big, bee: lower });
  });

  it("is one swap when it's a double click on the title, which maximizes it", async () => {
    await inThree();
    click(titleBar(await windowOf("ant")), [900, 30]);
    await places({ ant: big, bee: upper });
    const bar = titleBar(await windowOf("bee"));
    click(bar, [901, 30]);
    fireEvent.doubleClick(bar, { clientX: 901, clientY: 30 });
    await places({ ant: { x: 0, y: 0, w: 1200, h: 800 }, bee: upper, cat: lower }); // as on any title
    await keyboardIn(await windowOf("ant"));
  });

  it("maximizes the window clicked when the double click's second press is let go late", async () => {
    await inThree();
    const now = vi.spyOn(performance, "now");
    const t = performance.now();
    now.mockReturnValue(t);
    click(titleBar(await windowOf("ant")), [900, 30]);
    await places({ ant: big, bee: upper });
    const bar = titleBar(await windowOf("bee"));
    const pointer = { button: 0, pointerId: 1, clientX: 900, clientY: 30 };
    now.mockReturnValue(t + 450);
    fireEvent.pointerDown(bar, pointer);
    now.mockReturnValue(t + 560);
    fireEvent.pointerUp(bar, pointer);
    fireEvent.click(bar, pointer);
    fireEvent.doubleClick(bar, pointer);
    await places({ ant: { x: 0, y: 0, w: 1200, h: 800 }, bee: upper, cat: lower });
  });

  it("is one swap when it's a double click in the terminal", async () => {
    await inThree();
    click(screenOf(await windowOf("ant")), [900, 100]);
    await places({ ant: big, bee: upper });
    const other = screenOf(await windowOf("bee"));
    click(other, [901, 100]);
    fireEvent.doubleClick(other, { clientX: 901, clientY: 100 });
    await settled();
    await places({ ant: big, bee: upper, cat: lower });
    await keyboardIn(await windowOf("ant"));
  });

  it("isn't a press on a control, a drag, a selection, a scroll or anything but a plain click", async () => {
    await inThree();
    const small = await windowOf("ant");
    const text = screenOf(small);
    const stop = within(small).getByRole("button", { name: "Stop ant" });
    fireEvent.pointerDown(stop, { button: 0, pointerId: 1, clientX: 1000, clientY: 30 });
    fireEvent.pointerUp(stop, { button: 0, pointerId: 1, clientX: 1000, clientY: 30 });
    click(small.querySelector<HTMLElement>('.win-rz[data-edge="w"]')!, [728, 200]);
    click(text, [900, 100], { button: 2 });
    click(text, [900, 100], { button: 1 });
    click(text, [900, 100], { shiftKey: true });
    drag(text, [900, 100], [960, 100]); // text selected
    fireEvent.click(text, { clientX: 960, clientY: 100 });
    fireEvent.pointerDown(text, { button: 0, pointerId: 1, clientX: 900, clientY: 100 });
    fireEvent.contextMenu(text); // a long press
    fireEvent.pointerUp(text, { button: 0, pointerId: 1, clientX: 900, clientY: 100 });
    fireEvent.wheel(text, { deltaY: 100 });
    fireEvent.pointerDown(text, { button: 0, pointerId: 1, clientX: 900, clientY: 100 });
    fireEvent.pointerCancel(text, { pointerId: 1 });
    act(() => terms.find((t) => small.contains(t.helper!))!.helper!.focus());
    await settled();
    await places({ bee: big, ant: upper, cat: lower });
    expect(task("bee")).toHaveAttribute("aria-current", "true");
  });

  it("isn't the end of a drag of its title bar", async () => {
    await inThree();
    const bar = titleBar(await windowOf("ant"));
    drag(bar, [900, 20], [700, 120]);
    fireEvent.click(bar, { clientX: 700, clientY: 120 });
    await settled();
    await places({ bee: big, ant: { ...upper, x: 528, y: 112 }, cat: lower });
  });

  it("minimizes it by its own button, with no swap", async () => {
    await inThree();
    const small = await windowOf("ant");
    click(within(small).getByRole("button", { name: "Minimize ant" }), [1100, 30]);
    await waitFor(() => expect(small).not.toBeInTheDocument());
    await places({ bee: big, cat: beside });
  });

  it("isn't needed to maximize it or take it full window: it is then the big one", async () => {
    await inThree();
    press(await windowOf("ant"), "Maximize ant");
    await places({ ant: { x: 0, y: 0, w: 1200, h: 800 }, bee: upper, cat: lower });
    press(await windowOf("ant"), "Restore ant");
    await places({ ant: big, bee: upper, cat: lower });
    drag(titleBar(await windowOf("cat")), [900, 420], [600, 2]);
    await places({ cat: { x: 0, y: 0, w: 1200, h: 800 }, bee: upper, ant: lower });
    expect(task("cat")).toHaveAttribute("aria-current", "true");
  });

  it("comes to the front as it's pressed with Spotlight off", async () => {
    keep(scattered);
    open([ant, bee, cat]);
    fireEvent.pointerDown(screenOf(await windowOf("ant")), { button: 0, pointerId: 1, clientX: 100, clientY: 200 });
    await waitFor(() => expect(task("ant")).toHaveAttribute("aria-current", "true"));
  });
});

describe("which window is big", () => {
  it("is one shown from the taskbar, the one before it taking a place in the column; its own button minimizes it", async () => {
    keep({ ...arranged, j4: { ...arranged.j4, min: true } }, { spotlight: true, column: ["j2"] });
    open([ant, bee, cat]);
    await places({ bee: big });
    fireEvent.click(task("ant"));
    await places({ ant: big, cat: upper, bee: lower });
    fireEvent.click(task("ant"));
    await waitFor(() => expect(task("ant")).toHaveAccessibleName(/minimized/));
    await places({ bee: big, cat: beside });
  });

  it("is one shown from Needs you", async () => {
    keep(arranged, spotlit);
    const { api } = open([ant, bee, cat]);
    await places({ bee: big });
    api.state = {
      ...api.state,
      jobs: [{ ...ant, status: "needs-you", waitsOnYou: true }, bee, cat],
      needsYou: [{ job: "j4", name: "ant", repo: "acme/widgets", why: "asks a question" }],
    };
    refresh();
    fireEvent.click(within(await needsYouList()).getByRole("button", { name: /^Show window/ }));
    await places({ ant: big, bee: upper, cat: lower });
    await keyboardIn(await windowOf("ant"));
  });

  it("is one a notification opened, back on the desktop", async () => {
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    act(() => {
      window.location.hash = "#/job/j2";
    });
    await waitFor(async () => expect(await windowOf("cat")).toHaveAttribute("data-full", "true"));
    act(() => {
      window.location.hash = "#/"; // Back
    });
    await places({ cat: big, ant: upper, bee: lower });
  });

  it("is the one used last of those showing when it goes, one that joined since included", async () => {
    keep(arranged, spotlit);
    const { api } = open([ant, bee, cat]);
    await places({ bee: big });
    api.state = { ...api.state, jobs: [ant, bee, cat, dog] };
    refresh();
    await windowOf("dog");
    press(await windowOf("bee"), "Minimize bee");
    await showing({ dog: big, ant: upper, cat: lower });
    fireEvent.click(task("cat"));
    await showing({ cat: big, ant: upper, dog: lower });
    end("j2"); // dog was in use until cat took over
    await showing({ dog: big, ant: beside });
  });

  it("stays as a window opened elsewhere joins the column, without the keyboard", async () => {
    keep(arranged, spotlit);
    const { api } = open([ant, bee, cat]);
    await places({ bee: big });
    act(() => screenOf(screen.getByRole("article", { name: "bee" })).querySelector("textarea")!.focus());
    api.state = { ...api.state, terminals: [terminal({ id: "t1", name: "elk" })] };
    refresh();
    await windowOf("elk");
    await showing({ bee: big, elk: upper, cat: lower });
    expect(await windowOf("bee")).toContainElement(document.activeElement as HTMLElement);
    expect(task("bee")).toHaveAttribute("aria-current", "true");
  });

  it("is a terminal opened by hand here, with the keyboard", async () => {
    keep({ j4: beside, j3: { ...big, z: 2 } }, { spotlight: true, column: ["j4"] });
    open([ant, bee], [repo("acme/widgets")]);
    await places({ bee: big, ant: beside });
    fireEvent.click(within(await repoCard("acme/widgets")).getByRole("button", { name: "Open a shell in acme/widgets" }));
    await waitFor(() => expect(screen.getAllByRole("article")).toHaveLength(3));
    const opened = screen.getAllByRole("article").find((a) => !["ant", "bee"].includes(a.getAttribute("aria-label")!))!;
    await waitFor(() => expect(rectOf(opened)).toEqual(big));
    await places({ ant: upper, bee: lower });
    await keyboardIn(opened);
  });

  it("is a tmux window opened from the taskbar", async () => {
    keep(arranged, spotlit);
    const { api } = open([ant, bee]);
    await places({ bee: big });
    api.state = { ...api.state, unknownWindows: [{ id: "@1", name: "notes", dead: false }] };
    refresh();
    fireEvent.click(await screen.findByRole("button", { name: /^notes, not open/ }));
    await windowOf("notes");
    await places({ notes: big, ant: upper, bee: lower });
    await keyboardIn(await windowOf("notes"));
  });

  it("is a job started by hand here", async () => {
    keep({ j4: beside, j3: { ...big, z: 2 } }, { spotlight: true, column: ["j4"] });
    open([ant, bee], [repo("acme/widgets", { queue: [{ kind: "spec", number: 7, title: "Seven" }] })]);
    await places({ bee: big, ant: beside });
    fireEvent.click(within(await repoCard("acme/widgets")).getByRole("button", { name: /^Start .*7$/ }));
    await waitFor(() => expect(screen.getAllByRole("article")).toHaveLength(3));
    const started = screen.getAllByRole("article").find((a) => !["ant", "bee"].includes(a.getAttribute("aria-label")!))!;
    await waitFor(() => expect(rectOf(started)).toEqual(big));
    await places({ ant: upper, bee: lower });
  });

  it("sorts the column A to Z again when Spotlight is turned off and on", async () => {
    keep({ ...arranged, j3: { ...lower, z: 2 }, j2: { ...big, z: 3 }, j4: { ...upper, z: 1 } }, { spotlight: true, column: ["j3", "j4"] });
    open([ant, bee, cat]);
    await windowOf("cat");
    fireEvent.click(spotlight());
    await waitFor(() => expect(spotlight()).not.toBeChecked());
    fireEvent.click(spotlight());
    await places({ cat: big, ant: upper, bee: lower });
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

  it("shows only the big window on a narrow one, and the others again once it's wide", async () => {
    const deskResized = fakeResizeObserver();
    keep(arranged, spotlit);
    open([ant, bee, cat]);
    await places({ bee: big });
    deskResized(950, 800);
    const all = { x: 12, y: 12, w: 926, h: 776 };
    await showing({ bee: all });
    fireEvent.click(task("cat"));
    await showing({ cat: all });
    end("j2"); // the one used last comes back
    await showing({ bee: all });
    deskResized(1200, 800);
    await showing({ bee: big, ant: beside });
  });
});

describe("more windows than fit", () => {
  // Six on a desk with room for three: bee big, cat and dog used last of the others.
  const elk = job({ id: "j5", name: "elk" });
  const fox = job({ id: "j6", name: "fox" });
  const six = [ant, bee, cat, dog, elk, fox];
  const crowd = {
    j4: { ...scattered.j4, z: 1, used: 1 },
    j5: { ...scattered.j4, z: 2, used: 3 },
    j6: { ...scattered.j4, z: 3, used: 2 },
    j2: { ...scattered.j4, z: 4, used: 5 },
    j1: { ...scattered.j4, z: 5, used: 4 },
    j3: { ...scattered.j4, z: 6, used: 6 },
  };
  const crowded = async () => {
    keep(crowd);
    const opened = open(six);
    await windowOf("fox");
    fireEvent.click(spotlight());
    await showing({ bee: big, cat: upper, dog: lower });
    return opened;
  };
  const minimized = () =>
    within(screen.getByRole("toolbar", { name: "Windows" }))
      .getAllByRole("button", { name: /minimized/ })
      .map((b) => b.textContent);

  it("minimizes those used longest ago to the taskbar", async () => {
    await crowded();
    expect(minimized()).toEqual(["ant", "elk", "fox"]);
  });

  it("goes by when each was used, not by when they were last tiled", async () => {
    keep({ ...crowd, j3: { ...crowd.j3, z: 1 }, j4: { ...crowd.j4, z: 9, used: 9 }, j2: { ...crowd.j2, z: 0 } });
    open(six);
    await windowOf("fox");
    fireEvent.click(screen.getByRole("button", { name: "Tile the windows" }));
    fireEvent.click(spotlight());
    await showing({ ant: big, bee: upper, cat: lower });
  });

  it("brings back the one used last as a place frees up, where the other left", async () => {
    await crowded();
    end("j2");
    await showing({ bee: big, elk: upper, dog: lower });
    press(await windowOf("dog"), "Minimize dog");
    await showing({ bee: big, elk: upper, fox: lower });
    press(await windowOf("bee"), "Minimize bee");
    await showing({ elk: big, ant: upper, fox: lower });
    expect(minimized()).toEqual(["bee", "dog"]);
    end("j5");
    await showing({ fox: big, ant: beside }); // by hand, they stay minimized
  });

  it("keeps the column's order while a narrow desktop has no room for it", async () => {
    const deskResized = fakeResizeObserver();
    keep({ ...arranged, j4: { ...lower, z: 1 }, j2: { ...upper, z: 2 } }, { spotlight: true, column: ["j2", "j4"] });
    open([ant, bee, cat]);
    await showing({ bee: big, cat: upper, ant: lower });
    deskResized(950, 800);
    await showing({ bee: { x: 12, y: 12, w: 926, h: 776 } });
    deskResized(1200, 800);
    await showing({ bee: big, cat: upper, ant: lower });
  });

  it("brings back as many as a larger desktop holds, and minimizes them again on a smaller", async () => {
    const deskResized = fakeResizeObserver();
    await crowded();
    deskResized(1200, 1100);
    const three = [12, 375, 737].map((y) => ({ x: 728, y, w: 460, h: 350 }));
    const tall = { ...big, h: 1076 };
    await showing({ bee: tall, cat: three[0]!, dog: three[1]!, elk: three[2]! });
    deskResized(1200, 800);
    await showing({ bee: big, cat: upper, dog: lower });
  });

  it("makes one shown from the taskbar big, and minimizes the one used longest ago of the column", async () => {
    await crowded();
    fireEvent.click(task("ant"));
    await showing({ ant: big, cat: upper, bee: lower });
    await keyboardIn(await windowOf("ant"));
    expect(minimized()).toEqual(["dog", "elk", "fox"]);
    fireEvent.click(task("ant")); // shown and minimized by hand, so not Spotlight's any more
    await showing({ bee: big, cat: upper, dog: lower });
    end("j2");
    end("j1");
    await showing({ bee: big, elk: upper, fox: lower });
    end("j5");
    await showing({ bee: big, fox: beside });
  });

  it("keeps the big one on show as a window opened by hand takes over, however long ago it came to the front", async () => {
    keep({ ...arranged, j4: { ...arranged.j4, used: 8 }, j2: { ...arranged.j2, used: 9 } }, spotlit);
    open([ant, bee, cat], [repo("acme/widgets")]);
    await places({ bee: big });
    fireEvent.click(within(await repoCard("acme/widgets")).getByRole("button", { name: "Open a shell in acme/widgets" }));
    await waitFor(() => expect(minimized()).toEqual(["ant"]));
    await places({ bee: upper, cat: lower });
  });

  it("brings them all back tiled when turned off, but not one minimized by hand", async () => {
    await crowded();
    press(await windowOf("cat"), "Minimize cat");
    await showing({ bee: big, elk: upper, dog: lower });
    fireEvent.click(spotlight());
    await waitFor(() => expect(screen.getAllByRole("article")).toHaveLength(5));
    expect(minimized()).toEqual(["cat"]);
    const rects = screen.getAllByRole("article").map(rectOf);
    expect(new Set(rects.map((r) => `${r.x},${r.y}`)).size).toBe(5);
    end("j1");
    await waitFor(() => expect(screen.getAllByRole("article")).toHaveLength(4));
    expect(screen.queryByRole("article", { name: "cat" })).not.toBeInTheDocument();
  });

  it.each([
    ["Tile", () => screen.getByRole("button", { name: "Tile the windows" })],
    ["Cascade", () => screen.getByRole("button", { name: "Cascade the windows" })],
    ["Auto tile", autoTile],
  ])("brings them all back when %s arranges them instead", async (_name, control) => {
    await crowded();
    fireEvent.click(control());
    await waitFor(() => expect(screen.getAllByRole("article")).toHaveLength(6));
    expect(spotlight()).not.toBeChecked();
  });

  it("remembers across a reload which ones it minimized", async () => {
    const { unmount } = await crowded();
    press(await windowOf("cat"), "Minimize cat");
    await showing({ bee: big, elk: upper, dog: lower });
    const left = kept();
    unmount();
    open(six);
    await showing({ bee: big, elk: upper, dog: lower });
    expect(kept().wins).toEqual(left.wins);
    end("j5");
    await showing({ bee: big, fox: upper, dog: lower });
    end("j1");
    await showing({ bee: big, fox: upper, ant: lower });
    end("j6");
    await showing({ bee: big, ant: beside });
  });

  it("shows a minimized one's badge when it needs you, and leaves it there", async () => {
    const { api } = await crowded();
    api.state = {
      ...api.state,
      jobs: six.map((j) => (j === ant ? { ...ant, status: "needs-you" as const, waitsOnYou: true } : j)),
      needsYou: [{ job: "j4", name: "ant", repo: "acme/widgets", why: "asks a question" }],
    };
    refresh();
    await waitFor(() => expect(task("ant")).toHaveAccessibleName("ant, needs you, minimized"));
    expect(task("ant").querySelector("[data-badge]")).toBeInTheDocument();
    await settled();
    await showing({ bee: big, cat: upper, dog: lower });
  });

  it("arranges nothing again when one it minimized goes: a window put by hand stays", async () => {
    const { api } = await crowded();
    drag(titleBar(await windowOf("dog")), [900, 420], [700, 420]);
    const dragged = { ...lower, x: 528 };
    await showing({ bee: big, cat: upper, dog: dragged });
    api.state = { ...api.state, jobs: six.filter((j) => j !== ant) };
    refresh();
    await waitFor(() => expect(minimized()).toEqual(["elk", "fox"]));
    await settled();
    await showing({ bee: big, cat: upper, dog: dragged });
  });

  it("keeps the toolbar with every window minimized by hand, and can be turned off there", async () => {
    keep({ j4: beside, j3: { ...big, z: 2 } }, { spotlight: true, column: ["j4"] });
    open([ant, bee]);
    press(await windowOf("bee"), "Minimize bee");
    await showing({ ant: whole });
    press(await windowOf("ant"), "Minimize ant");
    await showing({});
    fireEvent.click(spotlight());
    await waitFor(() => expect(screen.queryByRole("toolbar", { name: "Arrange" })).not.toBeInTheDocument());
    await showing({});
    fireEvent.click(task("ant"));
    await windowOf("ant");
  });

  it("minimizes one being dragged without the drag's end bringing it back", async () => {
    const { api } = await crowded();
    const bar = titleBar(await windowOf("dog"));
    fireEvent.pointerDown(bar, { button: 0, pointerId: 1, clientX: 900, clientY: 420 });
    fireEvent.pointerMove(window, { pointerId: 1, clientX: 800, clientY: 420 });
    api.state = { ...api.state, terminals: [terminal({ id: "t1", name: "gnu" })] };
    refresh();
    await showing({ bee: big, cat: upper, gnu: lower });
    fireEvent.pointerUp(window, { pointerId: 1, clientX: 800, clientY: 420 });
    await settled();
    await showing({ bee: big, cat: upper, gnu: lower });
  });

  it("doesn't bring back one minimized while being dragged when it's let go at the top", async () => {
    const { api } = await crowded();
    const bar = titleBar(await windowOf("dog"));
    fireEvent.pointerDown(bar, { button: 0, pointerId: 1, clientX: 900, clientY: 420 });
    fireEvent.pointerMove(window, { pointerId: 1, clientX: 800, clientY: 420 });
    api.state = { ...api.state, terminals: [terminal({ id: "t1", name: "gnu" })] };
    refresh();
    await showing({ bee: big, cat: upper, gnu: lower });
    fireEvent.pointerMove(window, { pointerId: 1, clientX: 800, clientY: 2 });
    fireEvent.pointerUp(window, { pointerId: 1, clientX: 800, clientY: 2 });
    await settled();
    await showing({ bee: big, cat: upper, gnu: lower });
  });

  it("makes one full screen on a phone-width screen the big one once it's wide", async () => {
    const resize = screenWidth(1400);
    await crowded();
    resize(390);
    fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
    fireEvent.click(within(await screen.findByRole("list", { name: "Windows" })).getByRole("button", { name: /elk/ }));
    await windowOf("elk");
    resize(1400);
    await settled();
    act(() => {
      window.history.replaceState(null, "", "/#/"); // left by the address, not the window's button
      window.dispatchEvent(new HashChangeEvent("hashchange"));
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    await waitFor(async () => expect(await windowOf("elk")).not.toHaveAttribute("data-full"));
    await waitFor(() => expect(rectOf(screen.getByRole("article", { name: "elk" }))).toEqual(big));
  });

  it("makes the one the page opens at, full window, the big one", async () => {
    const { unmount } = await crowded(); // which leaves the token and the arrangement kept
    unmount();
    window.history.replaceState(null, "", "/#/job/j5");
    render(<App />);
    await waitFor(async () => expect(await windowOf("elk")).toHaveAttribute("data-full", "true"));
    act(() => {
      window.location.hash = "#/"; // Back
    });
    await showing({ elk: big, cat: upper, bee: lower });
  });

  it("leaves them as they were across a phone-width screen", async () => {
    const resize = screenWidth(1400);
    await crowded();
    resize(390);
    fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
    await waitFor(() => expect(within(screen.getByRole("list", { name: "Windows" })).getAllByRole("button")).toHaveLength(6));
    fireEvent.click(within(screen.getByRole("list", { name: "Windows" })).getByRole("button", { name: /elk/ }));
    fireEvent.pointerDown(screenOf(await windowOf("elk")), { button: 0, pointerId: 1, clientX: 100, clientY: 200 });
    fireEvent.click(screen.getByRole("button", { name: "Back to the windows" }));
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    resize(1400);
    await showing({ bee: big, cat: upper, dog: lower });
    end("j2");
    await showing({ bee: big, elk: upper, dog: lower });
  });

  it("shows one after a reload when the only one that fitted has ended", async () => {
    sizeTheDesk(950, 800);
    const all = { x: 12, y: 12, w: 926, h: 776 };
    keep({ j4: { ...all, z: 1, used: 1 }, j2: { ...all, z: 2, used: 2 }, j3: { ...all, z: 3, used: 3 } }, spotlit);
    const { unmount } = open([ant, bee, cat]);
    await windowOf("ant");
    fireEvent.click(task("ant"));
    await showing({ ant: all });
    unmount();
    open([bee, cat]);
    await showing({ bee: all });
  });

  it("makes a tmux window it had minimized, gone and opened again, the big one", async () => {
    keep({ ...arranged, "tmux:@1": { ...upper, z: 0, min: true, bySpotlight: true } }, spotlit);
    const { api } = open([ant, bee, cat]);
    await places({ bee: big });
    api.state = { ...api.state, unknownWindows: [{ id: "@1", name: "notes", dead: false }] };
    refresh();
    fireEvent.click(await screen.findByRole("button", { name: /^notes, not open/ }));
    await waitFor(() => expect(rectOf(screen.getByRole("article", { name: "notes" }))).toEqual(big));
    expect(screen.getAllByRole("article")).toHaveLength(3);
  });

  it("stays minimized by hand once left in full window for another", async () => {
    await crowded();
    press(await windowOf("bee"), "bee full window");
    await waitFor(async () => expect(await windowOf("bee")).toHaveAttribute("data-full", "true"));
    fireEvent.click(task("elk"));
    await waitFor(async () => expect(await windowOf("elk")).toHaveAttribute("data-full", "true"));
    press(await windowOf("elk"), "Exit full window, back to the desktop");
    await showing({ elk: big, cat: upper, dog: lower });
    end("j2");
    await showing({ elk: big, fox: upper, dog: lower });
    end("j6");
    await showing({ elk: big, ant: upper, dog: lower });
    end("j4");
    await showing({ elk: big, dog: beside });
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
