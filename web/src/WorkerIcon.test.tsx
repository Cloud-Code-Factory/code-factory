import { readFileSync } from "node:fs";
import { join } from "node:path";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { State } from "./api";
import { App } from "./App";
import { unownedKey } from "./JobWindow";
import { job, terminal } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { showView } from "./test/views";

// The icon before the name of each window, running job and Terminals view row on a worker (WorkerIcon.tsx), a cloud or a
// server by the worker's kind, and none on the Mac. The wall display's is in display/WallDisplay.test.tsx.

const LAYOUT_KEY = "code-factory.desktop.v1";

// One of each kind of window, on the worker given or on the Mac.
const each = (worker?: string) => ({
  job: job({ id: "j1", name: "the-job", title: "Gift cards", worker }),
  shell: terminal({ id: "t1", name: "the-shell", kind: "shell", worker }),
  claude: terminal({ id: "t2", name: "the-claude", kind: "claude", worker }),
  unowned: { id: "@7", name: "by-hand", dead: false, worker },
});
type Each = ReturnType<typeof each>;
const stateOf = (e: Each): Partial<State> => ({ repos: [], jobs: [e.job], terminals: [e.shell, e.claude], unknownWindows: [e.unowned] });
const NAMES = ["the-job", "the-shell", "the-claude", "by-hand"];
const RUNS = "Runs on your worker mini";
// The config's workers; "gone" is in none of these tests' configs.
const WORKERS: State["workerHealth"] = [{ worker: "mini", kind: "own", health: "ok" }, { worker: "nimbus", kind: "cloud", health: "ok" }];
const KINDS = [
  { worker: "nimbus", drawing: "cloud", runs: "Runs on the cloud worker nimbus" },
  { worker: "mini", drawing: "server", runs: RUNS },
  { worker: "gone", drawing: "server", runs: "Runs on the worker gone" },
];

