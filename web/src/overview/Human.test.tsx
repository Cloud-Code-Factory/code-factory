import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { ListedIssue, State } from "../api";
import { App } from "../App";
import { job, repo } from "../test/builders";
import { FAKE_TOKEN, installFakeApi } from "../test/fakeApi";
import { resetTerminals, sizeTheDesk } from "../test/fakeTerminal";
import { facts } from "../test/overviewFacts";
import { screenWidth } from "../test/screen";
import { showView } from "../test/views";

// Overview's Human section, on a phone and in the desktop's side panel: every repo's human issues in one list, and the
// way from one to its repo's card.

const human = (number: number, title: string, day: number, more: Partial<ListedIssue> = {}): ListedIssue => ({
  number,
  title,
  createdAt: `2026-11-${String(day).padStart(2, "0")}T10:00:00Z`,
  ...more,
});
const api = repo("acme/api", { human: [human(70, "Renew the domain", 2, { mine: true }), human(71, "Call the bank", 9)] });
const widgets = repo("acme/widgets", {
  human: [human(3, "Test on a real phone", 5), human(4, "Sign up for mail", 11, { mine: true })],
  waiting: [human(8, "Announce the launch", 1)],
});
const oldestFirst = ["Renew the domain", "Test on a real phone", "Call the bank", "Sign up for mail"];
const many = repo("acme/widgets", { human: [1, 2, 3, 4, 5, 6, 7].map((n) => human(n, `Chore ${n}`, n)) });

