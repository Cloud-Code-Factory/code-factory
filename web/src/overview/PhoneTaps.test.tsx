import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Job, NeedsYou, State } from "../api";
import { App } from "../App";
import { account, job, repo } from "../test/builders";
import { FAKE_TOKEN, installFakeApi } from "../test/fakeApi";
import { resetTerminals, sizeTheDesk } from "../test/fakeTerminal";
import { screenWidth } from "../test/screen";

// Stray taps on a phone's Overview: one just after the rows moved, and a double tap's second.

const waits = (j: Job): NeedsYou => ({ job: j.id, name: j.name, repo: j.repo, why: "its pull request waits for your Merge click" });
const mergeable = (id: string, title: string) => job({ id, title, status: "awaiting-merge", waitsOnYou: true, canMerge: true });

const first = mergeable("j1", "Gift cards");
const second = mergeable("j2", "Saved carts");
const failed = job({ id: "j3", title: "Coupons", status: "failed", error: "its session ended" });
const gears = { repos: [repo("acme/widgets", { queue: [{ kind: "spec", number: 3, title: "Gears" }] })], upNext: [{ repo: "acme/widgets", numbers: [3], title: "Gears", auto: "off" }] } satisfies Partial<State>;

// The clock the guard reads, and its timers: a test moves both on with later.
let now = 0;
const later = (ms: number) => {
  now += ms;
  act(() => void vi.advanceTimersByTime(ms));
};

// Where the page is scrolled to, and where each row is: a line lower for each paragraph, button and row before it,
// and a line taller for each button in it.
let scrollTop = 0;
const scrollBy = (y: number) => {
  scrollTop += y;
  fireEvent.scroll(window);
};

function open(state: Partial<State>) {
  const api = installFakeApi({ repos: [repo("acme/widgets")], jobs: [], ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return api;
}

type Spot = { x: number; y: number };
// tap is a finger's tap as a browser sends it. detail and pointerType are the click's: a browser may count a second tap as
// a first, and may give a click no pointerType.
function tap(el: Element, { x, y }: Spot, { detail = 1, pointerType = "touch" as string | null } = {}) {
  const pressedBy = pointerType ?? "touch";
  const at = { clientX: x, clientY: y };
  fireEvent.pointerDown(el, { ...at, pointerType: pressedBy });
  fireEvent.pointerUp(el, { ...at, pointerType: pressedBy });
  if (!el.isConnected) return;
  const init = { ...at, detail, bubbles: true, cancelable: true };
  fireEvent(el, pointerType === null ? new MouseEvent("click", init) : new PointerEvent("click", { ...init, pointerType }));
}

const merge = (j: Job) => screen.getByRole("button", { name: `Merge ${j.name}` });
const merged = (api: ReturnType<typeof open>) => api.calls.filter((c) => c.path === "/api/merge").map((c) => c.body);
const readAgain = () => fireEvent.click(screen.getByRole("button", { name: /^(Pause all|Resume) starting$/ }));
const upNext = async () => within(await screen.findByRole("region", { name: "Up next" })).getByRole("button", { name: /Gears/ });
const start = () => screen.getByRole("button", { name: /^Start .*3$/ });
const SPOT = { x: 200, y: 300 };

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
  screenWidth(390, "coarse");
  vi.useFakeTimers({ shouldAdvanceTime: true, toFake: ["setTimeout", "clearTimeout"] });
  now = 1e6;
  vi.spyOn(performance, "now").mockImplementation(() => now);
  scrollTop = 0;
  vi.stubGlobal("scrollTo", vi.fn());
  Element.prototype.scrollIntoView = vi.fn();
  const real = Element.prototype.getBoundingClientRect;
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    if (this.tagName !== "LI") return real.call(this);
    return new DOMRect(0, 20 * Array.from(document.querySelectorAll("p, button, li")).indexOf(this) - scrollTop, 300, 20 * (1 + this.querySelectorAll("button").length));
  });
});
afterEach(() => {
  act(() => void vi.advanceTimersByTime(600)); // no test's tap swallows the next one's
  vi.useRealTimers();
  vi.restoreAllMocks();
  delete (Element.prototype as Partial<Element>).scrollIntoView;
});

