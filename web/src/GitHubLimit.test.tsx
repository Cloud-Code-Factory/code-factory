import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo as repoOf } from "./test/builders";
import { repoCard } from "./test/views";

// The moments as the server sends them, for a viewer whose clock shows 3:15 PM and 3:05 PM then.
const until = new Date(2026, 6, 1, 15, 15).toISOString();
const readAt = new Date(2026, 6, 1, 15, 5).toISOString();
const says = "GitHub is limiting requests for now. Trying again at 3:15 PM.";

const read: RepoState = repoOf("acme/widgets", {
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  held: [{ number: 15, title: "A spec to split", reason: "it has no tickets yet", startAnyway: true }],
  skipped: [{ kind: "spec", number: 8, title: "Later" }],
});

async function shown(repo: RepoState) {
  const api = installFakeApi({ repos: [repo] });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return { api, panel: within(await repoCard("acme/widgets")) };
}

describe("while GitHub limits requests", () => {
  afterEach(() => vi.useRealTimers());

  it("shows until when, above the last queue that was read and when that was, until a read works", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { api, panel } = await shown({ ...read, limitedUntil: until, queueReadAt: readAt });
    expect(panel.getByRole("status")).toHaveTextContent(`${says} This is the queue as read at 3:05 PM.`);
    expect(panel.getByRole("list", { name: "Queue" })).toHaveTextContent("Spec: gears");
    expect(panel.getByRole("button", { name: /^Skipped/ })).toBeInTheDocument();
    api.state.repos[0] = { ...read, queueReadAt: readAt };
    await act(() => vi.advanceTimersByTimeAsync(5000)); // the next poll
    expect(panel.getByRole("status")).toHaveTextContent("Reading issues from GitHub again. This is the queue as read at 3:05 PM.");
    api.state.repos[0] = read;
    await act(() => vi.advanceTimersByTimeAsync(5000)); // the next poll
    expect(panel.queryByRole("status")).not.toBeInTheDocument();
    expect(panel.getByRole("button", { name: "Start #3" })).toBeEnabled();
  });

  it("disables Start and Start anyway, with the limit as the reason", async () => {
    const { panel } = await shown({ ...read, limitedUntil: until, queueReadAt: readAt });
    if (!panel.queryByRole("list", { name: "Held out" })) fireEvent.click(panel.getByRole("button", { name: /^Held out/ }));
    for (const name of ["Start #3", "Start anyway #15"]) {
      expect(panel.getByRole("button", { name })).toBeDisabled();
      expect(panel.getByRole("button", { name })).toHaveAttribute("title", says);
    }
  });

  it("disables Review and Review & fix too, but not Start triage, which reads nothing", async () => {
    const { panel } = await shown({
      ...read,
      limitedUntil: until,
      queueReadAt: readAt,
      triage: [{ number: 30, title: "Broken", mine: true }],
      pullRequests: [{ number: 20, title: "Gears", author: "sam", branch: "gears", draft: false, fork: false, mine: true }],
    });
    for (const name of ["Triage", "Open pull requests"]) {
      const heading = panel.getByRole("button", { name: new RegExp(`^${name}`) });
      if (heading.getAttribute("aria-expanded") === "false") fireEvent.click(heading);
    }
    for (const name of ["Review #20", "Review & fix #20"]) {
      expect(panel.getByRole("button", { name })).toBeDisabled();
      expect(panel.getByRole("button", { name })).toHaveAttribute("title", says);
    }
    expect(panel.getByRole("button", { name: "Start triage #30" })).toBeEnabled();
  });

  it("shows only the message when no queue was read yet", async () => {
    const { panel } = await shown(repoOf("acme/widgets", { limitedUntil: until }));
    expect(panel.getByRole("status").textContent).toBe(says);
    expect(panel.queryByText("Nothing ready.")).not.toBeInTheDocument();
  });

  it("says a refused click's time as the viewer's clock shows it", async () => {
    const { api, panel } = await shown(read);
    api.startRefusal = { status: 409, error: "GitHub is limiting requests for now. Trying again at 10:15 PM.", limitedUntil: until };
    fireEvent.click(panel.getByRole("button", { name: "Start #3" }));
    expect(await screen.findByText(says)).toBeInTheDocument();
  });
});
