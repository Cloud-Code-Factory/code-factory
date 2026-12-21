import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRows } from "./test/views";
import { repo as repoOf } from "./test/builders";

const repo: RepoState = repoOf("acme/widgets", {
  queue: [
    { kind: "spec", number: 3, title: "Spec: gears" },
    {
      kind: "issues",
      issues: [
        { number: 12, title: "Add the cog" },
        { number: 10, title: "Turn the cog" },
      ],
    },
  ],
  held: [{ number: 15, title: "Paint it", reason: "blocked by #6, which isn't labelled ready-for-agent" }],
  skipped: [],
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

async function panel() {
  return screen.findByRole("region", { name: "acme/widgets" });
}

describe("issue groups", () => {
  it("lists a group's issues after the specs, and says why an issue is held out", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    const queue = within(p).getByRole("list", { name: "Queue" });
    const rows = within(queue).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("#3");
    expect(rows[1]).toHaveTextContent("Issues #12 #10");
    expect(rows[1]).toHaveTextContent("Add the cog");
    expect(rows[1]).toHaveTextContent("Turn the cog");

    fireEvent.click(within(p).getByRole("button", { name: "Held out (1)" }));
    const held = within(p).getByRole("list", { name: "Held out" });
    expect(held).toHaveTextContent("#15");
    expect(held).toHaveTextContent("Paint it");
    expect(held).toHaveTextContent("blocked by #6, which isn't labelled ready-for-agent");
  });

  it("puts a row's label and titles in one cell, beside Start and Skip", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    const queue = within(p).getByRole("list", { name: "Queue" });
    for (const row of Array.from(queue.children)) {
      const cells = Array.from(row.children);
      expect(cells).toHaveLength(3);
      expect(cells[1]).toHaveRole("button");
      expect(cells[2]).toHaveRole("button");
    }
    const [spec, group] = Array.from(queue.children).map((row) => row.children[0]);
    expect(spec).toHaveTextContent("#3Spec: gears");
    expect(group).toHaveTextContent("Issues #12 #10");
    expect(group).toHaveTextContent("#12 Add the cog");
  });

  it("starts a group with its numbers", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Start #12 #10" }));

    expect((await jobRows())[0]).toHaveTextContent("widgets-issues-12");
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/start",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", kind: "issues", numbers: [12, 10] },
    });
  });

  it("skips an item, lists it as skipped, and Unskip brings it back", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Skip #12 #10" }));
    fireEvent.click(await within(p).findByRole("button", { name: "Skipped (1)" }));
    const skipped = await within(p).findByRole("list", { name: "Skipped" });
    expect(skipped).toHaveTextContent("Add the cog");
    expect(within(p).getByRole("list", { name: "Queue" })).not.toHaveTextContent("Add the cog");
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/skip",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", kind: "issues", numbers: [12, 10] },
    });

    fireEvent.click(within(skipped).getByRole("button", { name: "Unskip #12 #10" }));
    expect(await within(within(p).getByRole("list", { name: "Queue" })).findByText(/Add the cog/)).toBeInTheDocument();
    expect(within(p).queryByRole("list", { name: "Skipped" })).not.toBeInTheDocument();
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/unskip",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", kind: "issues", numbers: [12, 10] },
    });
  });

  it("skips a spec by its number", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Skip #3" }));
    fireEvent.click(await within(await panel()).findByRole("button", { name: "Skipped (1)" }));
    expect(await within(await panel()).findByRole("list", { name: "Skipped" })).toHaveTextContent("Spec: gears");
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/skip",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", number: 3 },
    });
  });
});

describe("a queue being read", () => {
  afterEach(() => vi.useRealTimers());

  it("says it is reading the issues from GitHub, not that nothing is ready, until the read lands", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const api = installFakeApi({ repos: [repoOf("acme/widgets", { queueReading: true })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByRole("status")).toHaveTextContent("Reading issues from GitHub…");
    expect(within(p).queryByText("Nothing ready.")).not.toBeInTheDocument();
    expect(within(p).queryByRole("list", { name: "Queue" })).not.toBeInTheDocument();
    api.state.repos[0] = repo;
    await act(() => vi.advanceTimersByTimeAsync(5000)); // the next poll
    expect(await within(p).findByRole("list", { name: "Queue" })).toBeInTheDocument();
    expect(within(p).queryByText("Reading issues from GitHub…")).not.toBeInTheDocument();
  });
});