function open(state: Partial<State>) {
  const fake = installFakeApi({ repos: [api, widgets], jobs: [], ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return fake;
}

const section = () => screen.findByRole("region", { name: "Human" });
const noSection = () => expect(screen.queryByRole("region", { name: "Human" })).not.toBeInTheDocument();
const rows = async () => within(await section()).getAllByRole("listitem");
const titles = async () => (await rows()).map((li) => li.querySelector(".overview-title")!.textContent);
const row = async (title: string) => within(await section()).getByRole("button", { name: new RegExp(title) });
const card = (name: string) => screen.getByRole("region", { name });
const toggle = (name: string) => within(card(name)).getByRole("button", { name });
const heading = (name: string) => within(card(name)).getByRole("button", { name: /^Human \(/ });
const readAgain = () => fireEvent.click(screen.getByRole("button", { name: /^(Pause all|Resume) starting$/ }));

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
  return () => {
    delete (Element.prototype as Partial<Element>).scrollIntoView;
  };
});

const phone = {
  device: "a phone",
  width: 390,
  overview: async () => void fireEvent.click(await screen.findByRole("tab", { name: /^Overview/ })),
  repos: async () => void fireEvent.click(await screen.findByRole("tab", { name: "Repos" })),
};
const desktop = { device: "the desktop", width: 1400, overview: async () => void (await showView("Overview")), repos: async () => void (await showView("Repos")) };

describe.each([phone, desktop])("Human in Overview on $device", ({ width, overview, repos }) => {
  beforeEach(() => {
    screenWidth(width);
  });

  it("lists every repo's human issues, the oldest first, each with its repo and link, and no waiting ones", async () => {
    open({});
    await overview();
    expect(await titles()).toEqual(oldestFirst);
    const first = (await rows())[0]!;
    expect(first).toHaveTextContent("acme/api");
    expect(facts(first)).toBe("#70");
    expect(within(first).getByRole("link", { name: "#70" })).toHaveAttribute("href", "https://github.com/acme/api/issues/70");
    expect(screen.queryByRole("button", { name: /Announce the launch/ })).not.toBeInTheDocument();
    expect(within(await section()).queryByRole("button", { name: /^Show/ })).not.toBeInTheDocument();
  });

  it("comes after Up next and before Machines, and isn't there with no human issue", async () => {
    const fake = open({ upNext: [{ repo: "acme/api", numbers: [21], title: "Plans", auto: "off" }], accounts: [] });
    await overview();
    await section();
    const names = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(names.slice(names.indexOf("Up next"), names.indexOf("Up next") + 3)).toEqual(["Up next", "Human", "Machines"]);
    fake.state = { ...fake.state, repos: [{ ...widgets, human: [] }] };
    readAgain();
    await waitFor(noSection);
  });

  it("shows the first 5 until Show all, and Show fewer undoes it", async () => {
    open({ repos: [many] });
    await overview();
    expect(await titles()).toEqual(["Chore 1", "Chore 2", "Chore 3", "Chore 4", "Chore 5"]);
    fireEvent.click(within(await section()).getByRole("button", { name: "Show all 7" }));
    expect(await rows()).toHaveLength(7);

    // still so after a look at the repo's card
    await repos();
    await overview();
    expect(await rows()).toHaveLength(7);
    fireEvent.click(within(await section()).getByRole("button", { name: "Show fewer" }));
    expect(await rows()).toHaveLength(5);
  });

  it("shows only yours of a repo whose card is on Mine, as the switch goes", async () => {
    open({ jobs: [job({ repo: "acme/widgets" })] }); // so that its card starts unfolded
    await repos();
    await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(heading("acme/widgets"));
    const pick = (name: string) =>
      fireEvent.click(within(within(card("acme/widgets")).getByRole("group", { name: "Which human issues" })).getByRole("button", { name }));
    pick("Mine");
    await overview();
    expect(await titles()).toEqual(["Renew the domain", "Call the bank", "Sign up for mail"]);
    await repos();
    pick("All");
    await overview();
    expect(await titles()).toEqual(oldestFirst);
  });

  it("goes to the repo's card at a click, unfolded and scrolled to, with Human open, and starts nothing", async () => {
    const seen: object[] = [];
    Element.prototype.scrollIntoView = vi.fn(function (this: HTMLElement) {
      seen.push({ card: this.getAttribute("aria-labelledby"), open: this.dataset.open, human: this.querySelector("[aria-label=Human]") !== null });
    });
    const fake = open({ jobs: [job({ repo: "acme/api" })] }); // so that acme/widgets starts folded
    await overview();
    fireEvent.click(await row("Test on a real phone"));
    const landed = { card: "repo-acme-widgets", open: "true", human: true };
    expect(card("acme/widgets")).toBeVisible();
    expect(toggle("acme/widgets")).toHaveAttribute("aria-expanded", "true");
    expect(heading("acme/widgets")).toHaveAttribute("aria-expanded", "true");
    expect(heading("acme/api")).toHaveAttribute("aria-expanded", "false");
    expect(seen).toEqual([landed]);

    // closed and folded by hand since, both open again; and open already, both stay so
    fireEvent.click(heading("acme/widgets"));
    fireEvent.click(toggle("acme/widgets"));
    for (let i = 0; i < 2; i++) {
      await overview();
      fireEvent.click(await row("Sign up for mail"));
      expect(heading("acme/widgets")).toHaveAttribute("aria-expanded", "true");
    }
    expect(seen).toEqual([landed, landed, landed]);
    expect(fake.calls.filter((c) => c.method !== "GET")).toEqual([]);
  });

  it("isn't something that needs you: all is quiet, with no dot, badge or chip", async () => {
    open({});
    await overview();
    await section();
    expect(screen.getByText(/^All quiet/)).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /needs? you/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: /needs? you/i })).not.toBeInTheDocument();
    expect(screen.queryByRole("img", { name: "Needs you" })).not.toBeInTheDocument();
  });

  it("names an issue with no title by its number, last, as while its repo's queue isn't read", async () => {
    open({ repos: [repo("acme/api", { human: [{ number: 5, title: "" }] }), widgets] });
    await overview();
    expect(await titles()).toEqual(["Test on a real phone", "Sign up for mail", "Issue #5"]);
  });

  it("ignores a click just after its rows moved, and a double-click's second", async () => {
    Element.prototype.scrollIntoView = vi.fn();
    const queued = { ...widgets, queue: [{ kind: "spec" as const, number: 33, title: "Gears" }] };
    const fake = open({ repos: [queued] });
    await overview();
    await section();
    const clock = vi.spyOn(performance, "now").mockReturnValue(1e6);
    fake.state = { ...fake.state, repos: [{ ...queued, human: [human(2, "Buy a phone", 1), ...queued.human] }] };
    readAgain();
    const at = { detail: 1, clientX: 300, clientY: 200 };
    fireEvent.click(await row("Buy a phone"), at);
    await section(); // still on Overview
    expect(screen.queryByRole("button", { name: /^Start .*33$/ })).not.toBeInTheDocument();
    clock.mockReturnValue(1e6 + 600);

    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const settled = within(screen.getByRole("region", { name: "Human" })).getByRole("button", { name: /Buy a phone/ });
    fireEvent.click(settled, at);
    const start = screen.getByRole("button", { name: /^Start .*33$/ });
    fireEvent.click(start, { ...at, detail: 2 });
    expect(start).toBeEnabled();
    act(() => void vi.advanceTimersByTime(600)); // no later click is swallowed
    vi.useRealTimers();
    clock.mockRestore();
    expect(fake.calls.filter((c) => c.method !== "GET" && c.path !== "/api/pause")).toEqual([]);
  });
});
