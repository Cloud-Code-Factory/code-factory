import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { HeldIssue, QueueItem, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRow, showView } from "./test/views";
import { repo as repoOf } from "./test/builders";

// A big repo: the queue shows its head until Show all, Queue, Held out and Skipped are collapsible sections that
// count their items, an open section scrolls inside itself, and past 10 items in all a filter narrows all three.

function spec(n: number, title = `Spec ${n}`): QueueItem {
  return { kind: "spec", number: n, title };
}

function held(n: number, title = `Held ${n}`): HeldIssue {
  return { number: n, title, reason: "blocked by #1, which isn't labelled ready-for-agent" };
}

function bigRepo(queue: number, h = 0, s = 0): RepoState {
  return repoOf("acme/widgets", {
    queue: Array.from({ length: queue }, (_, i) => spec(100 + i)),
    held: Array.from({ length: h }, (_, i) => held(300 + i)),
    skipped: Array.from({ length: s }, (_, i) => spec(500 + i)),
  });
}

function show() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  return render(<App />);
}

async function panel() {
  return screen.findByRole("region", { name: "acme/widgets" });
}

function rows(p: HTMLElement, name: string) {
  return within(within(p).getByRole("list", { name })).getAllByRole("listitem").filter((li) => li.parentElement?.getAttribute("aria-label") === name);
}