// open renders the console; opened says whether the unowned tmux window is on the desktop.
function open(state: Partial<State>, opened?: string) {
  if (opened) window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ wins: {}, opened: [opened] }));
  const api = installFakeApi({ workerHealth: WORKERS, ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return api;
}

const icon = (el: Element) => el.querySelector<HTMLElement>(".runs-on");
const windowOf = (name: string) => screen.findByRole("article", { name: new RegExp(`^${name}`) });
const titleBar = (win: HTMLElement) => win.querySelector<HTMLElement>("header.win-title")!;
const task = async (name: string) => within(await screen.findByRole("toolbar", { name: "Windows" })).findByRole("button", { name: new RegExp(`^${name}`) });
const row = async (name: string) => within(await screen.findByRole("list", { name: "Windows" })).findByRole("button", { name: new RegExp(name) });
// before is whether a comes before b in the page.
const before = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
const toWindows = async () => fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("the worker icon on the desktop", () => {
  it.each(KINDS)("is a $drawing before the name in the title bar and on the taskbar button of each window on $worker", async ({ worker, drawing, runs }) => {
    const e = each(worker);
    open(stateOf(e), unownedKey(e.unowned));
    for (const name of NAMES) {
      const bar = titleBar(await windowOf(name));
      expect(bar.firstElementChild).toBe(icon(bar));
      expect(icon(bar)).toHaveAttribute("data-icon", drawing);
      expect(icon(bar)).toHaveAttribute("title", runs);
      expect(before(icon(bar)!, bar.querySelector(".win-name")!)).toBe(true);
      const button = await task(name);
      expect(button.firstElementChild).toBe(icon(button));
      expect(icon(button)).toHaveAttribute("data-icon", drawing);
      expect(icon(button)).not.toHaveAttribute("title"); // the button's own tooltip names the worker
      expect(icon(button)).toHaveAttribute("aria-hidden", "true");
    }
  });

  it("is on nothing on the Mac", async () => {
    const e = each();
    open(stateOf(e), unownedKey(e.unowned));
    for (const name of NAMES) {
      expect(icon(await windowOf(name))).toBeNull();
      expect(icon(await task(name))).toBeNull();
    }
  });

  it("is on the taskbar button of an unowned tmux window that isn't open", async () => {
    open({ repos: [], unknownWindows: [each("mini").unowned, { id: "@8", name: "here", dead: false }] });
    const there = await task("by-hand");
    expect(there).toHaveAccessibleName("by-hand on mini, not open");
    expect(icon(there)).not.toBeNull();
    expect(icon(await task("here"))).toBeNull();
  });

  it.each(KINDS)("is said to a screen reader only where the worker isn't: an unowned window's title bar ($worker)", async ({ worker, runs }) => {
    const e = each(worker);
    open(stateOf(e), unownedKey(e.unowned));
    expect(within(titleBar(await windowOf("by-hand"))).getByRole("img", { name: runs })).toBe(icon(await windowOf("by-hand")));
    for (const name of NAMES.slice(0, 3)) {
      const bar = titleBar(await windowOf(name));
      expect(icon(bar)).toHaveAttribute("aria-hidden", "true");
      expect(bar).toHaveTextContent(`on ${worker}`);
    }
  });

  it("stays while the window is maximized, minimized and at full window, and while its worker can't be reached", async () => {
    open({ repos: [], jobs: [job({ id: "j1", name: "the-job", worker: "mini", unreachable: "2026-12-19T10:00:00Z" })] });
    const win = await windowOf("the-job");
    expect(titleBar(win)).toHaveTextContent("worker unreachable");
    fireEvent.click(within(win).getByRole("button", { name: "Maximize the-job" }));
    expect(icon(titleBar(win))).not.toBeNull();
    fireEvent.click(within(win).getByRole("button", { name: "Minimize the-job" }));
    expect(icon(await task("the-job on mini, minimized"))).not.toBeNull();
    fireEvent.click(await task("the-job"));
    fireEvent.click(within(await windowOf("the-job")).getByRole("button", { name: "the-job full window" }));
    await waitFor(async () => expect(await windowOf("the-job")).toHaveAttribute("data-full", "true"));
    expect(icon(titleBar(await windowOf("the-job")))).not.toBeNull();
  });

  it("is on no title bar on the Mac maximized or at full window either", async () => {
    open({ repos: [], jobs: [each().job] });
    const win = await windowOf("the-job");
    fireEvent.click(within(win).getByRole("button", { name: "Maximize the-job" }));
    expect(within(win).getByRole("button", { name: "Restore the-job" })).toBeInTheDocument();
    expect(icon(titleBar(win))).toBeNull();
    fireEvent.click(within(win).getByRole("button", { name: "the-job full window" }));
    await waitFor(async () => expect(await windowOf("the-job")).toHaveAttribute("data-full", "true"));
    expect(icon(titleBar(await windowOf("the-job")))).toBeNull();
  });

  it("drags the window and maximizes it on a double-click, as the name does", async () => {
    window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ wins: { j1: { x: 100, y: 100, w: 500, h: 300, z: 1, used: 1 } }, opened: [] }));
    open({ repos: [], jobs: [each("mini").job] });
    const win = await windowOf("the-job");
    const drawing = icon(win)!.querySelector("path")!;
    await waitFor(() => expect(win.style.left).toBe("100px"));
    fireEvent.pointerDown(drawing, { button: 0, pointerId: 1, clientX: 110, clientY: 110 });
    fireEvent.pointerMove(window, { pointerId: 1, clientX: 160, clientY: 150 });
    fireEvent.pointerUp(window, { pointerId: 1, clientX: 160, clientY: 150 });
    expect([win.style.left, win.style.top]).toEqual(["150px", "140px"]);
    fireEvent.doubleClick(drawing);
    expect(await within(win).findByRole("button", { name: "Restore the-job" })).toBeInTheDocument();
  });
});

