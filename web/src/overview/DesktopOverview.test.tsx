import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Job, NeedsYou, State } from "../api";
import { App } from "../App";
import { account, job, repo, terminal } from "../test/builders";
import { FAKE_TOKEN, installFakeApi } from "../test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "../test/fakeTerminal";
import { screenWidth } from "../test/screen";
import { showView } from "../test/views";

// Overview on the desktop: the side panel's first view, with a phone's sections, its rows opening windows on the desktop
// beside it and repos' cards in the Repos view.

const KEY = "code-factory.side.v1";

const waits = (j: Job, more: Partial<NeedsYou> = {}): NeedsYou => ({ job: j.id, name: j.name, repo: j.repo, why: "asks a question", ...more });

const running = job({ id: "j1", title: "Loyalty points" });
const asking = job({ id: "j2", title: "Gift cards at checkout", status: "needs-you", waitsOnYou: true });
const merging = job({ id: "j3", title: "Saved carts", status: "awaiting-merge", waitsOnYou: true, canMerge: true, pr: 12, prUrl: "https://github.com/acme/widgets/pull/12" });
const failed = job({ id: "j5", title: "Coupons", status: "failed", error: "its session ended", canResume: true });
const triage = terminal({ id: "t7", kind: "claude", issue: 9, title: "Gears squeak", waitKind: "elicitation_dialog" });

const upNext: State["upNext"] = [
  { repo: "acme/api", numbers: [21], title: "Plans", auto: "off" },
  { repo: "acme/widgets", numbers: [3], title: "Gears", auto: "on" },
];

function open(state: Partial<State>) {
  const api = installFakeApi({ repos: [repo("acme/widgets")], jobs: [], ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return api;
}

const railButton = (name: string) => screen.getByRole("button", { name });
const showsOverview = () => expect(railButton("Overview")).toHaveAttribute("aria-pressed", "true");
const row = (view: HTMLElement, title: string) => within(view).getByRole("button", { name: new RegExp(title) });
const windowOf = (name: string) => screen.findByRole("article", { name });
const z = (win: HTMLElement) => Number(win.style.zIndex);
const hasKeyboard = (win: HTMLElement) => waitFor(() => expect(win).toContainElement(document.activeElement as HTMLElement));
const posts = (api: ReturnType<typeof open>) => api.calls.filter((c) => c.method !== "GET");

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
  screenWidth(1400);
});

