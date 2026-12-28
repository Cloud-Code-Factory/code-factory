import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { State } from "./api";
import { App } from "./App";
import { repo, terminal } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { showView } from "./test/views";

// The dialog closing a terminal opens first, from its window or the Terminals view, and Don't show this again, which
// the config keeps for every device.

const claude = terminal({ id: "t1", name: "widgets-claude-t1", kind: "claude" });
const shell = terminal({ id: "t2", name: "widgets-shell-t2" });
const SKIP = "/api/skip-close-terminal-confirm";

function show(state: Partial<State> = {}) {
  const api = installFakeApi({ repos: [repo("acme/widgets")], terminals: [claude, shell], ...state });
  render(<App />);
  return api;
}

const windowOf = (name: string) => screen.findByRole("article", { name });
const closeIn = (place: HTMLElement, name: string) => fireEvent.click(within(place).getByRole("button", { name: `Close ${name}` }));
const dialog = () => screen.findByRole("dialog", { name: /^Close widgets-/ });
const press = async (name: string) => fireEvent.click(within(await dialog()).getByRole("button", { name }));
const tick = async () => fireEvent.click(within(await dialog()).getByRole("checkbox", { name: "Don't show this again" }));
const posts = (api: FakeApi) => api.calls.filter((c) => c.method === "POST").map((c) => [c.path, c.body]);
const gone = (name: string) => waitFor(() => expect(screen.queryByRole("article", { name })).not.toBeInTheDocument());

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("closing a terminal", () => {
  it("asks first, naming the terminal and what goes with it", async () => {
    const api = show();
    closeIn(await windowOf(claude.name), claude.name);
    const asked = await dialog();
    expect(asked).toHaveAccessibleName(`Close ${claude.name}?`);
    expect(asked).toHaveTextContent("ends it and whatever is running in it");
    expect(asked).toHaveTextContent("worktree and local branch are removed, unless they hold changes or commits that aren't pushed");
    expect(asked).toHaveTextContent("Minimize");
    expect(within(asked).getByRole("checkbox", { name: "Don't show this again" })).not.toBeChecked();
    expect(posts(api)).toEqual([]);
    await press("Close terminal");
    await gone(claude.name);
    expect(posts(api)).toEqual([["/api/terminal/close", { id: "t1" }]]);
  });

  it("says nothing of a worktree for a shell, which has none", async () => {
    show();
    closeIn(await windowOf(shell.name), shell.name);
    expect(await dialog()).not.toHaveTextContent("worktree");
  });

  it("says nothing of Minimize on a phone, which has none", async () => {
    screenWidth(390);
    show();
    fireEvent.click(await screen.findByRole("tab", { name: /Windows/ }));
    fireEvent.click(within(screen.getByRole("main")).getByRole("button", { name: new RegExp(claude.name) }));
    closeIn(await windowOf(claude.name), claude.name);
    expect(await dialog()).not.toHaveTextContent("Minimize");
  });

  it.each([
    ["Cancel", () => press("Cancel")],
    ["Escape", async () => void fireEvent(await dialog(), new Event("cancel", { cancelable: true }))],
  ])("%s leaves it running and saves nothing, even with the box ticked, and the box starts off again", async (_, cancel) => {
    const api = show();
    const win = await windowOf(claude.name);
    closeIn(win, claude.name);
    await tick();
    await cancel();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(win).toBeInTheDocument();
    expect(posts(api)).toEqual([]);
    closeIn(win, claude.name);
    expect(within(await dialog()).getByRole("checkbox")).not.toBeChecked();
  });

  it("asks in the Terminals view too", async () => {
    const api = show();
    closeIn(await showView("Terminals"), claude.name);
    expect(posts(api)).toEqual([]);
    await press("Close terminal");
    await gone(claude.name);
    expect(posts(api)).toEqual([["/api/terminal/close", { id: "t1" }]]);
  });

  it("with Don't show this again saves the choice, closes, and the next one goes without asking", async () => {
    const api = show();
    closeIn(await windowOf(claude.name), claude.name);
    await tick();
    await press("Close terminal");
    await gone(claude.name);
    closeIn(await windowOf(shell.name), shell.name);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await gone(shell.name);
    expect(posts(api)).toEqual([
      [SKIP, { skip: true }],
      ["/api/terminal/close", { id: "t1" }],
      ["/api/terminal/close", { id: "t2" }],
    ]);
  });

  it("without the dialog, a double-click's second click closes no other terminal", async () => {
    const api = show({ skipCloseTerminalConfirm: true });
    const x = (win: HTMLElement, name: string) => within(win).getByRole("button", { name: `Close ${name}` });
    const [first, second] = [x(await windowOf(claude.name), claude.name), x(await windowOf(shell.name), shell.name)];
    fireEvent.click(first, { detail: 1, clientX: 50, clientY: 50 });
    fireEvent.click(second, { detail: 2, clientX: 50, clientY: 50 });
    await gone(claude.name);
    expect(posts(api)).toEqual([["/api/terminal/close", { id: "t1" }]]);
  });

  it("closes even when the choice can't be saved, says why, and asks the next time", async () => {
    const api = show();
    let refuse = () => {};
    api.hold[SKIP] = new Promise<void>((_, reject) => (refuse = () => reject(new TypeError("Failed to fetch"))));
    closeIn(await windowOf(claude.name), claude.name);
    await tick();
    await press("Close terminal");
    await act(async () => refuse());
    await gone(claude.name);
    expect(await screen.findByRole("alert")).toHaveTextContent(/Couldn't save.*Code Factory didn't answer/);
    closeIn(await windowOf(shell.name), shell.name);
    expect(await dialog()).toBeInTheDocument();
  });

  it("a click in the dialog of a small window in Spotlight doesn't make that window big", async () => {
    show();
    const wins = [await windowOf(claude.name), await windowOf(shell.name)];
    fireEvent.click(screen.getByRole("checkbox", { name: "Spotlight" }));
    const small = wins.find((w) => w.dataset.front !== "true")!;
    fireEvent.click(within(small).getByRole("button", { name: /^Close / }));
    const text = within(await dialog()).getByText(/whatever is running/);
    const at = { button: 0, pointerId: 1, clientX: 100, clientY: 100 };
    fireEvent.pointerDown(text, at);
    fireEvent.pointerUp(text, at);
    fireEvent.click(text, at);
    await act(() => new Promise((r) => setTimeout(r, 30))); // a swap comes just after the click
    expect(small).toHaveAttribute("data-front", "false");
  });

  it("a press or double click in the dialog does nothing to the window it was opened from", async () => {
    show();
    const win = await windowOf(claude.name);
    closeIn(win, claude.name);
    const text = within(await dialog()).getByText(/whatever is running/);
    fireEvent.pointerDown(text, { button: 0, clientX: 100, clientY: 100 });
    fireEvent.pointerMove(window, { clientX: 200, clientY: 200 });
    expect(win).not.toHaveAttribute("data-drag");
    fireEvent.pointerUp(window);
    fireEvent.doubleClick(text);
    expect(within(win).getByRole("button", { name: `Maximize ${claude.name}` })).toBeInTheDocument();
  });
});
