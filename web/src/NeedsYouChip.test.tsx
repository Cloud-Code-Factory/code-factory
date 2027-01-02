import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BlankTerminal, Job, NeedsYou } from "./api";
import { App } from "./App";
import { job, repo, terminal } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { refusals } from "./test/refusals";
import { screenWidth } from "./test/screen";
import { needsYouChip, needsYouList, openNeedsYouList } from "./test/views";

// The desktop's Needs you: a chip in the header whose place is kept while nothing waits, and the list it opens. That
// nothing on the page moves as it comes and goes is a browser's to show; jsdom lays nothing out.

const LAYOUT_KEY = "code-factory.desktop.v1";
const calm = job({ id: "j1" });
const asks = job({ id: "j2", status: "needs-you", waitsOnYou: true });
const stuck = job({ id: "j3", status: "merge-stuck", waitsOnYou: true, canMerge: true });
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
const widgets = repo("acme/widgets", { queue: [] });
const readAgain = () => fireEvent.click(screen.getByRole("button", { name: /^(Pause all starting|Resume starting)$/ }));
const chip = () => screen.queryByRole("button", { name: /^\d+ needs? you$/ });
const list = openNeedsYouList;
const win = (name: string) => screen.findByRole("article", { name });
const reason = (w: HTMLElement) => within(w).queryByRole("note", { name: "Why it needs you" });
const button = (w: HTMLElement, name: string | RegExp) => within(w).getByRole("button", { name });

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("the Needs you chip", () => {
  it("counts everything that waits, the window in front included", async () => {
    stack("j1", "j3", "j2");
    installFakeApi({ repos: [], jobs: [calm, asks, stuck], needsYou: [stuckWait, asksWait] });
    open();
    expect(await win(asks.name)).toHaveAttribute("data-front", "true");
    expect(await needsYouChip()).toHaveAccessibleName("2 need you");
  });

  it("says 1 needs you for one, between the machine's figures and the global Pause", async () => {
    installFakeApi({ repos: [], jobs: [asks], needsYou: [asksWait], machine: { cpuPercent: 34, memoryUsedBytes: 2e10, memoryTotalBytes: 3.2e10, pressure: "normal" } });
    open();
    const c = await needsYouChip();
    expect(c).toHaveAccessibleName("1 needs you");
    const after = Node.DOCUMENT_POSITION_FOLLOWING;
    expect(screen.getByRole("status", { name: "Resource use" }).compareDocumentPosition(c) & after).toBeTruthy();
    expect(c.compareDocumentPosition(screen.getByRole("button", { name: "Pause all starting" })) & after).toBeTruthy();
  });

  it("keeps its place, out of sight and reach, while nothing waits", async () => {
    const api = installFakeApi({ repos: [widgets], jobs: [asks], needsYou: [asksWait] });
    open();
    const c = await needsYouChip();
    api.state = { ...api.state, needsYou: [] };
    readAgain();
    await waitFor(() => expect(c).not.toBeVisible());
    expect(c).toBeInTheDocument();
    expect(chip()).not.toBeInTheDocument(); // not in the accessibility tree
  });

  it("isn't there on a phone, the setup screens or the guide", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [asks], needsYou: [asksWait] });
    const phone = open();
    await screen.findByRole("tab", { name: "Overview, 1 needs you" });
    expect(document.querySelector(".needs-chip")).toBeNull();
    phone.unmount();
    screenWidth(1400);
    installFakeApi({ repos: [], config: { status: "missing" }, needsYou: [asksWait] });
    const setup = open();
    await waitFor(() => expect(screen.queryByText("Loading…")).not.toBeInTheDocument());
    expect(document.querySelector(".needs-chip")).toBeNull();
    setup.unmount();
    installFakeApi({ repos: [], jobs: [asks], needsYou: [asksWait] });
    open("/guide");
    await screen.findByRole("link", { name: "Guide", current: "page" });
    expect(document.querySelector(".needs-chip")).toBeNull();
  });

  it("flashes with the window as a wait starts, not for one there when the page opened", async () => {
    const api = installFakeApi({ repos: [widgets], jobs: [asks, stuck], needsYou: [asksWait] });
    open();
    const c = await needsYouChip();
    expect(c).not.toHaveAttribute("data-flash");
    api.state = { ...api.state, needsYou: [asksWait, stuckWait] };
    readAgain();
    await waitFor(() => expect(c).toHaveAttribute("data-flash"));
    expect(await win(stuck.name)).toHaveAttribute("data-flash");
    await waitFor(() => expect(c).not.toHaveAttribute("data-flash"), { timeout: 4000 });
  });

  it("flashes afresh for a wait that starts while it still flashes for another", async () => {
    const api = installFakeApi({ repos: [widgets], jobs: [calm, asks, stuck], needsYou: [] });
    open();
    await win(calm.name);
    api.state = { ...api.state, needsYou: [asksWait] };
    readAgain();
    const c = await needsYouChip();
    await waitFor(() => expect(c).toHaveAttribute("data-flash", "odd"));
    api.state = { ...api.state, needsYou: [asksWait, stuckWait] };
    readAgain();
    await waitFor(() => expect(c).toHaveAttribute("data-flash", "even"));
  });
});