describe("the side panel's Overview view", () => {
  it("has a phone's sections in the same order, and lists no job twice", async () => {
    open({ jobs: [running, asking, failed], needsYou: [waits(asking)], upNext, accounts: [account()] });
    const view = await showView("Overview");
    expect(within(view).getAllByRole("heading").map((h) => h.textContent)).toEqual(["Needs you", "Running now", "Failed", "Up next", "Accounts", "Machines"]);
    for (const title of [running.title, asking.title, failed.title]) expect(within(view).getAllByText(title)).toHaveLength(1);
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
  });

  it("keeps itself up to date", async () => {
    const api = open({ jobs: [asking], needsYou: [waits(asking)] });
    const view = await showView("Overview");
    expect(within(view).getByRole("region", { name: "Needs you" })).toHaveTextContent(asking.title);
    api.state = { ...api.state, jobs: [{ ...asking, status: "working", waitsOnYou: false }], needsYou: [] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" })); // reads the state again
    await waitFor(() => expect(within(view).getByRole("region", { name: "Running now" })).toHaveTextContent(asking.title));
    expect(within(view).queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
  });

  it.each([
    ["waiting", asking, running],
    ["running", running, asking],
  ])("brings a %s job's window to the front with the keyboard, and stays", async (_, j, other) => {
    open({ jobs: [running, asking], needsYou: [waits(asking)] });
    const view = await showView("Overview");
    const win = await windowOf(j.name);
    fireEvent.click(row(view, other.title));
    await hasKeyboard(await windowOf(other.name));
    fireEvent.click(row(view, j.title));
    await hasKeyboard(win);
    expect(z(win)).toBeGreaterThan(z(await windowOf(other.name)));
    expect(win).not.toHaveAttribute("data-full", "true");
    showsOverview();
    expect(view).toBeVisible();
  });

  it("opens a window that had closed again, a terminal's too", async () => {
    open({ jobs: [running], terminals: [triage], needsYou: [{ terminal: "t7", name: triage.name, repo: triage.repo, why: "has a question" }] });
    const view = await showView("Overview");
    await windowOf(running.name);
    await waitFor(() => expect(sockets).toHaveLength(2));
    act(() => sockets.forEach((s) => s.socket.onclose?.({ code: 4000 })));
    await waitFor(() => expect(screen.queryByRole("article")).not.toBeInTheDocument());
    fireEvent.click(row(view, running.title));
    await hasKeyboard(await windowOf(running.name));
    fireEvent.click(row(view, triage.title));
    await hasKeyboard(await windowOf(triage.name));
    showsOverview();
  });

  it("makes the window the big one in Spotlight", async () => {
    open({ jobs: [running, asking], needsYou: [waits(asking)] });
    const view = await showView("Overview");
    const [a, b] = [await windowOf(running.name), await windowOf(asking.name)];
    fireEvent.click(screen.getByRole("checkbox", { name: "Spotlight" }));
    const width = (win: HTMLElement) => parseFloat(win.style.width);
    for (const [title, big, small] of [[running.title, a, b], [asking.title, b, a], [running.title, a, b]] as const) {
      fireEvent.click(row(view, title));
      await waitFor(() => expect(width(big)).toBeGreaterThan(width(small)));
    }
  });
});

describe("Up next in the side panel's Overview", () => {
  const two = { repos: [repo("acme/api"), repo("acme/widgets")], upNext, jobs: [job({ repo: "acme/api" })] };

  beforeEach(() => () => {
    delete (Element.prototype as Partial<Element>).scrollIntoView;
  });

  it("turns the panel to the repo's card, opened and scrolled to without a phone's offset, and starts nothing", async () => {
    const seen: object[] = [];
    Element.prototype.scrollIntoView = vi.fn(function (this: HTMLElement) {
      const shown = this.closest<HTMLElement>("#side-repos")?.hidden === false;
      seen.push({ card: this.getAttribute("aria-labelledby"), open: this.dataset.open, shown, offset: this.style.scrollMarginTop });
    });
    const api = open(two);
    fireEvent.click(row(await showView("Overview"), "Gears"));
    expect(railButton("Repos")).toHaveAttribute("aria-pressed", "true");
    const card = screen.getByRole("region", { name: "acme/widgets" });
    expect(card).toBeVisible();
    expect(within(card).getByRole("button", { name: "acme/widgets" })).toHaveAttribute("aria-expanded", "true");
    expect(seen).toEqual([{ card: "repo-acme-widgets", open: "true", shown: true, offset: "" }]);
    expect(posts(api)).toEqual([]);
    expect(window.localStorage.getItem(KEY)).toBe("repos");

    fireEvent.click(row(await showView("Overview"), "Plans")); // open already
    expect(seen).toHaveLength(2);
    expect(seen[1]).toMatchObject({ card: "repo-acme-api", open: "true" });
  });

  it("swallows a double-click's second click, which would land on what the card has there", async () => {
    Element.prototype.scrollIntoView = vi.fn();
    const api = open({ ...two, repos: [repo("acme/api"), repo("acme/widgets", { queue: [{ kind: "spec", number: 3, title: "Gears" }] })] });
    fireEvent.click(row(await showView("Overview"), "Gears"), { detail: 1, clientX: 300, clientY: 200 });
    const start = within(screen.getByRole("region", { name: "acme/widgets" })).getByRole("button", { name: /^Start .*3$/ });
    fireEvent.click(start, { detail: 2, clientX: 301, clientY: 200 });
    expect(start).toBeEnabled();
    expect(posts(api)).toEqual([]);
  });

  it("drops the offset a phone's width gave the card", async () => {
    Element.prototype.scrollIntoView = vi.fn();
    const width = screenWidth(390);
    open(two);
    fireEvent.click(within(await screen.findByRole("region", { name: "Up next" })).getByRole("button", { name: /Gears/ }));
    const card = screen.getByRole("region", { name: "acme/widgets" });
    expect(card.style.scrollMarginTop).not.toBe("");
    width(1400);
    fireEvent.click(row(await showView("Overview"), "Gears"));
    expect(card.style.scrollMarginTop).toBe("");
  });
});

describe("the side panel's Overview with no repos", () => {
  it("points to Repos, and turns the panel there", async () => {
    open({ repos: [] });
    const view = await screen.findByRole("region", { name: "Overview" }); // where a first visit opens
    expect(view).toHaveTextContent("No repos yet.");
    fireEvent.click(within(view).getByRole("button", { name: "Go to Repos" }));
    expect(screen.getByRole("region", { name: "Repos" })).toBeVisible();
    expect(railButton("Repos")).toHaveAttribute("aria-pressed", "true");
    expect(window.localStorage.getItem(KEY)).toBe("repos");
  });
});

// laidOut gives each row a place on the screen, which jsdom doesn't: a line lower for each paragraph, button and row before it.
function laidOut() {
  const real = Element.prototype.getBoundingClientRect;
  return vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    if (this.tagName !== "LI") return real.call(this);
    return new DOMRect(0, 20 * Array.from(document.querySelectorAll("p, button, li")).indexOf(this), 300, 20);
  });
}

