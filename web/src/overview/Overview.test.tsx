import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Job, NeedsYou, State } from "../api";
import { App } from "../App";
import { job, repo, terminal } from "../test/builders";
import { FAKE_TOKEN, installFakeApi } from "../test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "../test/fakeTerminal";
import { facts } from "../test/overviewFacts";
import { refusals } from "../test/refusals";
import { screenWidth } from "../test/screen";

// A phone's Overview tab: first in the bar and where the console opens, with everything waiting on you by title.

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000 - 5_000).toISOString();
const waits = (j: Job, more: Partial<NeedsYou> = {}): NeedsYou => ({ job: j.id, name: j.name, repo: j.repo, why: "asks a question", ...more });

const asking = job({ id: "j2", numbers: [2, 5], title: "Gift cards at checkout", status: "needs-you", waitsOnYou: true });
const merging = job({
  id: "j3",
  title: "Saved carts",
  status: "awaiting-merge",
  waitsOnYou: true,
  canMerge: true,
  pr: 12,
  prUrl: "https://github.com/acme/widgets/pull/12",
});
const triage = terminal({ id: "t7", kind: "claude", issue: 9, title: "Gears squeak", waitKind: "elicitation_dialog" });
const review = terminal({ id: "t8", kind: "claude", pullRequest: 20, title: "Add gears", waitKind: "idle_prompt" });

