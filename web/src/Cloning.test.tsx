import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { job, repo as repoOf } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { screenWidth } from "./test/screen";
import { repoCard, showView } from "./test/views";

// The first start on the Mac in a repo with its own clone makes that clone, which can take minutes: what is starting
// there says it is cloning meanwhile.

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  vi.useFakeTimers({ shouldAdvanceTime: true });
});
afterEach(() => vi.useRealTimers());

const NOTE = /Cloning the repo on the Mac/;
const widgets = repoOf("acme/widgets", {
  queue: [
    { kind: "spec", number: 3, title: "Spec: gears" },
    { kind: "spec", number: 4, title: "Spec: cogs" },
  ],
  triage: [{ number: 5, title: "A bug" }],
  pullRequests: [{ number: 6, title: "A fix", author: "", branch: "fix" }],
});

// hold keeps POSTs to path open for the rest of the test.
const hold = (api: FakeApi, path: string) => (api.hold[path] = new Promise<void>(() => {}));

// says has the server's next state say whether acme/widgets is cloning, and the page read it.
async function says(api: FakeApi, cloning: boolean) {
  api.state.repos = api.state.repos.map((r) => (r.name === "acme/widgets" ? { ...r, cloning } : r));
  await act(() => vi.advanceTimersByTimeAsync(5000));
}

const button = (name: string) => screen.getByRole("button", { name });

describe("a start that clones its repo", () => {
  it.each([
    ["on the desktop", 1400],
    ["on a phone", 390],
  ])("says so where it shows as starting, %s", async (_, width) => {
    screenWidth(width);
    const api = installFakeApi({ repos: [widgets, repoOf("acme/gears")] });
    hold(api, "/api/start");
    hold(api, "/api/terminal");
    render(<App />);
    if (width < 900) fireEvent.click(await screen.findByRole("tab", { name: "Repos" }));
    else await showView("Repos");
    for (const section of ["Triage (1)", "Open pull requests (1)"]) fireEvent.click(button(section));
    const starts: [string, string][] = [
      ["Start #3", "Starting…"],
      ["Open a shell in acme/widgets", "Opening…"],
      ["Start triage #5", "Starting…"],
      ["Review #6", "Opening…"],
    ];
    for (const [name, words] of starts) {
      fireEvent.click(button(name));
      expect(button(name)).toHaveTextContent(words);
    }

    await says(api, true);
    for (const [name] of starts) expect(button(name)).toHaveTextContent("Cloning…");
    expect(button("Start #4")).toHaveTextContent("Start"); // not started
    expect(within(screen.getByRole("region", { name: "acme/widgets" })).getByText(NOTE)).toHaveAttribute("role", "status");
    expect(screen.getAllByText(NOTE)).toHaveLength(1); // not on the other repo

    await says(api, false);
    for (const [name, words] of starts) expect(button(name)).toHaveTextContent(words);
    expect(screen.queryByText(NOTE)).not.toBeInTheDocument();
  });

  it("says nothing of it on a start on a worker, which doesn't wait for the clone", async () => {
    const api = installFakeApi({
      repos: [
        {
          ...widgets,
          autoRunsOn: ["my-workers", "mac"],
          neverUseWorkers: false,
          cloning: true,
          machines: [
            { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 },
            { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, pick: true },
          ],
        },
      ],
    });
    hold(api, "/api/start");
    render(<App />);
    fireEvent.click(within(await repoCard("acme/widgets")).getByRole("button", { name: "Start #3" }));
    expect(button("Start #3")).toHaveTextContent("Starting…");
    expect(screen.getByText(NOTE)).toBeInTheDocument();
  });

  it("says so on a job being resumed on the Mac", async () => {
    const api = installFakeApi({
      repos: [{ ...widgets, cloning: true }],
      jobs: [job({ id: "j1", name: "widgets-spec-9", numbers: [9], status: "failed", failed: true, live: false, canResume: true })],
    });
    hold(api, "/api/resume");
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Terminals" }));
    const resume = await screen.findByRole("button", { name: "Resume widgets-spec-9" });
    fireEvent.click(resume);
    expect(resume).toHaveAttribute("title", "Cloning…");
  });
});