describe("the Needs you chip's list", () => {
  it("opens at a click, even for one, and closes at the chip, Escape or a click outside", async () => {
    installFakeApi({ repos: [], jobs: [asks], needsYou: [asksWait] });
    open();
    const c = await needsYouChip();
    expect(list()).not.toBeInTheDocument();
    fireEvent.click(c);
    expect(list()).toBeInTheDocument();
    fireEvent.click(c);
    expect(list()).not.toBeInTheDocument();
    fireEvent.click(c);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(list()).not.toBeInTheDocument();
    expect(c).toHaveFocus();
    fireEvent.click(c);
    fireEvent.pointerDown(await win(asks.name));
    expect(list()).not.toBeInTheDocument();
  });

  it("has a row each in the server's order, with why, the note, and Show window but for the window in front", async () => {
    stack("j1", "term:t7", "j3", "j2");
    installFakeApi({ repos: [], jobs: [calm, asks, stuck], terminals: [claude], needsYou: [stuckWait, trustWait, asksWait] });
    open();
    const rows = within(await needsYouList()).getAllByRole("listitem");
    expect(rows).toHaveLength(3);
    expect(rows[0]).toHaveTextContent(/widgets-spec-3.*#3.*acme\/widgets.*checks still fail Three rounds were tried\./);
    expect(rows[1]).toHaveTextContent(/the folder-trust check Trusting it covers the whole repository\./);
    expect(rows[2]).toHaveTextContent("asks a question");
    expect(button(rows[0]!, `Show window ${stuck.name}`)).toBeInTheDocument();
    expect(button(rows[0]!, `Merge ${stuck.name}`)).toBeInTheDocument();
    expect(button(rows[1]!, `Show window ${claude.name}`)).toBeInTheDocument();
    expect(within(rows[2]!).queryByRole("button")).not.toBeInTheDocument();
  });

  it("closes at Show window, which brings the window forward with the keyboard", async () => {
    stack("j2", "j1");
    installFakeApi({ repos: [], jobs: [calm, asks], needsYou: [asksWait] });
    open();
    const w = await win(asks.name);
    fireEvent.click(button(await needsYouList(), `Show window ${asks.name}`));
    expect(list()).not.toBeInTheDocument();
    expect(w).toHaveAttribute("data-front", "true");
    await waitFor(() => expect(w).toContainElement(document.activeElement as HTMLElement));
  });

  it("closes when the last entry goes, and doesn't open by itself for the next", async () => {
    const api = installFakeApi({ repos: [widgets], jobs: [asks], needsYou: [asksWait] });
    open();
    await needsYouList();
    api.state = { ...api.state, needsYou: [] };
    readAgain();
    await waitFor(() => expect(list()).not.toBeInTheDocument());
    api.state = { ...api.state, needsYou: [asksWait] };
    readAgain();
    await needsYouChip();
    expect(list()).not.toBeInTheDocument();
  });

  it("says why a click in it was refused, there while it's open, else on the page", async () => {
    const api = installFakeApi({ repos: [], jobs: [stuck], needsYou: [stuckWait] });
    api.mergeRefusal = refusals.mergeNotWaiting;
    open();
    const l = await needsYouList();
    fireEvent.click(button(l, `Merge ${stuck.name}`));
    expect(await within(l).findByRole("alert")).toHaveTextContent(refusals.mergeNotWaiting.error);
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    await waitFor(() => expect(button(l, `Merge ${stuck.name}`)).toBeEnabled());
    fireEvent.click(button(l, `Merge ${stuck.name}`));
    fireEvent.keyDown(document, { key: "Escape" });
    expect(await within(screen.getByRole("main")).findByRole("alert")).toHaveTextContent(refusals.mergeNotWaiting.error);
  });
});

describe("a click in the Needs you chip's list", () => {
  it("keeps a refusal on the page when the last entry goes as it comes", async () => {
    const api = installFakeApi({ repos: [], jobs: [stuck], needsYou: [stuckWait] });
    api.mergeRefusal = refusals.mergeNotWaiting;
    open();
    const l = await needsYouList();
    api.state = { ...api.state, needsYou: [] };
    fireEvent.click(button(l, `Merge ${stuck.name}`));
    await waitFor(() => expect(list()).not.toBeInTheDocument());
    expect(await within(screen.getByRole("main")).findByRole("alert")).toHaveTextContent(refusals.mergeNotWaiting.error);
  });

  it("does nothing as a double-click's second click, which can land on the next row", async () => {
    const api = installFakeApi({ repos: [], jobs: [stuck], needsYou: [stuckWait] });
    api.mergeRefusal = refusals.mergeNotWaiting;
    open();
    const l = await needsYouList();
    fireEvent.click(button(l, `Merge ${stuck.name}`), { detail: 2 });
    expect(button(l, `Merge ${stuck.name}`)).toBeEnabled();
    fireEvent.click(button(l, `Merge ${stuck.name}`), { detail: 1 });
    expect(button(l, `Merge ${stuck.name}`)).toBeDisabled();
    await within(l).findByRole("alert");
  });
});

describe("the Needs you chip's list, closed", () => {
  it("passes a refusal it showed to the page", async () => {
    const api = installFakeApi({ repos: [], jobs: [stuck], needsYou: [stuckWait] });
    api.mergeRefusal = refusals.mergeNotWaiting;
    open();
    const l = await needsYouList();
    fireEvent.click(button(l, `Merge ${stuck.name}`));
    await within(l).findByRole("alert");
    fireEvent.pointerDown(await win(stuck.name));
    expect(list()).not.toBeInTheDocument();
    expect(await within(screen.getByRole("main")).findByRole("alert")).toHaveTextContent(refusals.mergeNotWaiting.error);
  });

  it("keeps a click that still runs, so it can't be made again", async () => {
    installFakeApi({ repos: [], jobs: [stuck], needsYou: [stuckWait] });
    open();
    const l = await needsYouList();
    fireEvent.click(button(l, `Merge ${stuck.name}`));
    fireEvent.keyDown(document, { key: "Escape" });
    fireEvent.click(screen.getByRole("button", { name: "1 needs you" }));
    expect(button(list()!, `Merge ${stuck.name}`)).toBeDisabled();
  });

  it("goes when a window goes full, however it did, and isn't open again after", async () => {
    installFakeApi({ repos: [], jobs: [calm, asks], needsYou: [asksWait] });
    open();
    await needsYouList();
    act(() => {
      window.location.hash = "#/job/j1";
    });
    await waitFor(() => expect(list()).not.toBeInTheDocument());
    act(() => {
      window.location.hash = "#/";
    });
    const w = await win(calm.name);
    await waitFor(() => expect(w).not.toHaveAttribute("data-full"));
    expect(list()).not.toBeInTheDocument();
  });

  it("swallows a double-click's second click on Show window, but not a click elsewhere", async () => {
    stack("j2", "j1");
    installFakeApi({ repos: [], jobs: [calm, asks], needsYou: [asksWait] });
    open();
    const under = await win(calm.name);
    fireEvent.click(button(await needsYouList(), `Show window ${asks.name}`), { detail: 1, clientX: 300, clientY: 200 });
    const seen = vi.fn();
    under.addEventListener("click", seen);
    fireEvent.click(under, { detail: 2, clientX: 301, clientY: 200 });
    expect(seen).not.toHaveBeenCalled();
    fireEvent.click(under, { detail: 1, clientX: 600, clientY: 500 });
    expect(seen).toHaveBeenCalledTimes(1);
  });
});

describe("rows that just moved in the Needs you chip's list", () => {
  it("take no click from the pointer until a moment later", async () => {
    const api = installFakeApi({ repos: [widgets], jobs: [asks, stuck], needsYou: [asksWait, stuckWait] });
    api.mergeRefusal = refusals.mergeNotWaiting;
    open();
    const l = await needsYouList();
    api.state = { ...api.state, needsYou: [stuckWait] };
    readAgain();
    await waitFor(() => expect(within(l).getAllByRole("listitem")).toHaveLength(1));
    fireEvent.click(button(l, `Merge ${stuck.name}`), { detail: 1 });
    expect(button(l, `Merge ${stuck.name}`)).toBeEnabled();
    const now = performance.now();
    vi.spyOn(performance, "now").mockReturnValue(now + 600);
    fireEvent.click(button(l, `Merge ${stuck.name}`), { detail: 1 });
    expect(button(l, `Merge ${stuck.name}`)).toBeDisabled();
    await within(l).findByRole("alert");
  });
});

describe("why a window waits", () => {
  it("is in the title bar at full window, on one line with the whole in its tooltip, and not on the desktop", async () => {
    stack("j1", "j3");
    installFakeApi({ repos: [], jobs: [calm, stuck], needsYou: [stuckWait] });
    open();
    const w = await win(stuck.name);
    expect(reason(w)).not.toBeInTheDocument();
    act(() => {
      window.location.hash = "#/job/j3";
    });
    await waitFor(() => expect(w).toHaveAttribute("data-full"));
    const text = "checks still fail Three rounds were tried.";
    expect(reason(w)).toHaveTextContent(text);
    expect(reason(w)).toHaveAttribute("title", text);
    expect(w.querySelector("header")).toContainElement(reason(w));
    expect(w.querySelector("[data-badge]")!.compareDocumentPosition(reason(w)!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("isn't in a phone's title bar", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [asks], needsYou: [asksWait] });
    open("/job/j2");
    const w = await win(asks.name);
    expect(w).toHaveAttribute("data-phone");
    expect(reason(w)).not.toBeInTheDocument();
  });
});
