import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { ConsoleProvider } from "./consoleState";
import { RefreshButton, readAgo } from "./Refresh";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { repo as repoOf } from "./test/builders";
import { showView } from "./test/views";

const repo: RepoState = repoOf("acme/widgets", {
  folder: "/code/widgets",
  account: "",
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  auto: false,
  sessionsAtOnce: 1,
  slotsHeld: 0,
  pauses: [],
  onlyAssignedToMe: false,
  labels: { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage", human: "ready-for-human", waiting: "waiting" },
  skipLabels: [],
  merge: "ask",
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

const refreshes = (api: { calls: { method: string; path: string }[] }) =>
  api.calls.filter((c) => c.method === "POST" && c.path === "/api/refresh").length;

describe("The refresh icon", () => {
  it("is one button in the Repos view's header, saying when GitHub was last read", async () => {
    installFakeApi({ repos: [repo, { ...repo, name: "acme/gadgets" }], queuesReadAt: new Date(Date.now() - 2 * 60_000).toISOString() });
    openLink();
    render(<App />);
    const view = await showView("Repos");
    const buttons = await within(view).findAllByRole("button", { name: "Refresh from GitHub" });
    expect(buttons).toHaveLength(1);
    expect(buttons[0]).toHaveAttribute("title", "Read from GitHub 2 min ago");
  });

  it("says GitHub wasn't read yet before the first read", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const button = within(await showView("Repos")).getByRole("button", { name: "Refresh from GitHub" });
    expect(button).toHaveAttribute("title", "Not read from GitHub yet");
  });

  it("reads GitHub once per click, busy and disabled until the pass ends, then shows the new state at once", async () => {
    const api = installFakeApi({ repos: [repo], queuesReadAt: new Date(Date.now() - 10 * 60_000).toISOString() });
    let release!: () => void;
    api.hold["/api/refresh"] = new Promise((r) => (release = r));
    api.onGitHub = {
      "acme/widgets": [
        { kind: "spec", number: 3, title: "Spec: gears" },
        { kind: "spec", number: 5, title: "Spec: levers" },
      ],
    };
    openLink();
    render(<App />);
    const button = within(await showView("Repos")).getByRole("button", { name: "Refresh from GitHub" });
    expect(button).toHaveAttribute("title", "Read from GitHub 10 min ago");
    fireEvent.click(button);
    await waitFor(() => expect(button).toBeDisabled());
    expect(button).toHaveAttribute("aria-busy", "true");
    fireEvent.click(button); // disabled: no second call
    expect(refreshes(api)).toBe(1);

    const gets = api.calls.filter((c) => c.path === "/api/state").length;
    release();
    await waitFor(() => expect(button).toBeEnabled());
    expect(button).not.toHaveAttribute("aria-busy");
    expect(api.calls.filter((c) => c.path === "/api/state").length).toBeGreaterThan(gets);
    expect(await screen.findByText("Spec: levers")).toBeInTheDocument();
    expect(button).toHaveAttribute("title", "Read from GitHub just now");
    expect(refreshes(api)).toBe(1);
  });

  it("goes back to normal and says why when the refresh is refused", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const button = within(await showView("Repos")).getByRole("button", { name: "Refresh from GitHub" });
    api.refreshRefusal = refusals.refreshNoConfig;
    fireEvent.click(button);
    expect(await screen.findByText(refusals.refreshNoConfig.error, { exact: false })).toBeInTheDocument();
    await waitFor(() => expect(button).toBeEnabled());
  });

  it("isn't shown without a config", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [] });
    openLink();
    render(<App />);
    await screen.findByRole("heading", { name: "Set up Code Factory" });
    expect(screen.queryByRole("button", { name: "Refresh from GitHub", hidden: true })).not.toBeInTheDocument();
  });
});

describe("The refresh icon's tooltip", () => {
  afterEach(() => vi.useRealTimers());

  it("keeps time with no new props: just now, then minutes ago", async () => {
    vi.useFakeTimers({ now: Date.parse("2026-12-19T12:00:00Z") });
    render(
      <ConsoleProvider value={{ act: async () => {}, submit: async () => {}, setProblem: () => {}, refresh: async () => {} }}>
        <RefreshButton readAt="2026-12-19T12:00:00Z" />
      </ConsoleProvider>,
    );
    const button = screen.getByRole("button", { name: "Refresh from GitHub" });
    expect(button).toHaveAttribute("title", "Read from GitHub just now");
    await act(() => vi.advanceTimersByTimeAsync(3 * 60_000));
    expect(button).toHaveAttribute("title", "Read from GitHub 3 min ago");
  });
});

describe("readAgo", () => {
  const now = Date.parse("2026-12-19T12:00:00Z");
  it.each([
    [undefined, "Not read from GitHub yet"],
    ["", "Not read from GitHub yet"],
    ["2026-12-19T12:00:00Z", "Read from GitHub just now"],
    ["2026-12-19T11:59:30Z", "Read from GitHub just now"],
    ["2026-12-19T11:58:00Z", "Read from GitHub 2 min ago"],
    ["2026-12-19T11:01:00Z", "Read from GitHub 59 min ago"],
    ["2026-12-19T09:00:00Z", "Read from GitHub 3 h ago"],
    ["2026-12-18T12:00:00Z", "Read from GitHub 1 day ago"],
    ["2026-12-19T12:00:05Z", "Read from GitHub just now"], // a clock a little behind the server's
  ])("%s: %s", (at, want) => {
    expect(readAgo(at, now)).toBe(want);
  });
});