describe("a tap on a phone's Overview just after its rows moved", () => {
  const settles = async (api: ReturnType<typeof open>, j: Job) => {
    tap(merge(j), SPOT);
    expect(merge(j)).toBeEnabled();
    expect(merged(api)).toEqual([]);
    later(600);
    tap(merge(j), SPOT);
    await waitFor(() => expect(merged(api)).toEqual([{ id: j.id }]));
  };

  it("does nothing when a row went, and works once they settled", async () => {
    const api = open({ jobs: [first, second], needsYou: [waits(first), waits(second)] });
    await screen.findByRole("button", { name: `Merge ${first.name}` });
    later(600);
    api.state = { ...api.state, jobs: [second], needsYou: [waits(second)] };
    readAgain();
    await waitFor(() => expect(screen.queryByRole("button", { name: `Merge ${first.name}` })).not.toBeInTheDocument());
    await settles(api, second);
  });

  it("does nothing when a row came", async () => {
    const api = open({ jobs: [second], needsYou: [waits(second)] });
    await screen.findByRole("button", { name: `Merge ${second.name}` });
    later(600);
    api.state = { ...api.state, jobs: [first, second], needsYou: [waits(first), waits(second)] };
    readAgain();
    await screen.findByRole("button", { name: `Merge ${first.name}` });
    await settles(api, second);
  });

  it("does nothing when a row above grew", async () => {
    const api = open({ autoHeld: true, jobs: [{ ...first, canMerge: false }, second], needsYou: [waits(first), waits(second)] });
    await screen.findByRole("button", { name: `Merge ${second.name}` });
    later(600);
    api.state = { ...api.state, jobs: [first, second] };
    readAgain();
    await screen.findByRole("button", { name: `Merge ${first.name}` });
    await settles(api, second);
  });

  it("does nothing when the only row grew, its Merge coming under the finger", async () => {
    const api = open({ autoHeld: true, jobs: [{ ...second, canMerge: false }], needsYou: [waits(second)] });
    await screen.findByRole("button", { name: /^Saved carts/ });
    later(600);
    api.state = { ...api.state, jobs: [second] };
    readAgain();
    await screen.findByRole("button", { name: `Merge ${second.name}` });
    await settles(api, second);
  });

  it("does nothing when a refusal came above the list", async () => {
    const api = open({ jobs: [second, failed], needsYou: [waits(second)] });
    api.dismissRefusal = { status: 409, error: "no such job" };
    await screen.findByRole("button", { name: `Merge ${second.name}` });
    later(600);
    tap(screen.getByRole("button", { name: /^Dismiss / }), { x: 200, y: 600 });
    await screen.findByText(/no such job/);
    await settles(api, second);
  });
});

describe("a double tap on a phone's Overview", () => {
  it.each([
    ["on the same spot", 0, 2, "touch"],
    ["counted as a first tap", 0, 1, "touch"],
    ["some 15px off", 15, 1, "touch"],
    ["some 15px off, with a pen", 15, 1, "pen"],
    ["some 15px off, in a browser whose clicks have no pointerType", 15, 1, null],
  ])("starts nothing on the repo's card, its second tap %s", async (_, off, detail, pointerType) => {
    const api = open(gears);
    tap(await upNext(), SPOT, { pointerType });
    expect(screen.getByRole("tab", { name: /^Repos/ })).toHaveAttribute("aria-selected", "true");
    later(120);
    tap(start(), { x: SPOT.x + off, y: SPOT.y }, { detail, pointerType });
    expect(start()).toBeEnabled();
    expect(api.calls.filter((c) => c.method !== "GET")).toEqual([]);
  });

  it("does nothing in the window the first tap opened", async () => {
    open({ jobs: [second], needsYou: [waits(second)] });
    tap(await screen.findByRole("button", { name: /^Saved carts/ }), SPOT);
    const win = await screen.findByRole("article", { name: second.name });
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    const seen = vi.fn();
    for (const kind of ["pointerdown", "click"]) win.addEventListener(kind, seen);
    tap(win, { x: SPOT.x, y: SPOT.y + 15 });
    expect(seen).not.toHaveBeenCalled();
    later(600);
    tap(win, { x: SPOT.x, y: SPOT.y + 15 });
    expect(seen).toHaveBeenCalledTimes(2);
  });
});

