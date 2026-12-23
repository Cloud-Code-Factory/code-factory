import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BlankTerminal, Job, NeedsYou } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, terms } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { job, repo, terminal } from "./test/builders";

// The Needs you banner is hidden while the window in front is one that needs you, and that window says why itself.

const LAYOUT_KEY = "code-factory.desktop.v1";
const calm = job({ id: "j1" });
const asks = job({ id: "j2", status: "needs-you", waitsOnYou: true });
const stuck = job({ id: "j3", status: "merge-stuck", waitsOnYou: true });
const claude: BlankTerminal = terminal({ id: "t7", kind: "claude", waiting: "the folder-trust check", waitKind: "trust" });
const waits = (j: Job, why: string, more: Partial<NeedsYou> = {}): NeedsYou => ({ job: j.id, name: j.name, repo: j.repo, why, ...more });
const asksWait = waits(asks, "asks a question");
const stuckWait = waits(stuck, "checks still fail", { note: "Three rounds were tried." });
const trustWait: NeedsYou = { terminal: "t7", name: claude.name, repo: claude.repo, why: "the folder-trust check", waitKind: "trust", note: "Trusting it covers the whole repository." };

// stack keeps an arrangement whose windows overlap, the last key in front.
function stack(...keys: string[]) {
  const wins = Object.fromEntries(keys.map((k, n) => [k, { x: 40 + 60 * n, y: 50 + 60 * n, w: 600, h: 400, z: n + 1, used: 1 }]));
  window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ wins, opened: [] }));
}
function open(route = "") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route ? `&${route}` : ""}`);
  return render(<App />);
}
const banner = () => screen.queryByRole("region", { name: "Needs you" });
const win = (name: string) => screen.findByRole("article", { name });
const reason = (w: HTMLElement) => within(w).queryByRole("note", { name: "Why it needs you" });
const button = (w: HTMLElement, name: string | RegExp) => within(w).getByRole("button", { name });
const press = (el: Element, init = {}) => fireEvent.pointerDown(el, { button: 0, buttons: 1, pointerId: 1, pointerType: "mouse", ...init });
const release = (el: Element | Window = window, init = {}) => fireEvent.pointerUp(el, { button: 0, pointerId: 1, pointerType: "mouse", ...init });
const task = (name: RegExp) => within(screen.getByRole("toolbar", { name: "Windows" })).getByRole("button", { name });

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("the Needs you banner and the window in front", () => {
  it.each([
    ["job", [stuck], [], [stuckWait], "j3", stuck.name, "checks still fail Three rounds were tried."],
    ["stalled job", [{ ...asks, status: "stalled" }], [], [waits(asks, "the pull request couldn't be read")], "j2", asks.name, "the pull request couldn't be read"],
    ["Claude terminal", [], [claude], [trustWait], "term:t7", claude.name, "the folder-trust check Trusting it covers the whole repository."],
  ] as [string, Job[], BlankTerminal[], NeedsYou[], string, string, string][])(
    "hides while a waiting %s's window is in front, which says why",
    async (_what, jobs, terminals, needsYou, key, name, text) => {
      stack("j1", key);
      installFakeApi({ repos: [], jobs: [calm, ...jobs], terminals, needsYou });
      open();
      const w = await win(name);
      expect(banner()).not.toBeInTheDocument();
      expect(reason(w)).toHaveTextContent(text);
      expect(reason(await win(calm.name))).not.toBeInTheDocument();
      // still marked, as before
      expect(w).toHaveAttribute("data-attention");
    },
  );

  it("hides whole while one of two waiting is in front, and only that one says why", async () => {
    stack("j3", "j2");
    installFakeApi({ repos: [], jobs: [asks, stuck], needsYou: [stuckWait, asksWait] });
    open();
    const a = await win(asks.name);
    expect(banner()).not.toBeInTheDocument();
    expect(reason(a)).toHaveTextContent("asks a question");
    expect(reason(await win(stuck.name))).not.toBeInTheDocument();
  });

  it("lists every entry while the window in front doesn't need you, and follows raising, minimizing and none on show", async () => {
    stack("j2", "j3", "j1");
    installFakeApi({ repos: [], jobs: [calm, asks, stuck], needsYou: [stuckWait, asksWait] });
    open();
    await win(calm.name);
    expect(within(banner()!).getAllByRole("listitem")).toHaveLength(2);
    fireEvent.click(button(await win(calm.name), `Minimize ${calm.name}`));
    expect(banner()).not.toBeInTheDocument();
    expect(reason(await win(stuck.name))).toBeInTheDocument();
    fireEvent.click(task(new RegExp(`^${calm.name}`)));
    expect(within(banner()!).getAllByRole("listitem")).toHaveLength(2);
    for (const j of [calm, stuck, asks]) fireEvent.click(button(await win(j.name), `Minimize ${j.name}`));
    expect(within(banner()!).getAllByRole("listitem")).toHaveLength(2);
  });

  it("shows for a waiting job with no window, unless the window in front needs you", async () => {
    stack("j1", "j2");
    installFakeApi({ repos: [], jobs: [calm, asks, { ...stuck, live: false }], needsYou: [stuckWait, asksWait] });
    open();
    const a = await win(asks.name);
    expect(banner()).not.toBeInTheDocument();
    fireEvent.click(button(a, `Minimize ${asks.name}`));
    expect(banner()).toHaveTextContent(stuck.name);
  });

  it("follows a wait that starts or ends in the window in front", async () => {
    stack("j3", "j2");
    const api = installFakeApi({ repos: [repo("acme/widgets", { queue: [] })], jobs: [asks, stuck], needsYou: [stuckWait, asksWait] });
    open();
    const a = await win(asks.name);
    expect(reason(a)).toBeInTheDocument();
    api.state = { ...api.state, jobs: [{ ...asks, status: "working", waitsOnYou: false }, stuck], needsYou: [stuckWait] };
    fireEvent.click(screen.getByRole("checkbox", { name: "Auto" }));
    await waitFor(() => expect(banner()).toBeInTheDocument());
    expect(reason(a)).not.toBeInTheDocument();
    api.state = { ...api.state, jobs: [asks, stuck], needsYou: [stuckWait, asksWait] };
    fireEvent.click(screen.getByRole("checkbox", { name: "Auto" }));
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
    expect(reason(a)).toBeInTheDocument();
  });

  it("goes by the window full window, whatever is in front on the desktop", async () => {
    stack("j2", "j1");
    installFakeApi({ repos: [], jobs: [calm, asks], needsYou: [asksWait] });
    open();
    await win(calm.name);
    expect(banner()).toBeInTheDocument();
    act(() => {
      window.location.hash = "#/job/j2";
    });
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
    const a = await win(asks.name);
    expect(a).toHaveAttribute("data-full");
    expect(reason(a)).toHaveTextContent("asks a question");
    fireEvent.click(task(new RegExp(`^${calm.name}`)));
    await waitFor(() => expect(banner()).toBeInTheDocument());
  });

  it("stays hidden when the side panel takes the focus", async () => {
    stack("j1", "j2");
    installFakeApi({ repos: [], jobs: [calm, asks], needsYou: [asksWait] });
    open();
    await win(asks.name);
    const side = screen.getByRole("button", { name: "Terminals" });
    press(side);
    release(side);
    side.focus();
    fireEvent.click(side);
    await act(() => new Promise((r) => setTimeout(r, 20)));
    expect(banner()).not.toBeInTheDocument();
  });

  it("shows no reason line at phone width", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [asks], needsYou: [asksWait] });
    open("/job/j2");
    const a = await win(asks.name);
    expect(a).toHaveAttribute("data-phone");
    expect(reason(a)).not.toBeInTheDocument();
  });
});

describe("the Needs you banner while the pointer is down", () => {
  const behind = async () => {
    stack("j2", "j1");
    const api = installFakeApi({ repos: [repo("acme/widgets", { queue: [] })], jobs: [calm, asks], needsYou: [asksWait] });
    open();
    const a = await win(asks.name);
    expect(banner()).toBeInTheDocument();
    return { a, api };
  };

  it("stays from the press that raises a waiting window until its release, the click landing", async () => {
    const { a } = await behind();
    const min = button(a, `Maximize ${asks.name}`);
    press(min);
    expect(a).toHaveAttribute("data-front", "true");
    expect(banner()).toBeInTheDocument();
    expect(reason(a)).not.toBeInTheDocument(); // it would push the terminal down under the pointer
    release(min);
    expect(banner()).toBeInTheDocument(); // the click comes after the release
    fireEvent.click(min);
    expect(button(a, `Restore ${asks.name}`)).toBeInTheDocument();
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
    expect(reason(a)).toBeInTheDocument();
  });

  it("stays through a double-click on a waiting window's title, the mouse moving between, which maximizes it", async () => {
    const { a } = await behind();
    const title = a.querySelector("header")!;
    press(title);
    release(title);
    fireEvent.click(title);
    fireEvent.pointerMove(window, { pointerId: 1, pointerType: "mouse", buttons: 0 });
    await act(() => new Promise((r) => setTimeout(r, 200)));
    expect(banner()).toBeInTheDocument(); // gone, the second press would land under the title
    press(title);
    release(title);
    fireEvent.doubleClick(title);
    expect(button(a, `Restore ${asks.name}`)).toBeInTheDocument();
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
  });

  it("stays away until the release when the press raises a window that doesn't need you", async () => {
    stack("j1", "j2");
    installFakeApi({ repos: [], jobs: [calm, asks], needsYou: [asksWait] });
    open();
    const c = await win(calm.name);
    press(c);
    expect(c).toHaveAttribute("data-front", "true");
    expect(banner()).not.toBeInTheDocument();
    release(c);
    await waitFor(() => expect(banner()).toBeInTheDocument());
  });

  it("stays while a window is dragged, which ends where the pointer lets go", async () => {
    const { a } = await behind();
    press(a.querySelector("header")!, { clientX: 100, clientY: 60 });
    fireEvent.pointerMove(window, { pointerId: 1, buttons: 1, clientX: 200, clientY: 160 });
    expect(banner()).toBeInTheDocument();
    release(window, { clientX: 200, clientY: 160 });
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
    expect(a.style.left).toBe("140px");
    expect(a.style.top).toBe("150px");
  });

  it("stays while text the press selected in a terminal is selected, so it can be copied", async () => {
    const { a } = await behind();
    const term = terms.find((t) => t.helper && a.contains(t.helper))!;
    press(a);
    release(a);
    act(() => term.select("an error")); // as xterm does, on the mouse's release
    await act(() => new Promise((r) => setTimeout(r, 600)));
    expect(banner()).toBeInTheDocument();
    expect(reason(a)).not.toBeInTheDocument(); // it would resize the terminal, which drops the selection
    // a right-click to copy it, or leaving the page, leaves it selected
    press(a, { button: 2, buttons: 2 });
    release(a, { button: 2 });
    fireEvent.blur(window);
    await act(() => new Promise((r) => setTimeout(r, 600)));
    expect(banner()).toBeInTheDocument();
    act(() => term.select(""));
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
  });

  it("doesn't wait for good on a selection left in a terminal", async () => {
    const { a } = await behind();
    const term = terms.find((t) => t.helper && a.contains(t.helper))!;
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      press(a);
      release(a);
      act(() => term.select("an error"));
      await act(() => vi.advanceTimersByTimeAsync(20_000));
      expect(banner()).toBeInTheDocument();
      await act(() => vi.advanceTimersByTimeAsync(11_000));
      expect(banner()).not.toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("stays as it is when the wait ends during a press, and follows once the press is cancelled", async () => {
    const { a, api } = await behind();
    press(a);
    api.state = { ...api.state, jobs: [calm, { ...asks, status: "working", waitsOnYou: false }], needsYou: [] };
    fireEvent.click(screen.getByRole("checkbox", { name: "Auto" }));
    await waitFor(() => expect(a).not.toHaveAttribute("data-attention"));
    expect(banner()).toBeInTheDocument();
    fireEvent.pointerCancel(window, { pointerId: 1 });
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
  });

  it("doesn't stay stuck when the release never came (a context menu, another app)", async () => {
    const { a } = await behind();
    press(a);
    fireEvent.pointerMove(window, { pointerId: 1, pointerType: "mouse", buttons: 0 });
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
  });
});
