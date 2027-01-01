import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { State } from "../api";
import { App } from "../App";
import { job, repo } from "../test/builders";
import { FAKE_TOKEN, installFakeApi } from "../test/fakeApi";
import { facts } from "../test/overviewFacts";
import { screenWidth } from "../test/screen";

// Overview's Up next, on a phone: the next item of each repo, and the way from it to the repo's card in Repos.

const upNext: State["upNext"] = [
  { repo: "acme/tools", numbers: [31, 32], title: "Sharper saws", auto: "on" },
  { repo: "acme/api", numbers: [21], title: "Plans", auto: "paused" },
  { repo: "acme/gadgets", numbers: [7], title: "Coupons", auto: "off" },
  { repo: "acme/widgets", numbers: [3], title: "Gears", auto: "off" },
];
const repos = ["acme/api", "acme/gadgets", "acme/tools", "acme/widgets"].map((name) => repo(name));

function open(state: Partial<State>) {
  const api = installFakeApi({ repos, ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return api;
}

const section = () => screen.findByRole("region", { name: "Up next" });
const card = (name: string) => screen.getByRole("region", { name });
const toggle = (name: string) => within(card(name)).getByRole("button", { name });

// scrolls records what is scrolled into view, and whether it was open by then.
function scrolls() {
  const seen: { name: string | null; open: string | undefined }[] = [];
  Element.prototype.scrollIntoView = vi.fn(function (this: HTMLElement) {
    seen.push({ name: this.getAttribute("aria-labelledby"), open: this.dataset.open });
  });
  return seen;
}

beforeEach(() => {
  screenWidth(390);
  return () => {
    delete (Element.prototype as Partial<Element>).scrollIntoView;
  };
});

describe("Up next in a phone's Overview", () => {
  it("lists every repo's next item in the server's order, with its repo, numbers, title and Auto", async () => {
    open({ upNext });
    const rows = within(await section()).getAllByRole("listitem");
    expect(rows).toHaveLength(4);
    expect(rows[0]).toHaveTextContent(/Sharper saws.*acme\/tools.*Auto on.*#31 #32/);
    expect(rows[1]).toHaveTextContent(/Plans.*acme\/api.*Auto paused.*#21/);
    expect(rows[2]).toHaveTextContent(/Coupons.*acme\/gadgets.*Auto off.*#7/);
    expect(rows[3]).toHaveTextContent(/Gears.*acme\/widgets.*Auto off.*#3/);
    expect(facts(rows[0]!)).toBe("#31 #32");
    expect(facts(rows[1]!)).toBe("#21");
    expect(within(rows[0]!).getByRole("link", { name: "#32" })).toHaveAttribute("href", "https://github.com/acme/tools/issues/32");
    expect(await section()).not.toHaveTextContent("Auto is paused in every repo");
  });

  it.each([
    ["the global Pause", { paused: true }],
    ["a memory pause", { autoHeld: true, memoryPausedOn: [""] }],
  ])("says when Auto is paused in every repo by %s, with nothing next too", async (_, pause) => {
    const api = open({ upNext, ...pause });
    expect(await section()).toHaveTextContent("Auto is paused in every repo.");
    api.state = { ...api.state, upNext: [] };
    fireEvent.click(screen.getByRole("button", { name: /^(Pause all|Resume) starting$/ }));
    await waitFor(() => expect(screen.queryByText("Gears")).not.toBeInTheDocument());
    if ("autoHeld" in pause) expect(await section()).toHaveTextContent("Auto is paused in every repo.");
    else expect(screen.queryByRole("region", { name: "Up next" })).not.toBeInTheDocument();
  });

  it("is gone when nothing is next and Auto isn't paused", async () => {
    open({ upNext: [] });
    await screen.findByRole("tab", { name: "Overview" });
    expect(screen.queryByRole("region", { name: "Up next" })).not.toBeInTheDocument();
  });

  it("goes to the repo's card in Repos at a tap, opened and scrolled into view, and starts nothing", async () => {
    const seen = scrolls();
    const api = open({ upNext, jobs: [job({ repo: "acme/api" })] });
    fireEvent.click(within(await section()).getByRole("button", { name: /Gears/ }));
    expect(screen.getByRole("tab", { name: "Repos" })).toHaveAttribute("aria-selected", "true");
    expect(card("acme/widgets")).toBeVisible();
    expect(toggle("acme/widgets")).toHaveAttribute("aria-expanded", "true");
    expect(toggle("acme/gadgets")).toHaveAttribute("aria-expanded", "false");
    expect(seen).toEqual([{ name: "repo-acme-widgets", open: "true" }]);
    expect(api.calls.filter((c) => c.method !== "GET")).toEqual([]);

    // folded by hand since, it opens again; and stays foldable
    fireEvent.click(toggle("acme/widgets"));
    expect(toggle("acme/widgets")).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(screen.getByRole("tab", { name: "Overview" }));
    fireEvent.click(within(await section()).getByRole("button", { name: /Gears/ }));
    expect(toggle("acme/widgets")).toHaveAttribute("aria-expanded", "true");
    expect(seen).toHaveLength(2);
  });

  it("leaves a card that is open already open", async () => {
    const seen = scrolls();
    open({ upNext, jobs: [job({ repo: "acme/api" })] });
    fireEvent.click(within(await section()).getByRole("button", { name: /Plans/ }));
    expect(toggle("acme/api")).toHaveAttribute("aria-expanded", "true");
    expect(seen).toEqual([{ name: "repo-acme-api", open: "true" }]);
  });
});
