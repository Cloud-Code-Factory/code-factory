import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BlankTerminal, Job, NeedsYou } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets, terms } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { jobRows } from "./test/views";
import { job, repo as repoOf } from "./test/builders";
import { remote as remoteOf, terminal } from "./test/builders";

// The console on a phone: at 900px and below, a bottom tab bar with Overview (overview/Overview.test.tsx), where the console
// opens, Repos (the side panel's Repos view: the queue and Start) and Windows (a list of every window, needs-you first). A row opens its window full screen, the console's
// header out of reach behind it, with a back chevron; Back, browser Back and a reload behave as on a phone app.

const LAYOUT_KEY = "code-factory.desktop.v1";

const one = job({ id: "j1", worker: "mini" });
const two = job({ id: "j2", status: "needs-you", waitsOnYou: true });
const waits = (j: Job): NeedsYou => ({ job: j.id, name: j.name, repo: j.repo, why: "asks a question" });
const shell = terminal({ id: "t1", repo: "acme/gadgets", name: "gadgets-shell-1" });

function openLink(route = "") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route ? `&${route}` : ""}`);
}

const list = () => screen.findByRole("list", { name: "Windows" });
const rows = async () => within(await list()).getAllByRole("button");
const windowsTab = () => screen.getByRole("tab", { name: /^Windows/ });
const overviewTab = () => screen.getByRole("tab", { name: /^Overview/ });
const reposTab = () => screen.getByRole("tab", { name: "Repos" });
// toWindows and toRepos tap their tab: the console opens on Overview.
const toRepos = async () => fireEvent.click(await screen.findByRole("tab", { name: "Repos" }));
const toWindows = async () => fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
const sidePanel = () => document.querySelector("aside.side");
// The console's own header (a window's title bar is a header too).
const topHeader = () => document.querySelector("header.top");
// Behind a window full screen the header stays in the page, inert: no focus, taps or screen reader reach it.
const headerInReach = () => {
  expect(topHeader()).toBeInTheDocument();
  expect(topHeader()).not.toHaveAttribute("inert");
};
const headerOutOfReach = () => {
  expect(topHeader()).toBeVisible(); // still drawn: not display: none, which iOS would have to draw anew
  expect(topHeader()).toHaveAttribute("inert");
};
// atList says the address is the list's: the desktop's route, or the bare page Back returns to.
const atList = () => expect(["", "#/"]).toContain(window.location.hash);

// scrolled makes the page say it's scrolled this far down, and records where it's told to scroll to.
function scrolled(y: number) {
  Object.defineProperty(window, "scrollY", { value: y, configurable: true, writable: true });
  const to = vi.fn();
  vi.stubGlobal("scrollTo", to);
  return to;
}

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => {
  Object.defineProperty(window, "scrollY", { value: 0, configurable: true, writable: true });
  Reflect.deleteProperty(window, "visualViewport");
});

describe("the console on a phone: the Windows list", () => {
  it("lists every open window, needs-you first, each row with its repo, status, worker and a chevron, and no terminals", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [one, two], terminals: [shell], needsYou: [waits(two)] });
    openLink();
    render(<App />);
    await toWindows();
    const r = await rows();
    expect(r.map((x) => within(x).getByText(/-(spec|shell)-\d$/).textContent)).toEqual(["widgets-spec-2", "gadgets-shell-1", "widgets-spec-1"]);
    expect(r[0]).toHaveTextContent("acme/widgets");
    expect(r[0]).toHaveTextContent("needs you");
    expect(r[0]).toHaveAttribute("data-attention", "true");
    expect(r[1]).toHaveTextContent("acme/gadgets");
    expect(r[1]).toHaveTextContent("shell");
    expect(r[2]).toHaveTextContent("working");
    expect(r[2]).toHaveTextContent("on mini");
    for (const row of r) expect(row.querySelector(".chevron")).not.toBeNull();
    // no stacked terminals, no taskbar, and Needs you is the list's order, not a section of its own
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(sockets).toHaveLength(0);
    expect(screen.queryByRole("toolbar", { name: "Windows" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Needs you" })).not.toBeInTheDocument();
    expect(windowsTab()).toHaveAttribute("aria-selected", "true");
  });

  it("badges the Overview tab, not Windows, with how many windows wait on you, following them as they start and stop waiting", async () => {
    screenWidth(390);
    const api = installFakeApi({ repos: [], jobs: [one, two], needsYou: [waits(two)] });
    openLink();
    render(<App />);
    await toWindows();
    await list();
    expect(within(overviewTab()).getByText("1")).toBeInTheDocument();
    expect(overviewTab()).toHaveAccessibleName("Overview, 1 needs you");
    expect(windowsTab()).toHaveAccessibleName("Windows");

    api.state = { ...api.state, jobs: [{ ...one, status: "needs-you", waitsOnYou: true }, two], needsYou: [waits(one), waits(two)] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" }));
    await waitFor(() => expect(within(overviewTab()).getByText("2")).toBeInTheDocument());

    api.state = { ...api.state, jobs: [one, { ...two, status: "working", waitsOnYou: false }], needsYou: [] };
    fireEvent.click(screen.getByRole("button", { name: "Resume starting" }));
    await waitFor(() => expect(overviewTab()).toHaveAccessibleName("Overview"));
    expect(overviewTab().querySelector(".tab-badge")).toBeNull();
  });

  it("lists, and badges, a job that needs you after its window ended, with why, and reopens its window at a tap", async () => {
    screenWidth(390);
    const note = "trusting covers the whole repository";
    installFakeApi({ repos: [], jobs: [one, two], needsYou: [{ ...waits(two), note }] });
    openLink();
    render(<App />);
    await toWindows();
    fireEvent.click((await rows())[0]!);
    await screen.findByRole("article", { name: "widgets-spec-2" });
    const s = sockets.find((x) => x.job === "j2")!.socket;
    act(() => s.onclose?.({ code: 4000 }));
    // its window gone, the job still needs you: its row stays, first, with why and the note, and counts in the badge
    await list();
    await waitFor(atList);
    const r = await rows();
    expect(r.map((x) => within(x).getByText(/-spec-\d$/).textContent)).toEqual(["widgets-spec-2", "widgets-spec-1"]);
    expect(r[0]).toHaveAttribute("data-attention", "true");
    expect(r[0]).toHaveTextContent("acme/widgets");
    expect(r[0]).toHaveTextContent("needs you");
    expect(r[0]).toHaveTextContent("asks a question");
    expect(r[0]).toHaveTextContent(note);
    expect(overviewTab()).toHaveAccessibleName("Overview, 1 needs you");
    expect(windowsTab()).toHaveAccessibleName("Windows");
    // a tap does what Needs you's Show window does: the window comes back, full screen, connecting anew
    fireEvent.click(r[0]!);
    const win = await screen.findByRole("article", { name: "widgets-spec-2" });
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    expect(window.location.hash).toBe("#/job/j2");
    expect(sockets.filter((x) => x.job === "j2")).toHaveLength(2);
  });

  it("lists, and badges, a job that needs you with no window, as Needs you does", async () => {
    screenWidth(390);
    const gone: NeedsYou = { job: "j9", name: "widgets-spec-9", repo: "acme/widgets", why: "merge conflict" };
    installFakeApi({ repos: [], jobs: [one], needsYou: [gone] });
    openLink();
    render(<App />);
    await toWindows();
    const l = await list();
    expect(within(l).getAllByRole("listitem")[0]).toHaveTextContent(/widgets-spec-9.*acme\/widgets.*merge conflict/);
    expect(overviewTab()).toHaveAccessibleName("Overview, 1 needs you");
    expect(windowsTab()).toHaveAccessibleName("Windows");
  });

  it("points to Repos when no window is open", async () => {
    screenWidth(390);
    installFakeApi({ repos: [repoOf("acme/widgets")], jobs: [] });
    openLink();
    render(<App />);
    await toWindows();
    expect(await screen.findByText("No window is open.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Go to Repos" }));
    expect(reposTab()).toHaveAttribute("aria-selected", "true");
    expect(sidePanel()).toBeVisible();
    expect(screen.queryByText("No window is open.")).not.toBeInTheDocument();
  });
});

describe("the console on a phone: the Repos tab", () => {
  it("holds the queue and Start, and opening a terminal from it adds a row to Windows", async () => {
    screenWidth(390);
    installFakeApi({ repos: [repoOf("acme/widgets", { queue: [{ kind: "spec", number: 7, title: "Spec: next" }] })], jobs: [one] });
    openLink();
    render(<App />);
    await toRepos();
    expect(await screen.findByRole("button", { name: "Start #7" })).toBeInTheDocument();
    expect(reposTab()).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("list", { name: "Windows" })).not.toBeInTheDocument();
    // the side panel is there only on Repos
    await toWindows();
    await list();
    expect(sidePanel()).not.toBeVisible();
    fireEvent.click(reposTab());
    expect(screen.queryByRole("list", { name: "Windows" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Open a shell in acme/widgets" }));
    // the new terminal opens full screen, and back is the Windows list, its row in it
    const win = await screen.findByRole("article", { name: /shell/ });
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    fireEvent.click(within(win).getByRole("button", { name: "Back to the windows" }));
    await waitFor(async () => expect((await rows()).map((r) => r.textContent)).toEqual([expect.stringContaining("shell"), expect.stringContaining("widgets-spec-1")]));
    expect(windowsTab()).toHaveAttribute("aria-selected", "true");
  });

  // The Desktop under the Repos view has nothing to show there, so it's hidden, not drawn as an empty box.
  it("hides the Desktop below the Repos view, and shows it again on Windows and for a window full screen", async () => {
    screenWidth(390);
    installFakeApi({ repos: [repoOf("acme/widgets")], jobs: [one] });
    openLink();
    render(<App />);
    await toWindows();
    await list();
    const desktop = () => document.querySelector("section.desktop");
    expect(desktop()).toBeVisible();

    fireEvent.click(reposTab());
    await screen.findByRole("button", { name: "Open a shell in acme/widgets" });
    expect(desktop()).not.toBeVisible();

    fireEvent.click(windowsTab());
    expect(desktop()).toBeVisible();

    fireEvent.click(reposTab());
    fireEvent.click(await screen.findByRole("button", { name: "Open a shell in acme/widgets" }));
    const win = await screen.findByRole("article", { name: /shell/ });
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    expect(desktop()).toBeVisible();
  });

  it("starts a job from the queue, its row then in Windows", async () => {
    screenWidth(390);
    installFakeApi({ repos: [repoOf("acme/widgets", { queue: [{ kind: "spec", number: 7, title: "Spec: next" }] })], jobs: [] });
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("tab", { name: "Repos" }));
    fireEvent.click(await screen.findByRole("button", { name: "Start #7" }));
    fireEvent.click(windowsTab());
    await waitFor(async () => expect((await rows()).map((r) => r.textContent)).toEqual([expect.stringContaining("widgets-spec-7")]));
  });
});

describe("the console on a phone: a window full screen", () => {
  it("opens a row's window full screen, the header out of reach, with a back chevron, its name, status and actions", async () => {
    screenWidth(390);
    scrolled(0);
    installFakeApi({ repos: [], jobs: [one, two], needsYou: [waits(two)] });
    openLink();
    render(<App />);
    await toWindows();
    headerInReach();
    fireEvent.click((await rows())[0]!);
    await waitFor(() => expect(window.location.hash).toBe("#/job/j2"));
    const win = await screen.findByRole("article", { name: "widgets-spec-2" });
    expect(win).toHaveAttribute("data-full", "true");
    headerOutOfReach();
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
    expect(screen.queryByRole("list", { name: "Windows" })).not.toBeInTheDocument();
    const bar = within(win.querySelector("header")!);
    expect(bar.getByRole("button", { name: "Back to the windows" })).toBeInTheDocument();
    expect(bar.getByText("widgets-spec-2")).toBeInTheDocument();
    expect(bar.getByText("needs you")).toBeInTheDocument();
    expect(bar.getByRole("button", { name: "Stop widgets-spec-2" })).toBeInTheDocument();
    // a phone has no desktop to go back to: no Exit full window, minimize or maximize
    expect(bar.queryByRole("button", { name: /Exit full window/ })).not.toBeInTheDocument();
    expect(bar.queryByRole("button", { name: /^(Minimize|Maximize)/ })).not.toBeInTheDocument();
    expect(within(win).getByRole("region", { name: "Terminal: widgets-spec-2" })).toBeInTheDocument();
    expect(sockets.map((s) => s.job)).toEqual(["j2"]);
  });

  it("goes back to the list by the back chevron, at the scroll position left", async () => {
    screenWidth(390);
    const to = scrolled(340);
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await toWindows();
    fireEvent.click((await rows())[1]!);
    const win = await screen.findByRole("article", { name: "widgets-spec-2" });
    Object.defineProperty(window, "scrollY", { value: 0, configurable: true, writable: true });
    fireEvent.click(within(win).getByRole("button", { name: "Back to the windows" }));
    await list();
    atList();
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    headerInReach();
    expect(to).toHaveBeenLastCalledWith(0, 340);
  });

  it("goes back to the list by the browser's Back, at the scroll position left", async () => {
    screenWidth(390);
    const to = scrolled(120);
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await toWindows();
    fireEvent.click((await rows())[0]!);
    await screen.findByRole("article", { name: "widgets-spec-1" });
    act(() => window.history.back());
    await list();
    await waitFor(atList);
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(to).toHaveBeenLastCalledWith(0, 120);
  });

  it("keeps the same header element behind the window, by the back chevron and the browser's Back", async () => {
    screenWidth(390);
    scrolled(0);
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await toWindows();
    const header = topHeader();
    for (const back of [
      () => fireEvent.click(screen.getByRole("button", { name: "Back to the windows" })),
      () => act(() => window.history.back()),
    ]) {
      headerInReach();
      fireEvent.click((await rows())[0]!);
      await screen.findByRole("article", { name: "widgets-spec-1" });
      headerOutOfReach();
      expect(topHeader()).toBe(header);
      back();
      await list();
      await waitFor(headerInReach);
      expect(topHeader()).toBe(header);
    }
    // usable again
    fireEvent.click(within(header as HTMLElement).getByRole("button", { name: "Pause all starting" }));
    expect(await within(header as HTMLElement).findByRole("button", { name: "Resume starting" })).toBeInTheDocument();
  });

  it.each([/^Machines/, /^All repos should finish/, /^Remote access/])("closes the header's %s popover as a window goes full screen, and leaves it closed", async (name) => {
    screenWidth(390);
    scrolled(0);
    installFakeApi({
      repos: [],
      jobs: [one],
      machine: { cpuPercent: 10, memoryUsedBytes: 1e9, memoryTotalBytes: 16e9 },
      estimate: { finish: new Date(Date.now() + 3_600_000).toISOString(), noRate: 0, pausedRunning: 0, paused: 0, autoOff: 0, notEstimated: 0 },
      remote: remoteOf({ level: "LAN" }),
    });
    openLink();
    render(<App />);
    await toWindows();
    const chip = await screen.findByRole("button", { name });
    fireEvent.click(chip);
    expect(chip).toHaveAttribute("aria-expanded", "true");
    // a route opens the window (a push notification's tap): no tap outside the popover closes it first
    act(() => {
      window.location.hash = "#/job/j1";
    });
    await screen.findByRole("article", { name: "widgets-spec-1" });
    expect(chip).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(screen.getByRole("button", { name: "Back to the windows" }));
    await waitFor(headerInReach);
    expect(chip).toBeInTheDocument();
    expect(chip).toHaveAttribute("aria-expanded", "false");
  });

  it("closes the header's Passkeys modal as a window goes full screen", async () => {
    screenWidth(390);
    scrolled(0);
    installFakeApi({ repos: [], jobs: [one], remote: remoteOf({ level: "Internet", internet: true }) });
    openLink();
    render(<App />);
    await toWindows();
    fireEvent.click(await screen.findByRole("button", { name: /^Remote access/ }));
    fireEvent.click(screen.getByRole("button", { name: "Passkeys" }));
    expect(await screen.findByRole("dialog", { name: "Passkeys" })).toBeInTheDocument();
    act(() => {
      window.location.hash = "#/job/j1";
    });
    await screen.findByRole("article", { name: "widgets-spec-1" });
    expect(screen.queryByRole("dialog", { name: "Passkeys" })).not.toBeInTheDocument();
  });

  it("opens a window full screen when the page loads at its route, and goes back to the list from there", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink("/job/j1");
    render(<App />);
    const win = await screen.findByRole("article", { name: "widgets-spec-1" });
    expect(win).toHaveAttribute("data-full", "true");
    expect(window.location.hash).toBe("#/job/j1");
    // the list is behind it: the browser's Back (or the OS gesture) lands on it, not off the page
    act(() => window.history.back());
    await list();
    await waitFor(atList);
  });

  it("opens the list when the route names a window that's gone", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [one] });
    openLink("/job/j9");
    render(<App />);
    expect((await rows()).map((r) => r.textContent)).toEqual([expect.stringContaining("widgets-spec-1")]);
    await waitFor(atList);
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });

  it("fits the window above the on-screen keyboard", async () => {
    screenWidth(390);
    const listeners = new Set<() => void>();
    const vv = {
      height: 844,
      offsetTop: 0,
      addEventListener: (_: string, f: () => void) => listeners.add(f),
      removeEventListener: (_: string, f: () => void) => listeners.delete(f),
    };
    Object.defineProperty(window, "visualViewport", { value: vv, configurable: true });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    await toWindows();
    fireEvent.click((await rows())[0]!);
    const win = await screen.findByRole("article", { name: "widgets-spec-1" });
    await waitFor(() => expect(win.style.getPropertyValue("--vv-height")).toBe("844px"));
    // the keyboard comes up
    vv.height = 420;
    vv.offsetTop = 30;
    act(() => listeners.forEach((f) => f()));
    expect(win.style.getPropertyValue("--vv-height")).toBe("420px");
    expect(win.style.getPropertyValue("--vv-top")).toBe("30px");
  });
  it("puts a touch screen's key bar and compose box in the window fitted above the on-screen keyboard", async () => {
    screenWidth(390, "coarse");
    const listeners = new Set<() => void>();
    const vv = {
      height: 844,
      offsetTop: 0,
      addEventListener: (_: string, f: () => void) => listeners.add(f),
      removeEventListener: (_: string, f: () => void) => listeners.delete(f),
    };
    Object.defineProperty(window, "visualViewport", { value: vv, configurable: true });
    installFakeApi({ repos: [], jobs: [one] });
    openLink();
    render(<App />);
    await toWindows();
    fireEvent.click((await rows())[0]!);
    const win = await screen.findByRole("article", { name: "widgets-spec-1" });
    const compose = within(win).getByRole("textbox", { name: "Type to the terminal" });
    compose.focus();
    vv.height = 420;
    vv.offsetTop = 30;
    act(() => listeners.forEach((f) => f()));
    expect(win.style.getPropertyValue("--vv-height")).toBe("420px");
    // the bar and the box end the terminal's column, after its screen, inside the fitted window
    const terminal = within(win).getByRole("region", { name: "Terminal: widgets-spec-1" });
    const keys = within(terminal).getByRole("toolbar", { name: "Terminal keys" });
    expect(terminal.querySelector(".terminal-screen")!.compareDocumentPosition(keys) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(terminal.lastElementChild).toContainElement(keys);
    expect(terminal.lastElementChild).toContainElement(compose);
    expect(compose).toHaveFocus();
  });
});

describe("the console crossing 900px", () => {
  it("keeps an open full-screen window, and its terminal's connection, as the screen turns wide and narrow again", async () => {
    const resize = screenWidth(390);
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await toWindows();
    fireEvent.click((await rows())[1]!);
    const win = await screen.findByRole("article", { name: "widgets-spec-2" });
    expect(sockets).toHaveLength(1);
    expect(sockets[0]!.background).toBe(false); // opened by hand, it takes the terminal's size

    resize(1400);
    await waitFor(headerInReach);
    expect(screen.getByRole("article", { name: "widgets-spec-2" })).toBe(win);
    expect(win).toHaveAttribute("data-full", "true");
    expect(within(win).getByRole("button", { name: "Exit full window, back to the desktop" })).toBeInTheDocument();
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();

    resize(390);
    await waitFor(headerOutOfReach);
    expect(screen.getByRole("article", { name: "widgets-spec-2" })).toBe(win);
    expect(within(win).getByRole("button", { name: "Back to the windows" })).toBeInTheDocument();
    expect(sockets.filter((s) => s.job === "j2")).toHaveLength(1);
    expect(sockets[0]!.socket.closed).toBe(false);
    expect(terms.filter((t) => !t.disposed)).toHaveLength(1);
  });

  it("switches between the desktop and the list, giving no terminal the keyboard", async () => {
    const resize = screenWidth(1400);
    installFakeApi({ repos: [], jobs: [one, two] });
    openLink();
    render(<App />);
    await screen.findByRole("article", { name: "widgets-spec-1" });
    await screen.findByRole("article", { name: "widgets-spec-2" });
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
    fireEvent.click(within((await jobRows())[0]!).getByRole("button", { name: /^Show window/ }));
    await waitFor(() => expect(terms[0]!.focused).toBe(1));

    resize(390);
    await toWindows();
    expect(await rows()).toHaveLength(2);
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    resize(1400);
    await screen.findByRole("article", { name: "widgets-spec-1" });
    await waitFor(() => expect(terms).toHaveLength(4));
    expect(terms.slice(2).map((t) => t.focused)).toEqual([0, 0]);
  });

  it("leaves the desktop's arrangement as it was, Auto tile on, as windows come and go on a phone", async () => {
    screenWidth(390);
    window.localStorage.setItem(LAYOUT_KEY, JSON.stringify({ wins: { j1: { x: 40, y: 50, w: 500, h: 300, z: 1, used: 1 } }, opened: [], autoTile: true }));
    installFakeApi({ repos: [repoOf("acme/widgets", { queue: [{ kind: "spec", number: 7, title: "Spec: next" }] })], jobs: [one] });
    openLink();
    render(<App />);
    await toWindows();
    await list();
    fireEvent.click(reposTab());
    fireEvent.click(await screen.findByRole("button", { name: "Start #7" }));
    fireEvent.click(windowsTab());
    await waitFor(async () => expect(await rows()).toHaveLength(2));
    const kept = JSON.parse(window.localStorage.getItem(LAYOUT_KEY) ?? "{}");
    expect(kept.wins.j1).toMatchObject({ x: 40, y: 50, w: 500, h: 300 });
    expect(Object.keys(kept.wins)).toEqual(["j1"]);
  });
});

// On a phone the bottom tabs are the only navigation. The Repos tab has no side rail and always shows the Repos
// view; the Windows tab takes in what the Terminals view showed: a row's issue links, PR link, use figures and error,
// and a Finished section for jobs that aren't live, with Merge, Dismiss and Clear finished.
describe("the console on a phone: bottom tabs only", () => {
  const SIDE_KEY = "code-factory.side.v1";
  afterEach(() => window.localStorage.removeItem(SIDE_KEY));

  for (const kept of ["overview", "terminals", "hidden"]) {
    it(`shows the Repos view in the Repos tab, with no rail, though a wide screen kept "${kept}"`, async () => {
      window.localStorage.setItem(SIDE_KEY, kept);
      screenWidth(390);
      installFakeApi({ repos: [repoOf("acme/widgets", { queue: [{ kind: "spec", number: 7, title: "Spec: next" }] })], jobs: [one] });
      openLink();
      render(<App />);
      fireEvent.click(await screen.findByRole("tab", { name: "Repos" }));
      expect(screen.queryByRole("navigation", { name: "Side panel views" })).not.toBeInTheDocument();
      expect(screen.getByRole("region", { name: "Repos" })).toBeVisible();
      expect(await screen.findByRole("button", { name: "Start #7" })).toBeVisible();
      expect(screen.getByRole("button", { name: "Add repo" })).toBeVisible();
      expect(screen.queryByRole("region", { name: "Terminals" })).not.toBeInTheDocument();
    });
  }

  it("shows a row's issue links, PR link, use figures and error, and a tap still opens its window full screen", async () => {
    screenWidth(390);
    const busy = job({
      id: "j5",
      status: "pr-open",
      numbers: [5, 6],
      pr: 12,
      prUrl: "https://github.com/acme/widgets/pull/12",
      resources: { cpuPercent: 140, memoryBytes: 2.1 * 1024 ** 3 },
      error: "push was refused",
    });
    const blank: BlankTerminal = { ...shell, resources: { cpuPercent: 3, memoryBytes: 50 * 1024 ** 2 } };
    installFakeApi({ repos: [], jobs: [busy], terminals: [blank] });
    openLink();
    render(<App />);
    await toWindows();
    const [blankRow, row] = within(await list()).getAllByRole("listitem") as [HTMLElement, HTMLElement];
    expect(within(row).getByRole("link", { name: "#5" })).toHaveAttribute("href", "https://github.com/acme/widgets/issues/5");
    expect(within(row).getByRole("link", { name: "#6" })).toBeInTheDocument();
    // The PR link carries a pull request icon and says it is a pull request; the issue links don't
    const pr = within(row).getByRole("link", { name: "Pull request #12" });
    expect(pr).toHaveAttribute("href", "https://github.com/acme/widgets/pull/12");
    expect(pr.querySelector("svg.pr-icon")).toBeInTheDocument();
    expect(within(row).getByRole("link", { name: "#5" }).querySelector("svg")).not.toBeInTheDocument();
    expect(row.querySelectorAll("svg.pr-icon")).toHaveLength(1);
    expect(blankRow.querySelector("svg.pr-icon")).not.toBeInTheDocument();
    expect(row).toHaveTextContent("CPU 140% · 2.1 GB");
    expect(row).toHaveTextContent("push was refused");
    expect(blankRow).toHaveTextContent("CPU 3% · 50 MB");
    // rows carry no Merge, Stop or Close
    expect(within(row).queryByRole("button", { name: /^(Merge|Stop|Close)/ })).not.toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: /widgets-spec-5/ }));
    const win = await screen.findByRole("article", { name: "widgets-spec-5" });
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
  });

  it("shows a notice about the base in a job's row, live or finished, and in a Claude terminal's", async () => {
    screenWidth(390);
    installFakeApi({
      repos: [],
      jobs: [job({ id: "j3", notice: "live notice" }), job({ id: "j4", status: "stopped", notice: "finished notice" })],
      terminals: [terminal({ id: "t1", kind: "claude", notice: "terminal notice" })],
    });
    openLink();
    render(<App />);
    await toWindows();
    await list();
    const rows = screen.getByRole("list", { name: "Windows" });
    expect(rows).toHaveTextContent("live notice");
    expect(rows).toHaveTextContent("terminal notice");
    expect(screen.getByRole("region", { name: "Finished" })).toHaveTextContent("finished notice");
  });

  it("lists jobs that aren't live in a Finished section, with Merge where it applies and Dismiss", async () => {
    screenWidth(390);
    const failed = job({ id: "j3", status: "failed", error: "tests failed", pr: 30, prUrl: "https://github.com/acme/widgets/pull/30", canMerge: true });
    const stopped = job({ id: "j4", status: "stopped" });
    installFakeApi({ repos: [], jobs: [one, failed, stopped] });
    openLink();
    render(<App />);
    await toWindows();
    await list();
    const finished = screen.getByRole("region", { name: "Finished" });
    // after the window rows
    expect(screen.getByRole("list", { name: "Windows" }).compareDocumentPosition(finished) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const items = within(finished).getAllByRole("listitem");
    expect(items.map((i) => i.textContent)).toEqual([expect.stringContaining("widgets-spec-3"), expect.stringContaining("widgets-spec-4")]);
    expect(items[0]).toHaveTextContent("failed");
    expect(items[0]).toHaveTextContent("tests failed");
    expect(within(items[0]!).getByRole("link", { name: "#3" })).toBeInTheDocument();
    expect(within(items[0]!).getByRole("link", { name: "Pull request #30" }).querySelector("svg.pr-icon")).toBeInTheDocument();
    // A job with no pull request shows no PR icon
    expect(items[1]!.querySelector("svg.pr-icon")).not.toBeInTheDocument();
    expect(within(items[0]!).getByRole("button", { name: "Merge widgets-spec-3" })).toBeInTheDocument();
    expect(within(items[1]!).queryByRole("button", { name: /^Merge/ })).not.toBeInTheDocument();
    // the live job isn't finished
    expect(within(finished).queryByText("widgets-spec-1")).not.toBeInTheDocument();

    fireEvent.click(within(items[1]!).getByRole("button", { name: "Dismiss widgets-spec-4" }));
    await waitFor(() => expect(within(finished).queryByText(/widgets-spec-4/)).not.toBeInTheDocument());
    expect(within(finished).getByText(/widgets-spec-3/)).toBeInTheDocument();
  });

  it("lists a finished job that waits on you once, in Finished, with why it waits", async () => {
    screenWidth(390);
    const failed = job({ id: "j3", status: "failed", waitsOnYou: true });
    installFakeApi({ repos: [], jobs: [one, failed], needsYou: [{ ...waits(failed), why: "failed: look at it", note: "tests broke" }] });
    openLink();
    render(<App />);
    await toWindows();
    await list();
    const finished = screen.getByRole("region", { name: "Finished" });
    expect(screen.getAllByText("widgets-spec-3")).toHaveLength(1);
    expect(within(finished).getByText("widgets-spec-3")).toBeInTheDocument();
    expect(within(finished).getByText("failed: look at it tests broke")).toHaveClass("win-row-why");
    expect(within(await list()).queryByText("widgets-spec-3")).not.toBeInTheDocument();
    // the Overview tab still counts it
    expect(overviewTab()).toHaveTextContent("1");
  });

  it("clears every finished job by Clear finished, the section then gone", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [one, job({ id: "j3", status: "failed" }), job({ id: "j4", status: "merged" })] });
    openLink();
    render(<App />);
    await toWindows();
    await list();
    fireEvent.click(within(screen.getByRole("region", { name: "Finished" })).getByRole("button", { name: "Clear finished" }));
    await waitFor(() => expect(screen.queryByRole("region", { name: "Finished" })).not.toBeInTheDocument());
    expect(await rows()).toHaveLength(1);
  });

  it("doesn't say no window is open while a finished job is listed", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [job({ id: "j3", status: "failed" })] });
    openLink();
    render(<App />);
    await toWindows();
    expect(await screen.findByRole("region", { name: "Finished" })).toHaveTextContent("widgets-spec-3");
    expect(screen.queryByText("No window is open.")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Go to Repos" })).not.toBeInTheDocument();
  });
});
