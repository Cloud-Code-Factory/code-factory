import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { OpenPullRequest, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { job, remote as remoteOf, repo, state } from "./test/builders";

// A repo's open pull requests, in a section of its panel: each row links its pull request on GitHub and says who opened
// it, whether it is a draft or a fork's, and how its checks and review stand. One a running job has opens its window.

const pr = (number: number, more: Partial<OpenPullRequest> = {}): OpenPullRequest => ({ number, title: `Change ${number}`, author: "sam", branch: `b${number}`, ...more });

const prs = [
  pr(52, { title: "Add gears", checks: "passing", review: "approved" }),
  pr(51, { title: "Fix a typo", author: "stranger", fork: true, checks: "failing", review: "changes-requested" }),
  pr(50, { title: "Try cogs", author: "dependabot[bot]", draft: true, checks: "running" }),
  pr(49, { title: "Plain one" }),
];

const widgets = (more: Partial<RepoState> = {}) =>
  repo("acme/widgets", { queue: [{ kind: "spec", number: 3, title: "Spec: gears" }], pullRequests: prs, ...more });

function show() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  return render(<App />);
}

const panel = () => screen.findByRole("region", { name: "acme/widgets" });

async function openSection(n = prs.length) {
  const p = await panel();
  fireEvent.click(within(p).getByRole("button", { name: `Open pull requests (${n})` }));
  return within(p).getByRole("list", { name: "Open pull requests" });
}

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("a repo's open pull requests", () => {
  it("are a collapsed section with a count, whose rows link each on GitHub and name its author", async () => {
    installFakeApi({ repos: [widgets()] });
    show();
    const p = await panel();
    expect(within(p).getByRole("button", { name: "Open pull requests (4)" })).toHaveAttribute("aria-expanded", "false");
    expect(within(p).queryByRole("list", { name: "Open pull requests" })).not.toBeInTheDocument();
    const rows = within(await openSection()).getAllByRole("listitem");
    expect(rows).toHaveLength(4);
    expect(rows[0]).toHaveTextContent(/#52\s*Add gears.*sam/);
    expect(within(rows[0]!).getByRole("link", { name: "#52" })).toHaveAttribute("href", "https://github.com/acme/widgets/pull/52");
  });

  it("are marked as a draft or a fork's, with their checks and review, and with no mark for what they haven't got", async () => {
    installFakeApi({ repos: [widgets()] });
    show();
    const marks = within(await openSection())
      .getAllByRole("listitem")
      .map((r) => [...r.querySelectorAll(".pr-mark")].map((m) => m.textContent));
    expect(marks).toEqual([["checks passing", "approved"], ["fork", "checks failing", "changes requested"], ["draft", "checks running"], []]);
  });

  it("have no section when there are none", async () => {
    installFakeApi({ repos: [widgets({ pullRequests: [] })] });
    show();
    expect(within(await panel()).queryByText(/pull requests/i)).not.toBeInTheDocument();
  });

  it("open the window of the running job that has one", async () => {
    const j = job({ id: "j3", pr: 52 });
    installFakeApi({ repos: [widgets({ pullRequests: [{ ...prs[0]!, job: "j3" }, prs[3]!] })], jobs: [j] });
    show();
    const list = await openSection(2);
    expect(within(list).getAllByRole("button", { name: /^Open its job/ })).toHaveLength(1);
    const win = await screen.findByRole("article", { name: j.name });
    fireEvent.click(within(list).getByRole("button", { name: "Open its job #52" }));
    await waitFor(() => expect(win.querySelector("textarea")).toHaveFocus());
  });

  it("are matched by the panel's filter, by number and title, and count toward when it shows", async () => {
    const many = Array.from({ length: 10 }, (_, i) => pr(60 + i));
    installFakeApi({ repos: [widgets({ pullRequests: [...many, prs[0]!] })] });
    show();
    const p = await panel();
    const filter = (value: string) => fireEvent.change(within(p).getByRole("searchbox"), { target: { value } });
    const numbers = () => within(within(p).getByRole("list", { name: "Open pull requests" })).getAllByRole("link").map((a) => a.textContent);
    filter("gears");
    expect(within(p).getByRole("button", { name: "Open pull requests (1 of 11)" })).toHaveAttribute("aria-expanded", "true");
    expect(numbers()).toEqual(["#52"]);
    filter("#63");
    expect(numbers()).toEqual(["#63"]);
    filter("nothing like it");
    expect(within(p).getByRole("button", { name: "Open pull requests (0 of 11)" })).toBeInTheDocument();
  });

  it("say so on their own when they can't be read, with the queue as ever", async () => {
    installFakeApi({ repos: [widgets({ pullRequests: [], pullRequestsError: "HTTP 502: Bad Gateway" })] });
    show();
    const p = await panel();
    expect(within(p).getByRole("status")).toHaveTextContent("Couldn't read the open pull requests: HTTP 502: Bad Gateway");
    expect(within(p).getByRole("list", { name: "Queue" })).toHaveTextContent("Spec: gears");
    expect(within(p).getByRole("button", { name: "Start #3" })).toBeEnabled();
  });

  it("are listed, and filtered, while the queue can't be read", async () => {
    const many = Array.from({ length: 10 }, (_, i) => pr(60 + i));
    installFakeApi({ repos: [widgets({ queue: [], error: "no sub-issues here", pullRequests: [...many, prs[0]!] })] });
    show();
    const p = await panel();
    expect(within(p).getByRole("status")).toHaveTextContent("no sub-issues here");
    expect(within(p).queryByRole("button", { name: /^Queue/ })).not.toBeInTheDocument();
    fireEvent.change(within(p).getByRole("searchbox"), { target: { value: "52" } });
    expect(within(within(p).getByRole("list", { name: "Open pull requests" })).getAllByRole("listitem")).toHaveLength(1);
  });

  it("follow the state: a merged one leaves the list", async () => {
    const api = installFakeApi({ repos: [widgets()] });
    show();
    const list = await openSection();
    api.state = state({ ...api.state, repos: [widgets({ pullRequests: prs.slice(1) })] });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Refresh from GitHub" }));
    });
    await waitFor(() => expect(within(list).getAllByRole("listitem")).toHaveLength(3));
    expect(list).not.toHaveTextContent("#52");
  });

  it("are listed on a phone and on a remote device without the live terminal", async () => {
    screenWidth(390);
    const j = job({ id: "j3", pr: 52 });
    installFakeApi({ repos: [widgets({ pullRequests: [{ ...prs[0]!, job: "j3" }] })], jobs: [j], remote: remoteOf({ level: "lan", remote: true, terminal: false }) });
    show();
    const list = await openSection(1);
    expect(list).toHaveTextContent(/#52\s*Add gears.*checks passing/);
    fireEvent.click(within(list).getByRole("button", { name: "Open its job #52" }));
    expect(await screen.findByRole("article", { name: j.name })).toBeInTheDocument();
  });
});
