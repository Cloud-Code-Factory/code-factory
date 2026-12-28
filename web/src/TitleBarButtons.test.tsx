import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { State } from "./api";
import { App } from "./App";
import { job, repo, terminal } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";

// The buttons of a window's title bar that end what it shows: a terminal's Close, an X at the far right, and a job's
// Stop, a hand where its word was. How big they are and how they look is in ConsoleLayout.test.ts and checked by eye.

const working = job({ id: "j1", numbers: [1], canMerge: true });
const shell = terminal({ id: "t1" });
const triage = terminal({ id: "t2", name: "widgets-triage-9", kind: "claude", issue: 9 });
const review = terminal({ id: "t3", name: "widgets-review-52", kind: "claude", pullRequest: 52, canMerge: true });
const terminals = [shell, triage, review];

function show(state: Partial<State> = {}) {
  const api = installFakeApi({ repos: [repo("acme/widgets")], jobs: [working], terminals, ...state });
  render(<App />);
  return api;
}

const windowOf = (name: string) => screen.findByRole("article", { name });
const bar = (win: HTMLElement) => win.querySelector<HTMLElement>("header.win-title")!;
const names = (win: HTMLElement) =>
  within(bar(win))
    .getAllByRole("button")
    .map((b) => b.getAttribute("aria-label"));
const inBar = (win: HTMLElement, name: string) => within(bar(win)).getByRole("button", { name });

async function onPhone(name: string) {
  screenWidth(390);
  show();
  fireEvent.click(await screen.findByRole("tab", { name: /Windows/ }));
  fireEvent.click(within(screen.getByRole("main")).getByRole("button", { name: new RegExp(name) }));
  return windowOf(name);
}