describe("the worker icon on a phone", () => {
  beforeEach(() => void screenWidth(390));

  it.each(KINDS.flatMap((k) => [true, false].map((isOpen) => ({ ...k, isOpen }))))("is a $drawing on the Windows list's row of each window on $worker, and says the worker on an unowned one (open: $isOpen)", async ({ worker, drawing, runs, isOpen }) => {
    const e = each(worker);
    open(stateOf(e), isOpen ? unownedKey(e.unowned) : undefined);
    await toWindows();
    for (const name of NAMES) {
      expect((await row(name)).querySelector(".win-row-name")!.firstElementChild).toBe(icon(await row(name)));
      expect(icon(await row(name))).toHaveAttribute("data-icon", drawing);
    }
    for (const name of NAMES.slice(0, 3)) {
      expect(icon(await row(name))).toHaveAttribute("aria-hidden", "true");
      expect(await row(name)).toHaveTextContent(`on ${worker}`);
    }
    const unowned = await row("by-hand");
    expect(within(unowned).getByRole("img", { name: runs })).toBeInTheDocument();
    expect(unowned).not.toHaveTextContent(worker);
  });

  it.each([true, false])("is on no row of a window on the Mac (an unowned one open: %s)", async (isOpen) => {
    const e = each();
    open(stateOf(e), isOpen ? unownedKey(e.unowned) : undefined);
    await toWindows();
    for (const name of NAMES) expect(icon(await row(name))).toBeNull();
  });

  it.each(["mini", undefined])("is on the row of a job whose window closed, and of a terminal that waits with none, on a worker alone (%s)", async (worker) => {
    const e = each(worker);
    const waits = { terminal: "t2", name: "the-claude", repo: e.claude.repo, why: "asks a question" };
    open({ repos: [], jobs: [e.job], terminals: [{ ...e.claude, waitKind: "question" }], needsYou: [waits] });
    await toWindows();
    for (const name of ["the-job", "the-claude"]) {
      fireEvent.click(await row(name));
      await windowOf(name);
      await waitFor(() => expect(sockets.length).toBeGreaterThan(0));
      act(() => sockets.at(-1)!.socket.onclose?.({ code: 4000 }));
      await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
      expect(!!icon(await row(name))).toBe(!!worker);
    }
  });

  it("comes after the back button in the open window's title bar", async () => {
    open(stateOf(each("mini")));
    await toWindows();
    fireEvent.click(await row("the-job"));
    const bar = titleBar(await windowOf("the-job"));
    expect(bar.children[0]).toHaveClass("win-back");
    expect(bar.children[1]).toBe(icon(bar));
    expect(bar.children[2]).toHaveClass("win-heading");
  });

  it("isn't in the title bar of an open window on the Mac", async () => {
    open(stateOf(each()));
    await toWindows();
    fireEvent.click(await row("the-job"));
    const bar = titleBar(await windowOf("the-job"));
    expect(bar.children[0]).toHaveClass("win-back");
    expect(icon(bar)).toBeNull();
  });

  it.each(KINDS)("is a $drawing before the title in Overview's Running now, for a job on $worker", async ({ worker, drawing, runs }) => {
    open({ repos: [], jobs: [each(worker).job, job({ id: "j2", title: "Saved carts" })] });
    const items = within(await screen.findByRole("region", { name: "Running now" })).getAllByRole("listitem");
    expect(items[0]!.querySelector(".overview-title")!.firstElementChild).toBe(icon(items[0]!));
    expect(icon(items[0]!)).toHaveAttribute("data-icon", drawing);
    expect(icon(items[0]!)).toHaveAttribute("title", runs);
    expect(items[0]).toHaveTextContent(`on ${worker}`);
    expect(icon(items[1]!)).toBeNull();
  });
});

describe("the worker icon in the side panel's Terminals view", () => {
  // Each row's name, with the icon in it: a live job, a finished one, the blank terminals and the unowned tmux window.
  const names = async (worker?: string) => {
    const e = each(worker);
    open({ ...stateOf(e), jobs: [e.job, job({ id: "j2", name: "the-finished", live: false, status: "merged", worker })] });
    const view = await showView("Terminals");
    return [...NAMES, "the-finished"].map((name) => within(view).getByTitle(name));
  };

  it.each(KINDS)("is a $drawing before the name of what runs on $worker, whose name stays below", async ({ worker, drawing, runs }) => {
    for (const name of await names(worker)) {
      expect(name.firstElementChild).toBe(icon(name));
      expect(name.firstChild).toBe(icon(name));
      expect(icon(name)).toHaveAttribute("data-icon", drawing);
      expect(icon(name)).toHaveAttribute("title", runs);
      expect(icon(name)).toHaveAttribute("aria-hidden", "true"); // the row names the worker
      expect(name.closest("li")).toHaveTextContent(`on ${worker}`);
    }
  });

  it("is on no row on the Mac", async () => {
    for (const name of await names()) expect(icon(name)).toBeNull();
  });
});

// jsdom lays nothing out, so this reads the stylesheets, as ConsoleLayout.test.ts does.
describe("the worker icon's look", () => {
  const css = (file: string) => readFileSync(join(import.meta.dirname, file), "utf8");

  it("lies over a row's tap area, so that its tooltip shows", () => {
    expect(css("console.css")).toMatch(/\n\.win-row \.runs-on \{[^}]*position: relative;[^}]*z-index: 1;/);
  });

  it("is whole when space is short: it never shrinks, and the name is what is cut", () => {
    expect(css("console.css")).toMatch(/\n\.runs-on \{[^}]*flex: none;/);
    for (const name of [".win-name", ".win-row-name", ".task-label", ".run-name", ".other-name"]) {
      expect(css("console.css")).toMatch(new RegExp(`\\n\\${name} \\{[^}]*text-overflow: ellipsis;`));
    }
  });
});
