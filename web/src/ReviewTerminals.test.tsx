import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { Machine, OpenPullRequest, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { refusals } from "./test/refusals";
import { screenWidth } from "./test/screen";
import { job, remote as remoteOf, repo, terminal } from "./test/builders";
import { needsYouList, repoCard } from "./test/views";

// Review terminals: Review on an open pull request's row opens a Claude terminal that starts by reviewing it; while one
// is open the row has Open its terminal instead.

const pr = (number: number, more: Partial<OpenPullRequest> = {}): OpenPullRequest => ({ number, title: `Change ${number}`, author: "sam", branch: `b${number}`, ...more });
const widgets = (prs: OpenPullRequest[], more: Partial<RepoState> = {}) => repo("acme/widgets", { pullRequests: prs, ...more });
const reviewTerm = terminal({ id: "t7", kind: "claude", pullRequest: 52 });

async function openSection(n: number, phone = false) {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  if (phone) fireEvent.click(await screen.findByRole("tab", { name: "Repos" }));
  const p = phone ? await screen.findByRole("region", { name: "acme/widgets" }) : await repoCard("acme/widgets");
  fireEvent.click(within(p).getByRole("button", { name: `Open pull requests (${n})` }));
  return within(p).getByRole("list", { name: "Open pull requests" });
}

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("Review on an open pull request", () => {
  it("opens its review terminal, shows its window, and leaves Open its terminal on the row", async () => {
    const api = installFakeApi({ repos: [widgets([pr(52), pr(51)])] });
    const list = await openSection(2);
    fireEvent.click(within(list).getByRole("button", { name: "Review #52" }));
    expect(await screen.findByRole("article", { name: "widgets-review-52" })).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude", pullRequest: 52 } });
    expect(await within(list).findByRole("button", { name: "Open its terminal #52" })).toBeInTheDocument();
    expect(within(list).queryByRole("button", { name: "Review #52" })).not.toBeInTheDocument();
    expect(within(list).getByRole("button", { name: "Review #51" })).toBeInTheDocument();
  });

  it("fixes too with Review & fix, in the pull request's one terminal", async () => {
    const api = installFakeApi({ repos: [widgets([pr(52), pr(51)])] });
    const list = await openSection(2);
    fireEvent.click(within(list).getByRole("button", { name: "Review & fix #52" }));
    expect(await screen.findByRole("article", { name: "widgets-review-52" })).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude", pullRequest: 52, fix: true } });
    const row = within(within(list).getAllByRole("listitem")[0]!);
    await waitFor(() => expect(row.getAllByRole("button").map((b) => [b.className, b.title])).toEqual([["icon-button", "Open its terminal"]]));
  });

  it("says on each button whether it pushes to the branch", async () => {
    installFakeApi({ repos: [widgets([pr(52)])] });
    const list = await openSection(1);
    expect(within(list).getAllByRole("button").map((b) => b.textContent)).toEqual(["Review", "Review & fix"]);
    expect(within(list).getByRole("button", { name: "Review #52" })).toHaveAccessibleDescription(/pushes nothing/);
    expect(within(list).getByRole("button", { name: "Review & fix #52" })).toHaveAccessibleDescription(/pushes the fixes to its branch/);
  });

  it("opens on the machine the picker shows", async () => {
    const machines: Machine[] = [
      { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 },
      { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, pick: true },
    ];
    const api = installFakeApi({ repos: [widgets([pr(52)], { autoRunsOn: ["my-workers", "mac"], machines })] });
    const list = await openSection(1);
    fireEvent.click(within(list).getByRole("button", { name: "Review #52" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude", pullRequest: 52, worker: "mini" } }),
    );
  });

  it("is on a fork's row too, and opens its review terminal", async () => {
    const api = installFakeApi({ repos: [widgets([pr(51, { fork: true })])] });
    const list = await openSection(1);
    expect(within(list).getAllByRole("button").map((b) => b.textContent)).toEqual(["Review"]);
    fireEvent.click(within(list).getByRole("button", { name: "Review #51" }));
    expect(await screen.findByRole("article", { name: "widgets-review-51" })).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude", pullRequest: 51 } });
    expect(await within(list).findByRole("button", { name: "Open its terminal #51" })).toBeInTheDocument();
  });

  it("isn't on the row of one a running job has, which opens the job's window", async () => {
    installFakeApi({ repos: [widgets([pr(52, { job: "j3" })])], jobs: [job({ id: "j3", pr: 52 })] });
    const list = await openSection(1);
    expect(within(list).getAllByRole("button").map((b) => [b.className, b.title])).toEqual([["icon-button", "Open its job"]]);
  });

  it("says why the server refused it, with nothing opened", async () => {
    const api = installFakeApi({ repos: [widgets([pr(20)])] });
    api.terminalRefusal = refusals.reviewClosed;
    const list = await openSection(1);
    fireEvent.click(within(list).getByRole("button", { name: "Review #20" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("no review terminal opened: #20 is closed");
    expect(api.state.terminals).toHaveLength(0);
  });

  it("isn't offered to a device without the live terminal, which sees the list", async () => {
    installFakeApi({
      repos: [widgets([pr(52, { terminal: "t7" }), pr(51)])],
      terminals: [reviewTerm],
      remote: remoteOf({ level: "lan", remote: true, terminal: false }),
    });
    const list = await openSection(2);
    expect(within(list).getAllByRole("link")).toHaveLength(2);
    expect(within(list).queryByRole("button")).not.toBeInTheDocument();
  });

  it("is on a phone too", async () => {
    screenWidth(390);
    installFakeApi({ repos: [widgets([pr(52)])] });
    const list = await openSection(1, true);
    fireEvent.click(within(list).getByRole("button", { name: "Review #52" }));
    expect(await screen.findByRole("article", { name: "widgets-review-52" })).toBeInTheDocument();
  });
});

describe("an open review terminal", () => {
  it("is brought to the front from its row, also while the list can't be read, and the row says it needs you", async () => {
    const api = installFakeApi({
      repos: [widgets([{ number: 52, title: "", author: "", branch: "b52", terminal: "t7", needsYou: true }], { pullRequestsError: "HTTP 502: Bad Gateway" })],
      terminals: [reviewTerm],
    });
    const list = await openSection(1);
    expect(within(list).getByRole("listitem")).toHaveTextContent(/#52.*needs you/i);
    fireEvent.click(within(list).getByRole("button", { name: "Open its terminal #52" }));
    const win = await screen.findByRole("article", { name: "widgets-review-52" });
    await waitFor(() => expect(win.querySelector("textarea")).toHaveFocus());
    expect(api.calls.filter((c) => c.path === "/api/terminal")).toHaveLength(0);
  });

  it("keeps its row under Mine while the list can't be read, when whose it is isn't known", async () => {
    installFakeApi({
      repos: [widgets([{ number: 52, title: "", author: "", branch: "b52", terminal: "t7" }], { pullRequestsError: "HTTP 502: Bad Gateway" })],
      terminals: [reviewTerm],
    });
    const list = await openSection(1);
    fireEvent.click(screen.getByRole("button", { name: "Mine" }));
    expect(within(list).getByRole("button", { name: "Open its terminal #52" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open pull requests (1 of 1)" })).toBeInTheDocument();
    expect(screen.queryByText("None of these are yours.")).not.toBeInTheDocument();
  });

  it("doesn't put a teammate's pull request under Mine once the list is read", async () => {
    installFakeApi({ repos: [widgets([pr(52, { terminal: "t7" }), pr(51, { mine: true })])], terminals: [reviewTerm] });
    const list = await openSection(2);
    fireEvent.click(screen.getByRole("button", { name: "Mine" }));
    expect(within(list).getAllByRole("link").map((a) => a.textContent)).toEqual(["#51"]);
  });

  it("links its pull request in Needs you while it waits", async () => {
    installFakeApi({
      repos: [widgets([pr(52, { terminal: "t7", needsYou: true })])],
      jobs: [],
      terminals: [{ ...reviewTerm, waiting: "a question on its screen", waitKind: "screen" }],
      needsYou: [{ terminal: "t7", name: reviewTerm.name, repo: "acme/widgets", why: "a question on its screen", waitKind: "screen" }],
    });
    await openSection(1);
    const panel = await needsYouList();
    expect(within(panel).getByRole("link", { name: "Pull request #52" })).toHaveAttribute("href", "https://github.com/acme/widgets/pull/52");
  });
});
