import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { page } from "./token";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { jobRows, repoCard } from "./test/views";
import { remote, repo as repoOf } from "./test/builders";
import { screenWidth } from "./test/screen";

const widgets = repoOf("acme/widgets", {
  queue: [
    { kind: "spec" as const, number: 3, title: "Spec: older" },
    { kind: "spec" as const, number: 7, title: "Spec: newer" },
  ],
});

function openLink(token = FAKE_TOKEN) {
  window.history.replaceState(null, "", `/#token=${token}`);
}

describe("the page", () => {
  it("shows each repo's queue, opened from the link Code Factory printed", async () => {
    const api = installFakeApi({ repos: [widgets, repoOf("acme/empty", { queue: [] })] });
    openLink();
    render(<App />);

    const panel = await repoCard("acme/widgets");
    const items = Array.from(panel.querySelectorAll("li")).map((li) => li.textContent);
    expect(items).toEqual(["#3Spec: olderStartSkip", "#7Spec: newerStartSkip"]);
    expect(screen.getByRole("region", { name: "acme/empty" })).toHaveTextContent("Nothing ready");
    expect(api.calls).toEqual([{ method: "GET", path: "/api/state", token: FAKE_TOKEN }]);
  });

  it("puts the title and the global Pause in the page's header", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const header = screen.getByRole("banner");
    expect(within(header).getByRole("heading", { level: 1 })).toHaveTextContent("Code Factory");
    expect(await within(header).findByRole("button", { name: "Pause all starting" })).toBeInTheDocument();
  });

  it("shows Code Factory's version from the server in the header", async () => {
    installFakeApi({ repos: [widgets], version: "v1.2.3" });
    openLink();
    render(<App />);
    const header = screen.getByRole("banner");
    expect(await within(header).findByText("v1.2.3")).toBeInTheDocument();
  });

  // Each of the header's two sides is a line of its own on a narrow screen (console.css), its items in the order seen.
  it.each([
    [1280, ["Machines"], ["All repos", "Remote", "Pause", "Guide", "Settings"]],
    [390, ["Machines", "Remote"], ["All repos", "Pause", "Guide", "Settings"]],
  ])("groups the header's items at %ipx wide, with the version only in the wide layout", async (width, first, second) => {
    screenWidth(width);
    installFakeApi({
      repos: [widgets],
      version: "v1.2.3",
      machine: { cpuPercent: 10, memoryUsedBytes: 7, memoryTotalBytes: 10, pressure: "normal" },
      workerMachines: [{ worker: "mini", sampled: "2027-01-02T00:00:00Z" }],
      remote: remote({ level: "LAN" }),
      estimate: { rate: 1, finish: new Date().toISOString(), noRate: 0, pausedRunning: 0, paused: 0, autoOff: 0, notEstimated: 0 },
    });
    openLink();
    render(<App />);
    const header = screen.getByRole("banner");
    await within(header).findByRole("button", { name: /^Remote access/ });
    const names = (side: string) =>
      [...header.querySelectorAll(`${side} :is(button, a)`)].map((b) => b.getAttribute("aria-label") ?? b.textContent);
    const starts = (words: string[]) => words.map((w) => expect.stringMatching(new RegExp(`^${w}`)));
    expect(names(".header-left")).toEqual(starts(first));
    expect(names(".header-right")).toEqual(starts(second));
    expect(within(header).queryAllByText("v1.2.3")).toHaveLength(width > 900 ? 1 : 0);
  });

  it("takes the token out of the address and keeps it for the next visit", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    const first = render(<App />);
    await screen.findByText("Spec: older");
    expect(window.location.hash).toBe("");
    first.unmount();

    render(<App />);
    expect(await screen.findByText("Spec: older")).toBeInTheDocument();
  });

  it("asks for the link when it has no token, without asking the server", async () => {
    // Over http (the LAN level, or loopback) no passkey session can sign it in, and the LAN level counts a request
    // with no token as a wrong one: it sends nothing, so its polling never blocks its own address.
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const api = installFakeApi({ repos: [widgets] });
      render(<App />);
      expect(await screen.findByRole("alert")).toHaveTextContent(/open the link Code Factory printed/i);
      await vi.advanceTimersByTimeAsync(30_000);
      expect(api.calls).toEqual([]);
    } finally {
      vi.useRealTimers();
    }
  });

  it("asks the server with no token over https, where a passkey session's cookie may sign it in", async () => {
    vi.spyOn(page, "protocol").mockReturnValue("https:");
    const api = installFakeApi({ repos: [widgets] });
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/open the link Code Factory printed/i);
    expect(api.calls).toEqual([{ method: "GET", path: "/api/state", token: null }]);
  });

  it("asks for the link again when the server refuses the token", async () => {
    installFakeApi({ repos: [widgets] });
    openLink("f".repeat(64));
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/open the link Code Factory printed/i);
  });

  it("says why a repo's queue couldn't be read", async () => {
    installFakeApi({ repos: [repoOf("acme/gone", { queue: [], error: "gh api repos/acme/gone/issues: Could not resolve" })] });
    openLink();
    render(<App />);
    const panel = await repoCard("acme/gone");
    expect(panel).toHaveTextContent("gh api repos/acme/gone/issues: Could not resolve");
    expect(panel).not.toHaveTextContent("Nothing ready");
  });

  it("shows the server's error when it can't answer", async () => {
    const api = installFakeApi({ repos: [] });
    api.fail = { status: 500, error: "config: unreadable" };
    openLink();
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent("config: unreadable");
  });

  it("says when no repo is configured", async () => {
    installFakeApi({ repos: [] });
    openLink();
    render(<App />);
    expect(await screen.findByText(/no repos in the config/i)).toBeInTheDocument();
  });
});

describe("starting a job", () => {
  it("starts a spec from its queue and lists its job, whose window it can show", async () => {
    const api = installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const panel = await repoCard("acme/widgets");
    fireEvent.click(within(panel).getByRole("button", { name: "Start #3" }));

    const row = (await jobRows())[0]!;
    expect(row).toHaveTextContent("widgets-spec-3");
    expect(row).toHaveTextContent("working");
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/start",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", number: 3 },
    });
    expect(within(panel).queryByText("Spec: older")).not.toBeInTheDocument();

    // Its window is on the desktop (Desktop.test.tsx).
    expect(within(row).getByRole("button", { name: /^Show window/ })).toBeInTheDocument();
  });

  it("says why a start was refused, and lists a job that failed", async () => {
    const api = installFakeApi({ repos: [widgets] });
    api.startRefusal = {
      ...refusals.startSignedOut,
      job: {
        id: "j9",
        repo: "acme/widgets",
        kind: "spec",
        numbers: [3],
        name: "widgets-spec-3",
        title: "widgets-spec-3",
        account: "",
        status: "failed",
        failed: true,
        live: false,
        waitsOnYou: false,
        canMerge: false,
        canResume: false,
        error: refusals.startSignedOut.error,
        started: "2026-12-17T12:00:00Z",
      },
    };
    openLink();
    render(<App />);
    const panel = await repoCard("acme/widgets");
    fireEvent.click(within(panel).getByRole("button", { name: "Start #3" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.startSignedOut.error);
    const row = (await jobRows())[0]!;
    expect(row).toHaveTextContent("failed");
    expect(within(row).queryByRole("button", { name: /^Show window/ })).not.toBeInTheDocument();
  });
});
