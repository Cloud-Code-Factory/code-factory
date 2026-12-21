import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRows, showView } from "./test/views";
import { job, repo as repoOf } from "./test/builders";
import { account } from "./test/builders";

// A repo panel's header toggles it: only the repo of the latest started job is open at first (or the first repo,
// with no jobs), and a repo the operator toggled by hand keeps that state in this browser.

const widgets: RepoState = repoOf("acme/widgets", {
  account: "",
  queue: [
    { kind: "spec", number: 3, title: "Spec: gears" },
    { kind: "spec", number: 4, title: "Spec: cogs" },
    { kind: "spec", number: 5, title: "Spec: belts" },
  ],
  auto: true,
  sessionsAtOnce: 1,
  slotsHeld: 0,
  pauses: [],
});

const gadgets: RepoState = {
  ...widgets,
  name: "acme/gadgets",
  queue: [],
  auto: false,
};

const personal = account({ usageCap: 0 });
const work = account({ name: "work", configDir: "/Users/me/.claude-work", usageCap: 0 });

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

async function toggle(name: string) {
  const p = await screen.findByRole("region", { name });
  return within(p).getByRole("button", { name: `${name}` });
}

describe("collapsing repo panels", () => {
  it("opens only the repo of the latest started job", async () => {
    installFakeApi({
      repos: [widgets, gadgets],
      jobs: [
        job({ id: "a", status: "running", started: "2026-12-17T10:00:00Z" }),
        job({
          id: "b",
          repo: "acme/gadgets",
          name: "gadgets-spec-2",
          numbers: [2],
          status: "done",
          live: false,
          started: "2026-12-17T11:00:00Z",
        }),
      ],
    });
    openLink();
    render(<App />);
    expect(await toggle("acme/gadgets")).toHaveAttribute("aria-expanded", "true");
    expect(await toggle("acme/widgets")).toHaveAttribute("aria-expanded", "false");
    const w = screen.getByRole("region", { name: "acme/widgets" });
    expect(within(w).queryByRole("list", { name: "Queue" })).not.toBeInTheDocument();
    const g = screen.getByRole("region", { name: "acme/gadgets" });
    expect(within(g).getByText("Nothing ready.")).toBeVisible();
  });

  it("opens only the first repo when there are no jobs", async () => {
    installFakeApi({ repos: [widgets, gadgets] });
    openLink();
    render(<App />);
    expect(await toggle("acme/widgets")).toHaveAttribute("aria-expanded", "true");
    expect(await toggle("acme/gadgets")).toHaveAttribute("aria-expanded", "false");
    expect(
      within(screen.getByRole("region", { name: "acme/widgets" })).getByRole("list", { name: "Queue" }),
    ).toBeVisible();
  });

  it("toggles on a click of its header, and keeps a hand-toggled state after a reload", async () => {
    installFakeApi({ repos: [widgets, gadgets] });
    openLink();
    const { unmount } = render(<App />);
    fireEvent.click(await toggle("acme/widgets"));
    fireEvent.click(await toggle("acme/gadgets"));
    expect(await toggle("acme/widgets")).toHaveAttribute("aria-expanded", "false");
    expect(await toggle("acme/gadgets")).toHaveAttribute("aria-expanded", "true");

    unmount();
    render(<App />);
    expect(await toggle("acme/widgets")).toHaveAttribute("aria-expanded", "false");
    expect(await toggle("acme/gadgets")).toHaveAttribute("aria-expanded", "true");
  });

  it("opens the repo of a job just started, unless that repo was toggled by hand", async () => {
    installFakeApi({ repos: [gadgets, widgets] });
    openLink();
    render(<App />);
    expect(await toggle("acme/widgets")).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(await toggle("acme/widgets"));
    const w = screen.getByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(w).getByRole("button", { name: "Start #3" }));
    await jobRows();
    await showView("Repos");
    // widgets was opened by hand, so it stays open; gadgets, never toggled, follows the latest job away from it.
    expect(await toggle("acme/widgets")).toHaveAttribute("aria-expanded", "true");
    expect(await toggle("acme/gadgets")).toHaveAttribute("aria-expanded", "false");
  });

  it("sums up a collapsed repo in its header: queue, live jobs, needs you and Auto", async () => {
    installFakeApi({
      repos: [gadgets, widgets],
      jobs: [
        job({
          id: "a",
          repo: "acme/widgets",
          status: "running",
          started: "2026-12-17T09:00:00Z",
        }),
        job({
          id: "b",
          repo: "acme/widgets",
          name: "widgets-spec-2",
          numbers: [2],
          status: "needs-you",
          waitsOnYou: true,
          started: "2026-12-17T09:30:00Z",
        }),
        job({
          id: "c",
          repo: "acme/gadgets",
          name: "gadgets-spec-7",
          numbers: [7],
          status: "done",
          live: false,
          started: "2026-12-17T11:00:00Z",
        }),
      ],
    });
    openLink();
    render(<App />);
    await toggle("acme/widgets");
    const w = within(screen.getByRole("region", { name: "acme/widgets" })).getByLabelText("Summary");
    expect(w).toHaveTextContent("3 ready");
    expect(w).toHaveTextContent("2 live");
    expect(within(w).getByLabelText("Needs you")).toBeInTheDocument();
    expect(w).toHaveTextContent("Auto on");

    // gadgets is open, so no summary; collapsed, it leaves out its empty queue and its zero live jobs.
    expect(
      within(screen.getByRole("region", { name: "acme/gadgets" })).queryByLabelText("Summary"),
    ).not.toBeInTheDocument();
    fireEvent.click(await toggle("acme/gadgets"));
    const g = within(screen.getByRole("region", { name: "acme/gadgets" })).getByLabelText("Summary");
    expect(g).toHaveTextContent(/^Auto off$/);
    expect(within(g).queryByLabelText("Needs you")).not.toBeInTheDocument();
  });

  it("keeps a choice made inside a repo through collapsing and expanding it", async () => {
    installFakeApi({ repos: [widgets], accounts: [personal, work] });
    openLink();
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.change(within(p).getByRole("combobox", { name: "Start on" }), {
      target: { value: "work" },
    });
    fireEvent.click(await toggle("acme/widgets"));
    expect(within(p).queryByRole("combobox", { name: "Start on" })).not.toBeInTheDocument();
    fireEvent.click(await toggle("acme/widgets"));
    expect(within(p).getByRole("combobox", { name: "Start on" })).toHaveValue("work");
  });

  it("puts the Settings gear last in the header, after a collapsed repo's summary", async () => {
    installFakeApi({ repos: [widgets, gadgets] });
    openLink();
    render(<App />);
    const head = (name: string) => {
      const p = screen.getByRole("region", { name });
      return { p, kids: [...p.querySelector(".repo-head")!.children] };
    };
    await toggle("acme/widgets");

    // widgets is open: the name, then the gear.
    const open = head("acme/widgets");
    expect(open.kids.at(-1)).toBe(within(open.p).getByRole("button", { name: "Settings for acme/widgets" }));

    // gadgets is collapsed: the name, the summary, then the gear.
    const shut = head("acme/gadgets");
    expect(shut.kids).toEqual([
      shut.p.querySelector("h2"),
      within(shut.p).getByLabelText("Summary"),
      within(shut.p).getByRole("button", { name: "Settings for acme/gadgets" }),
    ]);
  });
});