describe("a repo panel with many items", () => {
  it("shows the queue's first 10 items, and Show all and Show fewer switch between them and the whole queue", async () => {
    installFakeApi({ repos: [bigRepo(25)] });
    show();
    const p = await panel();
    expect(rows(p, "Queue")).toHaveLength(10);
    expect(rows(p, "Queue")[0]).toHaveTextContent("#100");
    expect(rows(p, "Queue")[9]).toHaveTextContent("#109");

    fireEvent.click(within(p).getByRole("button", { name: "Show all 25" }));
    expect(rows(p, "Queue")).toHaveLength(25);
    fireEvent.click(within(p).getByRole("button", { name: "Show fewer" }));
    expect(rows(p, "Queue")).toHaveLength(10);
  });

  it("has no Show all for a queue of 10 or fewer", async () => {
    installFakeApi({ repos: [bigRepo(10)] });
    show();
    const p = await panel();
    expect(rows(p, "Queue")).toHaveLength(10);
    expect(within(p).queryByRole("button", { name: /Show all/ })).not.toBeInTheDocument();
  });

  it("counts each section in its heading, starts Held out and Skipped collapsed, and opens them on a click", async () => {
    installFakeApi({ repos: [bigRepo(24, 57, 12)] });
    show();
    const p = await panel();
    const queue = within(p).getByRole("button", { name: "Queue (24)" });
    const heldOut = within(p).getByRole("button", { name: "Held out (57)" });
    const skipped = within(p).getByRole("button", { name: "Skipped (12)" });
    expect(queue).toHaveAttribute("aria-expanded", "true");
    expect(heldOut).toHaveAttribute("aria-expanded", "false");
    expect(skipped).toHaveAttribute("aria-expanded", "false");
    expect(within(p).queryByRole("list", { name: "Held out" })).not.toBeInTheDocument();
    expect(within(p).queryByRole("list", { name: "Skipped" })).not.toBeInTheDocument();

    fireEvent.click(heldOut);
    expect(heldOut).toHaveAttribute("aria-expanded", "true");
    expect(rows(p, "Held out")).toHaveLength(57);
    fireEvent.click(skipped);
    expect(rows(p, "Skipped")).toHaveLength(12);
    fireEvent.click(queue);
    expect(within(p).queryByRole("list", { name: "Queue" })).not.toBeInTheDocument();
  });

  it("keeps each section's state and Show all through a poll and the panel mounted again", async () => {
    installFakeApi({ repos: [bigRepo(25, 3, 2)] });
    const { unmount } = show();
    let p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Held out (3)" }));
    fireEvent.click(within(p).getByRole("button", { name: "Show all 25" }));
    // A skip reads the state again, as a poll does.
    fireEvent.click(within(p).getByRole("button", { name: "Skip #124" }));
    expect(await within(p).findByRole("button", { name: "Skipped (3)" })).toHaveAttribute("aria-expanded", "false");
    expect(within(p).getByRole("button", { name: "Held out (3)" })).toHaveAttribute("aria-expanded", "true");
    expect(rows(p, "Queue")).toHaveLength(24);

    unmount();
    show();
    p = await panel();
    expect(within(p).getByRole("button", { name: "Held out (3)" })).toHaveAttribute("aria-expanded", "true");
    expect(within(p).getByRole("button", { name: "Show fewer" })).toBeInTheDocument();
    expect(rows(p, "Queue")).toHaveLength(24);
  });

  it("gives each open section a scroll container of its own", async () => {
    installFakeApi({ repos: [bigRepo(25, 3, 2)] });
    show();
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Held out (3)" }));
    fireEvent.click(within(p).getByRole("button", { name: "Skipped (2)" }));
    for (const name of ["Queue", "Held out", "Skipped"]) {
      expect(within(p).getByRole("list", { name })).toHaveClass("section-scroll");
    }
  });

  it("offers a filter only past 10 items across the queue, held out and skipped", async () => {
    installFakeApi({ repos: [bigRepo(6, 2, 2)] });
    const { unmount } = show();
    let p = await panel();
    expect(within(p).queryByRole("searchbox", { name: "Filter" })).not.toBeInTheDocument();
    unmount();

    installFakeApi({ repos: [bigRepo(6, 3, 2)] });
    show();
    p = await panel();
    expect(within(p).getByRole("searchbox", { name: "Filter" })).toBeInTheDocument();
  });

  it("filters all three sections by number, with or without #, or by title, counting X of Y and lifting the head", async () => {
    const repo: RepoState = repoOf("acme/widgets", {
      queue: [
        ...Array.from({ length: 30 }, (_, i) => spec(100 + i)),
        spec(42, "Spec: gears"),
        {
          kind: "issues",
          issues: [
            { number: 60, title: "Oil the gears" },
            { number: 61, title: "Paint it" },
          ],
        },
      ],
      held: [held(42, "Gears held"), held(70)],
      skipped: [spec(80, "Old gears"), spec(81)],
    });
    installFakeApi({ repos: [repo] });
    show();
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Held out (2)" }));
    fireEvent.click(within(p).getByRole("button", { name: "Skipped (2)" }));
    const filter = within(p).getByRole("searchbox", { name: "Filter" });

    for (const q of ["#42", "42"]) {
      fireEvent.change(filter, { target: { value: q } });
      expect(rows(p, "Queue").map((r) => r.textContent)).toEqual([expect.stringContaining("Spec: gears")]);
      expect(rows(p, "Held out")).toHaveLength(1);
      expect(rows(p, "Held out")[0]).toHaveTextContent("Gears held");
      expect(within(p).getByRole("button", { name: "Queue (1 of 32)" })).toBeInTheDocument();
      expect(within(p).getByRole("button", { name: "Held out (1 of 2)" })).toBeInTheDocument();
      expect(within(p).getByRole("button", { name: "Skipped (0 of 2)" })).toBeInTheDocument();
    }

    // A title, letter case aside; a group matches on any of its issues.
    fireEvent.change(filter, { target: { value: "GEARS" } });
    expect(rows(p, "Queue")).toHaveLength(2);
    expect(within(p).getByRole("button", { name: "Start #60 #61" })).toBeInTheDocument();
    expect(rows(p, "Held out")).toHaveLength(1);
    expect(rows(p, "Skipped")).toHaveLength(1);
    expect(within(p).getByRole("button", { name: "Skipped (1 of 2)" })).toBeInTheDocument();

    // The head is lifted while filtering: every match shows.
    fireEvent.change(filter, { target: { value: "Spec 1" } });
    expect(rows(p, "Queue")).toHaveLength(30);
    expect(within(p).queryByRole("button", { name: /Show all/ })).not.toBeInTheDocument();

    // Clearing it brings back the head.
    fireEvent.change(filter, { target: { value: "" } });
    expect(rows(p, "Queue")).toHaveLength(10);
    expect(within(p).getByRole("button", { name: "Queue (32)" })).toBeInTheDocument();
    expect(within(p).getByRole("button", { name: "Show all 32" })).toBeInTheDocument();
  });

  it("starts, skips and unskips rows reached through Show all or the filter", async () => {
    const api = installFakeApi({ repos: [bigRepo(25, 0, 2)] });
    show();
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Show all 25" }));
    fireEvent.click(within(p).getByRole("button", { name: "Start #120" }));
    expect(await jobRow("widgets-spec-120")).toBeInTheDocument();
    await showView("Repos");

    fireEvent.change(within(p).getByRole("searchbox", { name: "Filter" }), { target: { value: "#118" } });
    fireEvent.click(within(p).getByRole("button", { name: "Skip #118" }));
    expect(await within(p).findByRole("button", { name: "Skipped (1 of 3)" })).toBeInTheDocument();

    // The filter opens Skipped, where its match is.
    fireEvent.change(within(p).getByRole("searchbox", { name: "Filter" }), { target: { value: "501" } });
    fireEvent.click(within(p).getByRole("button", { name: "Unskip #501" }));
    expect(await within(p).findByRole("button", { name: "Queue (1 of 24)" })).toBeInTheDocument();

    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 120 } });
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/skip", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 118 } });
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/unskip", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 501 } });
  });

  it("keeps a small repo's look: no filter and no Show all, only headings with counts", async () => {
    installFakeApi({ repos: [bigRepo(3, 1)] });
    show();
    const p = await panel();
    expect(within(p).getByRole("button", { name: "Queue (3)" })).toBeInTheDocument();
    expect(within(p).getByRole("button", { name: "Held out (1)" })).toBeInTheDocument();
    expect(within(p).queryByRole("button", { name: /Skipped/ })).not.toBeInTheDocument();
    expect(within(p).queryByRole("searchbox")).not.toBeInTheDocument();
    expect(rows(p, "Queue")).toHaveLength(3);
  });

  it("opens each collapsed section the filter matches in, so a held-out match shows its reason", async () => {
    installFakeApi({ repos: [bigRepo(8, 3, 2)] });
    show();
    const p = await panel();
    fireEvent.change(within(p).getByRole("searchbox", { name: "Filter" }), { target: { value: "#301" } });
    expect(within(p).getByRole("button", { name: "Held out (1 of 3)" })).toHaveAttribute("aria-expanded", "true");
    expect(rows(p, "Held out")[0]).toHaveTextContent("blocked by #1");
    expect(within(p).getByRole("button", { name: "Skipped (0 of 2)" })).toHaveAttribute("aria-expanded", "false");
  });

  it("drops the filter when its box hides, so it doesn't come back with the next item", async () => {
    const api = installFakeApi({ repos: [bigRepo(9, 0, 2)] });
    show();
    const p = await panel();
    fireEvent.change(within(p).getByRole("searchbox", { name: "Filter" }), { target: { value: "#105" } });
    expect(rows(p, "Queue")).toHaveLength(1);
    // Starting it leaves 10 items in all: the box hides, and its filter with it.
    fireEvent.click(within(p).getByRole("button", { name: "Start #105" }));
    expect(await within(p).findByRole("button", { name: "Queue (8)" })).toBeInTheDocument();
    expect(within(p).queryByRole("searchbox")).not.toBeInTheDocument();
    expect(rows(p, "Queue")).toHaveLength(8);
    // A new item makes 11 again: the box is back, empty, and nothing is filtered.
    api.state = { ...api.state, repos: api.state.repos.map((r) => ({ ...r, queue: [...r.queue, spec(200)] })) };
    fireEvent.click(within(p).getByRole("button", { name: "Skip #100" }));
    expect(await within(p).findByRole("searchbox", { name: "Filter" })).toHaveValue("");
    expect(within(p).getByRole("button", { name: "Queue (8)" })).toBeInTheDocument();
    expect(rows(p, "Queue")).toHaveLength(8);
  });

  it("points a section's toggle at its body only while it is open", async () => {
    installFakeApi({ repos: [bigRepo(3, 1)] });
    show();
    const p = await panel();
    const heldOut = within(p).getByRole("button", { name: "Held out (1)" });
    expect(heldOut).not.toHaveAttribute("aria-controls");
    fireEvent.click(heldOut);
    expect(document.getElementById(heldOut.getAttribute("aria-controls") ?? "")).toBe(within(p).getByRole("list", { name: "Held out" }));
  });
});