function open(state: Partial<State>, route = "") {
  const api = installFakeApi({ repos: [repo("acme/widgets")], jobs: [], ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route ? `&${route}` : ""}`);
  render(<App />);
  return api;
}

const tab = (name: RegExp) => screen.getByRole("tab", { name });
const needsYou = () => screen.findByRole("region", { name: "Needs you" });
const items = async () => within(await needsYou()).getAllByRole("listitem");
const fullWindow = async (name: string) => {
  const win = await screen.findByRole("article", { name });
  await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
  return win;
};

function scrolled(y: number) {
  Object.defineProperty(window, "scrollY", { value: y, configurable: true, writable: true });
  const to = vi.fn();
  vi.stubGlobal("scrollTo", to);
  return to;
}

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
  screenWidth(390);
});
afterEach(() => {
  Object.defineProperty(window, "scrollY", { value: 0, configurable: true, writable: true });
});

describe("the console on a phone: the Overview tab", () => {
  it("is first in the tab bar, and where the console opens, badged with how many need you", async () => {
    const api = open({ jobs: [asking, merging], needsYou: [waits(asking), waits(merging)] });
    await needsYou();
    expect(screen.getAllByRole("tab").map((t) => t.getAttribute("aria-label"))).toEqual(["Overview, 2 need you", "Repos", "Windows"]);
    expect(tab(/^Overview/)).toHaveAttribute("aria-selected", "true");
    expect(within(tab(/^Overview/)).getByText("2")).toBeInTheDocument();
    expect(tab(/^Windows/).querySelector(".tab-badge")).toBeNull();
    expect(document.querySelector("aside.side")).not.toBeVisible();
    expect(screen.queryByRole("list", { name: "Windows" })).not.toBeInTheDocument();

    api.state = { ...api.state, jobs: [asking], needsYou: [waits(asking)] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" }));
    await waitFor(() => expect(tab(/^Overview/)).toHaveAccessibleName("Overview, 1 needs you"));
    api.state = { ...api.state, jobs: [], needsYou: [] };
    fireEvent.click(screen.getByRole("button", { name: "Resume starting" }));
    await waitFor(() => expect(tab(/^Overview/)).toHaveAccessibleName("Overview"));
    // nothing waits: the section goes
    expect(screen.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
  });

  it("lists what needs you by title, the longest waiting first and one with no known time last", async () => {
    const note = "trusting covers the whole repository";
    open({
      jobs: [job({ id: "j1", title: "Runs by itself" }), asking, merging],
      terminals: [triage, review, terminal({ id: "t1" })],
      // in the server's order, which has no known time first
      needsYou: [
        { terminal: "t8", name: review.name, repo: review.repo, why: "waits for your input" },
        waits(merging, { since: ago(3 * 60 + 5), why: "its pull request waits for your Merge click" }),
        { terminal: "t7", name: triage.name, repo: triage.repo, why: "has a question", since: ago(12) },
        waits(asking, { since: ago(0), note }),
      ],
    });
    const [first, second, third, last, ...rest] = await items();
    expect(rest).toEqual([]);
    expect(first).toHaveTextContent(/Saved carts.*acme\/widgets.*for 3 h 5 min.*its pull request waits for your Merge click/);
    expect(within(first!).getByRole("link", { name: "#3" })).toHaveAttribute("href", "https://github.com/acme/widgets/issues/3");
    expect(within(first!).getByRole("link", { name: "Pull request #12" })).toHaveAttribute("href", merging.prUrl);
    expect(second).toHaveTextContent(/Gears squeak.*for 12 min.*has a question/);
    expect(within(second!).getByRole("link", { name: "#9" })).toBeInTheDocument();
    expect(third).toHaveTextContent(/Gift cards at checkout.*for under a minute.*asks a question trusting covers the whole repository/);
    expect(within(third!).getAllByRole("link").map((a) => a.textContent)).toEqual(["#2", "#5"]);
    expect(last).toHaveTextContent(/Add gears.*waits for your input/);
    expect(last).not.toHaveTextContent(/for \d|for under/);
    expect(within(last!).getByRole("link", { name: "Pull request #20" })).toHaveAttribute("href", "https://github.com/acme/widgets/pull/20");
  });

  it("has the time and links together under the repo, then why, which a screen reader gets with the time", async () => {
    open({
      jobs: [merging],
      terminals: [review],
      needsYou: [waits(merging, { since: ago(5) }), { terminal: "t8", name: review.name, repo: review.repo, why: "waits for your input" }],
    });
    const [first, last] = await items();
    expect(facts(first!)).toBe("for 5 min · #3 · #12");
    expect(facts(last!)).toBe("#20"); // no known time
    expect(first!.querySelector(".overview-facts")!.nextElementSibling).toHaveTextContent(/^asks a question$/);
    expect(within(first!).getByRole("button", { name: /Saved carts/ })).toHaveAccessibleDescription("for 5 min asks a question");
  });

  it("counts time by the Mac's clock, not the phone's", async () => {
    const tenMinutesOn = new Date(Date.now() + 10 * 60_000).toISOString(); // the phone is ten minutes behind
    const running = job({ id: "j1", title: "Runs by itself", started: ago(0) });
    open({ answeredAt: tenMinutesOn, jobs: [running, asking], needsYou: [waits(asking, { since: ago(0) })] });
    expect((await items())[0]).toHaveTextContent("for 10 min");
    expect(screen.getByRole("region", { name: "Running now" })).toHaveTextContent("for 10 min");
  });

  it("opens at its top from another tab", async () => {
    open({ jobs: [asking], needsYou: [waits(asking)] });
    await needsYou();
    fireEvent.click(tab(/^Repos/));
    const to = scrolled(800);
    fireEvent.click(tab(/^Overview/));
    expect(to).toHaveBeenLastCalledWith(0, 0);
  });

  it("points to Repos with no repos and nothing to list, and not once there is a repo", async () => {
    const api = open({ repos: [] });
    const go = await screen.findByRole("button", { name: "Go to Repos" });
    api.state = { ...api.state, repos: [repo("acme/widgets")] };
    fireEvent.click(go);
    expect(tab(/^Repos/)).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("region", { name: "Repos" })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" }));
    await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(tab(/^Overview/));
    expect(screen.queryByRole("button", { name: "Go to Repos" })).not.toBeInTheDocument();
  });

  it("lists what needs you with no repos too", async () => {
    open({ repos: [], jobs: [asking], needsYou: [waits(asking)] });
    expect(await items()).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Go to Repos" })).not.toBeInTheDocument();
  });

  it("isn't on the desktop", async () => {
    screenWidth(1400);
    open({ jobs: [asking], needsYou: [waits(asking)] });
    expect(await screen.findByRole("article", { name: "widgets-spec-2" })).toBeInTheDocument();
    expect(screen.queryByText("Gift cards at checkout")).not.toBeInTheDocument();
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
  });
});

describe("a window opened from Overview", () => {
  const two = { jobs: [asking, merging], needsYou: [waits(asking, { since: ago(9) }), waits(merging)] };
  const row = async (title: string) => within(await needsYou()).getByRole("button", { name: new RegExp(title) });

  it.each([
    ["the back chevron", () => fireEvent.click(screen.getByRole("button", { name: "Back to Overview" }))],
    ["the browser's Back", () => act(() => window.history.back())],
  ])("goes back to Overview by %s, at the scroll position left", async (_, back) => {
    const to = scrolled(340);
    open(two);
    fireEvent.click(await row("Gift cards"));
    const win = await fullWindow("widgets-spec-2");
    expect(window.location.hash).toBe("#/job/j2");
    expect(within(win).getByRole("button", { name: "Back to Overview" })).toBeInTheDocument();
    expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
    back();
    await needsYou();
    expect(tab(/^Overview/)).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(to).toHaveBeenLastCalledWith(0, 340);
  });

  it("goes back to the scroll position left after the browser's Forward too", async () => {
    const to = scrolled(340);
    open(two);
    fireEvent.click(await row("Gift cards"));
    await fullWindow("widgets-spec-2");
    act(() => window.history.back());
    await needsYou();
    to.mockClear();
    act(() => window.history.forward());
    await fullWindow("widgets-spec-2");
    act(() => window.history.back());
    await needsYou();
    expect(to).toHaveBeenLastCalledWith(0, 340);
  });

  it("goes back to where the tab was last scrolled, not to where an earlier window was opened", async () => {
    const to = scrolled(340);
    open(two);
    fireEvent.click(await row("Gift cards"));
    await fullWindow("widgets-spec-2");
    act(() => window.history.back());
    await needsYou();
    window.scrollY = 800;
    fireEvent.scroll(window);
    act(() => window.history.forward());
    await fullWindow("widgets-spec-2");
    act(() => window.history.back());
    await needsYou();
    expect(to).toHaveBeenLastCalledWith(0, 800);
  });

  it("leaves Windows at its top when a notification's tap opens a window over it there, after a row opened one further down", async () => {
    const to = scrolled(340);
    open(two);
    fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
    fireEvent.click(within(await screen.findByRole("list", { name: "Windows" })).getAllByRole("button")[0]!);
    fireEvent.click(await screen.findByRole("button", { name: "Back to the windows" }));
    await screen.findByRole("list", { name: "Windows" });
    expect(to).toHaveBeenLastCalledWith(0, 340);
    to.mockClear();
    window.scrollY = 0;
    fireEvent.scroll(window);
    act(() => {
      window.location.hash = "#/job/j3";
    });
    await fullWindow("widgets-spec-3");
    fireEvent.click(screen.getByRole("button", { name: "Back to the windows" }));
    await screen.findByRole("list", { name: "Windows" });
    expect(to).not.toHaveBeenCalled();
  });

  it("opens a terminal's, and one whose window closed again", async () => {
    open({ terminals: [triage], needsYou: [{ terminal: "t7", name: triage.name, repo: triage.repo, why: "has a question" }] });
    fireEvent.click(await row("Gears squeak"));
    await fullWindow(triage.name);
    await waitFor(() => expect(sockets).toHaveLength(1));
    act(() => sockets[0]!.socket.onclose?.({ code: 4000 }));
    // its window gone, Overview shows again, its row still there
    fireEvent.click(await row("Gears squeak"));
    await fullWindow(triage.name);
    expect(sockets).toHaveLength(2);
  });

  it("goes back to Windows once opened from there, not to where Overview was scrolled", async () => {
    const to = scrolled(340);
    open(two);
    fireEvent.click(await row("Gift cards"));
    fireEvent.click(await screen.findByRole("button", { name: "Back to Overview" }));
    await needsYou();
    to.mockClear();
    scrolled(0);
    fireEvent.click(tab(/^Windows/));
    fireEvent.click(within(await screen.findByRole("list", { name: "Windows" })).getAllByRole("button")[0]!);
    fireEvent.click(await screen.findByRole("button", { name: "Back to the windows" }));
    await screen.findByRole("list", { name: "Windows" });
    expect(tab(/^Windows/)).toHaveAttribute("aria-selected", "true");
    expect(to).not.toHaveBeenCalled();
  });

  it("has Windows behind it when a notification's tap opened it over Overview, or the page loaded at it", async () => {
    open(two);
    await needsYou();
    act(() => {
      window.location.hash = "#/job/j2";
    });
    await fullWindow("widgets-spec-2");
    fireEvent.click(screen.getByRole("button", { name: "Back to the windows" }));
    await screen.findByRole("list", { name: "Windows" });
    expect(tab(/^Windows/)).toHaveAttribute("aria-selected", "true");
  });

  it("isn't offered for a waiting job that isn't live, which keeps its buttons", async () => {
    const stuck = job({ ...merging, id: "j4", name: "widgets-spec-4", title: "Stuck merge", status: "merge-stuck", live: false });
    open({ jobs: [stuck], needsYou: [waits(stuck)] });
    const [item] = await items();
    expect(item).toHaveTextContent("Stuck merge");
    expect(within(item!).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual(["Merge widgets-spec-4"]);
  });
});

describe("the buttons on Overview's rows", () => {
  it("merge a job's pull request from its row, opening no window", async () => {
    const api = open({ jobs: [merging], needsYou: [waits(merging)] });
    fireEvent.click(within(await needsYou()).getByRole("button", { name: "Merge widgets-spec-3" }));
    await waitFor(() => expect(api.calls).toContainEqual({ method: "POST", path: "/api/merge", token: FAKE_TOKEN, body: { id: "j3" } }));
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });

  it("say why a click was refused", async () => {
    const api = open({ jobs: [merging], needsYou: [waits(merging)] });
    api.mergeRefusal = refusals.mergeNotWaiting;
    fireEvent.click(within(await needsYou()).getByRole("button", { name: "Merge widgets-spec-3" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.mergeNotWaiting.error);
  });

  it.each([
    [/^Close #11/, "/api/close-built", { id: "j5", numbers: [11] }],
    [/^End job/, "/api/end-job", { id: "j5" }],
  ])("end a job with nothing to build: %s", async (name, path, body) => {
    const built = job({ id: "j5", numbers: [11, 12], status: "nothing-to-build", waiting: "merged by hand", nothingToBuild: true, built: [11] });
    const api = open({ jobs: [built], needsYou: [waits(built)] });
    fireEvent.click(within(await needsYou()).getByRole("button", { name }));
    await waitFor(() => expect(api.calls).toContainEqual({ method: "POST", path, token: FAKE_TOKEN, body }));
  });
});