// An icon button: no word, its action in its tooltip, and the icon hidden from a screen reader.
function expectIcon(button: HTMLElement, tooltip: string) {
  expect(button).toHaveTextContent("");
  expect(button).toHaveAttribute("title", tooltip);
  expect(button.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
}

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("a terminal's Close", () => {
  it.each(terminals.map((t) => t.name))("is an X, the last control on the desktop, maximized and at full window: %s", async (name) => {
    show();
    const win = await windowOf(name);
    expect(names(win).slice(-4)).toEqual([`Minimize ${name}`, `Maximize ${name}`, `${name} full window`, `Close ${name}`]);
    expectIcon(inBar(win, `Close ${name}`), "Close");
    fireEvent.click(inBar(win, `Maximize ${name}`));
    expect(names(win).slice(-4)).toEqual([`Minimize ${name}`, `Restore ${name}`, `${name} full window`, `Close ${name}`]);
    fireEvent.click(inBar(win, `${name} full window`));
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    expect(names(win).slice(-2)).toEqual(["Exit full window, back to the desktop", `Close ${name}`]);
  });

  it.each(terminals.map((t) => t.name))("is an X, the last control on a phone: %s", async (name) => {
    const win = await onPhone(name);
    expect(names(win)[0]).toBe("Back to the windows");
    expect(names(win).at(-1)).toBe(`Close ${name}`);
    expectIcon(inBar(win, `Close ${name}`), "Close");
    expect(bar(win).lastElementChild).toBe(inBar(win, `Close ${name}`));
  });

  it("once confirmed ends the terminal, keeping its X, disabled and saying Closing…, while the call runs", async () => {
    const api = show();
    let release = () => {};
    api.hold["/api/terminal/close"] = new Promise<void>((done) => (release = done));
    const button = inBar(await windowOf(shell.name), `Close ${shell.name}`);
    fireEvent.click(button);
    fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Close terminal" }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(button).toBeDisabled();
    expect(button).toHaveAttribute("aria-busy", "true");
    expectIcon(button, "Closing…");
    await act(async () => release());
    await waitFor(() => expect(screen.queryByRole("article", { name: shell.name })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal/close", token: FAKE_TOKEN, body: { id: "t1" } });
  });

  it.each(["the desktop", "full window", "a phone"])("shows why its call failed before the X, which stays last, on %s", async (where) => {
    if (where === "a phone") screenWidth(390);
    const api = show();
    if (where === "a phone") {
      fireEvent.click(await screen.findByRole("tab", { name: /Windows/ }));
      fireEvent.click(within(screen.getByRole("main")).getByRole("button", { name: new RegExp(shell.name) }));
    }
    const win = await windowOf(shell.name);
    if (where === "full window") fireEvent.click(inBar(win, `${shell.name} full window`));
    let refuse = () => {};
    api.hold["/api/terminal/close"] = new Promise<void>((_, reject) => (refuse = () => reject(new TypeError("Failed to fetch"))));
    fireEvent.click(inBar(win, `Close ${shell.name}`));
    fireEvent.click(screen.getByRole("button", { name: "Close terminal" }));
    await act(async () => refuse());
    const reason = await within(bar(win)).findByRole("alert");
    expect(reason).toHaveTextContent("Code Factory didn't answer. Try again in a moment.");
    expect(reason).toHaveAttribute("title", "Code Factory didn't answer. Try again in a moment."); // in full, where the bar cuts it short
    expect(bar(win).lastElementChild).toBe(inBar(win, `Close ${shell.name}`));
  });
});

describe("the X of a tmux window Code Factory doesn't own", () => {
  it("is last and looks as a terminal's does, and its tooltip says the tmux window stays", async () => {
    show({ unknownWindows: [{ id: "@7", name: "by-hand", dead: false }] });
    fireEvent.click(await screen.findByRole("button", { name: "by-hand, not open" }));
    const win = await windowOf("by-hand");
    const own = inBar(await windowOf(shell.name), `Close ${shell.name}`);
    const x = inBar(win, "Close by-hand");
    expect(names(win).at(-1)).toBe("Close by-hand");
    expectIcon(x, "Close (the tmux window stays)");
    expect(x.className).toBe(own.className);
    expect(x.innerHTML).toBe(own.innerHTML);
  });

  it("closes only the view, without asking", async () => {
    const api = show({ unknownWindows: [{ id: "@7", name: "by-hand", dead: false }] });
    fireEvent.click(await screen.findByRole("button", { name: "by-hand, not open" }));
    fireEvent.click(inBar(await windowOf("by-hand"), "Close by-hand"));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("article", { name: "by-hand" })).not.toBeInTheDocument());
    expect(api.calls.filter((c) => c.method !== "GET")).toEqual([]);
  });
});

describe("a job's Stop", () => {
  it("is a hand after the job's other actions on the desktop and at full window, and the window has no X", async () => {
    show();
    const { name } = working;
    const win = await windowOf(name);
    expect(names(win)).toEqual([`Merge ${name}`, `Stop ${name}`, `Minimize ${name}`, `Maximize ${name}`, `${name} full window`]);
    expectIcon(inBar(win, `Stop ${name}`), "Stop");
    fireEvent.click(inBar(win, `${name} full window`));
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    expect(names(win)).toEqual([`Merge ${name}`, `Stop ${name}`, "Exit full window, back to the desktop"]);
    expectIcon(inBar(win, `Stop ${name}`), "Stop");
  });

  it("is a hand on a phone, and stops the job", async () => {
    const { name } = working;
    const win = await onPhone(name);
    expect(names(win)).toEqual(["Back to the windows", `Merge ${name}`, `Stop ${name}`]);
    expectIcon(inBar(win, `Stop ${name}`), "Stop");
    fireEvent.click(inBar(win, `Stop ${name}`)); // without asking
    await waitFor(() => expect(screen.queryByRole("article", { name })).not.toBeInTheDocument());
  });

  it("is the same hand in the Terminals view", async () => {
    show();
    const inWindow = inBar(await windowOf(working.name), `Stop ${working.name}`);
    fireEvent.click(await screen.findByRole("button", { name: /^Terminals/ }));
    const all = screen.getAllByRole("button", { name: `Stop ${working.name}` });
    expect(all).toHaveLength(2);
    for (const b of all) expect(b.innerHTML).toBe(inWindow.innerHTML);
  });
});

describe("pressing either button", () => {
  it.each([
    [working.name, `Stop ${working.name}`],
    [shell.name, `Close ${shell.name}`],
  ])("doesn't drag or maximize %s's window, on the icon itself too", async (window_, name) => {
    show();
    const win = await windowOf(window_);
    const was = win.getAttribute("style");
    const icon = inBar(win, name).querySelector("svg")!;
    fireEvent.pointerDown(icon, { button: 0, clientX: 100, clientY: 10 });
    fireEvent.pointerMove(window, { clientX: 200, clientY: 90 });
    expect(win).not.toHaveAttribute("data-drag");
    fireEvent.pointerUp(window);
    fireEvent.doubleClick(icon);
    expect(within(bar(win)).getByRole("button", { name: `Maximize ${window_}` })).toBeInTheDocument();
    for (const at of ["left", "top", "width", "height"]) expect(was).toContain(`${at}: ${win.style.getPropertyValue(at)}`);
  });
});