describe("the buttons on the rows of the side panel's Overview", () => {
  const built = job({ id: "j6", numbers: [11, 12], title: "Receipts", status: "nothing-to-build", waiting: "merged by hand", nothingToBuild: true, built: [11] });

  it.each([
    ["Merge", merging, /^Merge /, "/api/merge", { id: "j3" }],
    ["Close", built, /^Close #11/, "/api/close-built", { id: "j6", numbers: [11] }],
    ["End job", built, /^End job/, "/api/end-job", { id: "j6" }],
    ["Dismiss", failed, /^Dismiss /, "/api/dismiss", { id: "j5" }],
  ])("%s works, the panel staying on Overview", async (_, j, name, path, body) => {
    const api = open({ jobs: [j], needsYou: j.failed ? [] : [waits(j)] });
    fireEvent.click(within(await showView("Overview")).getByRole("button", { name }));
    await waitFor(() => expect(posts(api)).toContainEqual({ method: "POST", path, token: FAKE_TOKEN, body }));
    showsOverview();
  });

  it("do nothing at a double-click's second click, or just after the rows moved", async () => {
    const api = open({ jobs: [asking, merging], needsYou: [waits(asking), waits(merging)] });
    const view = await showView("Overview");
    const merge = () => within(view).getByRole("button", { name: /^Merge / });
    fireEvent.click(merge(), { detail: 2 });
    expect(merge()).toBeEnabled();
    api.state = { ...api.state, needsYou: [waits(merging)] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" })); // reads the state again
    await waitFor(() => expect(within(within(view).getByRole("region", { name: "Needs you" })).getAllByRole("listitem")).toHaveLength(1));
    fireEvent.click(merge(), { detail: 1 });
    expect(merge()).toBeEnabled();
    const now = performance.now();
    const clock = vi.spyOn(performance, "now").mockReturnValue(now + 600);
    // At a spot of its own: for 500 ms the next click there is swallowed, the next test's too.
    fireEvent.click(merge(), { detail: 1, clientX: 600, clientY: 400 });
    clock.mockRestore();
    await waitFor(() => expect(posts(api)).toContainEqual({ method: "POST", path: "/api/merge", token: FAKE_TOKEN, body: { id: "j3" } }));
  });

  it("do nothing just after a refusal came over the panel", async () => {
    const layout = laidOut();
    const api = open({ jobs: [merging, failed], needsYou: [waits(merging)] });
    api.dismissRefusal = { status: 409, error: "no such job" };
    const view = await showView("Overview");
    const clock = vi.spyOn(performance, "now").mockReturnValue(1e6);
    fireEvent.click(within(view).getByRole("button", { name: /^Dismiss / }));
    await screen.findByText(/no such job/);
    const merge = within(view).getByRole("button", { name: /^Merge / });
    fireEvent.click(merge, { detail: 1, clientX: 600, clientY: 500 });
    clock.mockRestore();
    layout.mockRestore();
    expect(merge).toBeEnabled();
    expect(posts(api).map((c) => c.path)).toEqual(["/api/dismiss"]);
  });

  it("do nothing just after a row above got its buttons", async () => {
    const layout = laidOut();
    const api = open({ autoHeld: true, jobs: [asking, merging], needsYou: [waits(asking), waits(merging)] });
    const view = await showView("Overview");
    const merge = () => within(view).getByRole("button", { name: `Merge ${merging.name}` });
    const clock = vi.spyOn(performance, "now").mockReturnValue(1e6);
    api.state = { ...api.state, jobs: [{ ...asking, canMerge: true }, merging] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" })); // reads the state again
    await within(view).findByRole("button", { name: `Merge ${asking.name}` });
    fireEvent.click(merge(), { detail: 1, clientX: 600, clientY: 600 });
    clock.mockRestore();
    layout.mockRestore();
    expect(merge()).toBeEnabled();
    expect(posts(api).filter((c) => c.path === "/api/merge")).toEqual([]);
  });

  it("stay pending through a look at another view", async () => {
    open({ jobs: [merging], needsYou: [waits(merging)] });
    const view = await showView("Overview");
    const answer = globalThis.fetch;
    vi.spyOn(globalThis, "fetch").mockImplementation((...args) => (String(args[0]).includes("/api/merge") ? new Promise(() => {}) : answer(...args)));
    fireEvent.click(within(view).getByRole("button", { name: /^Merge / }));
    await showView("Repos");
    expect(within(await showView("Overview")).getByRole("button", { name: /^Merge|^Merging/ })).toBeDisabled();
  });

  it("Resume shows the job's window in front, though it was minimized, the keyboard staying where it was", async () => {
    const api = open({ jobs: [{ ...failed, status: "working", live: true, failed: false, canResume: false }, running] });
    const view = await showView("Overview");
    fireEvent.click(within(await windowOf(failed.name)).getByRole("button", { name: /^Minimize/ }));
    await waitFor(() => expect(screen.queryByRole("article", { name: failed.name })).not.toBeInTheDocument());
    api.state = { ...api.state, jobs: [failed, running] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" })); // reads the state again
    const resume = await within(view).findByRole("button", { name: `Resume ${failed.name}` });
    fireEvent.click(row(view, running.title));
    const other = await windowOf(running.name);
    await hasKeyboard(other);
    fireEvent.click(resume);
    const win = await windowOf(failed.name);
    await waitFor(() => expect(z(win)).toBeGreaterThan(z(other)));
    await waitFor(() => expect(within(view).queryByRole("button", { name: `Resume ${failed.name}` })).not.toBeInTheDocument());
    expect(other).toContainElement(document.activeElement as HTMLElement);
    showsOverview();
  });
});