describe("a tap on a phone's Overview that still works at once", () => {
  it("is one elsewhere just after another, on the tab bar or on a row, however the browser counts it", async () => {
    const api = open({ jobs: [first, second], needsYou: [waits(first), waits(second)] });
    await screen.findByRole("button", { name: `Merge ${first.name}` });
    later(600);
    tap(merge(first), SPOT);
    later(120);
    tap(merge(second), { x: SPOT.x, y: SPOT.y + 60 }, { detail: 2 });
    await waitFor(() => expect(merged(api)).toEqual([{ id: first.id }, { id: second.id }]));
    tap(screen.getByRole("tab", { name: /^Repos/ }), { x: SPOT.x, y: 820 });
    expect(screen.getByRole("tab", { name: /^Repos/ })).toHaveAttribute("aria-selected", "true");
  });

  it("is one just after scrolling", async () => {
    const api = open({ jobs: [second], needsYou: [waits(second)] });
    await screen.findByRole("button", { name: `Merge ${second.name}` });
    later(600);
    scrollBy(40);
    tap(merge(second), SPOT);
    await waitFor(() => expect(merged(api)).toEqual([{ id: second.id }]));
  });

  it("is one just after a line with nothing to tap moved, below the rows", async () => {
    const api = open({ jobs: [second], needsYou: [waits(second)], accounts: [account()] });
    await screen.findByRole("button", { name: `Merge ${second.name}` });
    later(600);
    api.state = { ...api.state, accounts: [account({ capped: "the 5-hour window is at 80%" })] }; // a line more, over Machines
    readAgain();
    await within(screen.getByRole("region", { name: "Accounts" })).findByText("the 5-hour window is at 80%");
    tap(merge(second), SPOT);
    await waitFor(() => expect(merged(api)).toEqual([{ id: second.id }]));
  });

  it("is one just after turning to Overview", async () => {
    const api = open({ jobs: [second], needsYou: [waits(second)] });
    await screen.findByRole("button", { name: `Merge ${second.name}` });
    fireEvent.click(screen.getByRole("tab", { name: /^Repos/ }));
    later(600);
    tap(screen.getByRole("tab", { name: /^Overview/ }), { x: 60, y: 820 });
    later(120);
    tap(merge(second), SPOT);
    await waitFor(() => expect(merged(api)).toEqual([{ id: second.id }]));
  });

  it("is a click from the keyboard, beside the tap before it", async () => {
    const api = open(gears);
    tap(await upNext(), SPOT);
    fireEvent.click(start(), { detail: 0, clientX: SPOT.x, clientY: SPOT.y });
    await waitFor(() => expect(api.calls.filter((c) => c.method !== "GET")).toHaveLength(1));
  });
});

describe("a mouse in a window as narrow as a phone", () => {
  it("has its second click ignored within 8px of the first, and no further", async () => {
    const api = open(gears);
    const click = (el: Element, x: number) => {
      fireEvent.pointerDown(el, { clientX: x, clientY: 300, pointerType: "mouse" });
      fireEvent.click(el, { detail: 1, clientX: x, clientY: 300 });
    };
    click(await upNext(), 200);
    click(start(), 205);
    expect(start()).toBeEnabled();
    click(start(), 215);
    await waitFor(() => expect(api.calls.filter((c) => c.method !== "GET")).toHaveLength(1));
  });
});
