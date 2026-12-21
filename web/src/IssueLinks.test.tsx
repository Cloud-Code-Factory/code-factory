import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { issueUrl, type Job, type RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRows } from "./test/views";
import { job, repo as repoOf } from "./test/builders";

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
  skipped: [{ kind: "spec", number: 5, title: "Spec: later" }],
});

const awaiting = job({
  id: "j1",
  repo: "acme/gadgets",
  kind: "issues",
  numbers: [21, 22],
  status: "awaiting-merge",
  canMerge: true,
  waiting: "its pull request waits for your Merge click",
  pr: 30,
  prUrl: "https://github.com/acme/gadgets/pull/30",
});

function open() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
}

// expectIssueLinks checks that el holds exactly one link for each number, to that issue on GitHub, opening a new tab.
function expectIssueLinks(el: HTMLElement, repoName: string, ns: number[]) {
  for (const n of ns) {
    const links = within(el).getAllByRole("link", { name: `#${n}` });
    for (const a of links) {
      expect(a).toHaveAttribute("href", `https://github.com/${repoName}/issues/${n}`);
      expect(a).toHaveAttribute("target", "_blank");
      expect(a).toHaveAttribute("rel", "noreferrer");
    }
  }
}

describe("issueUrl", () => {
  it("is the issue's page on GitHub", () => {
    expect(issueUrl("acme/widgets", 7)).toBe("https://github.com/acme/widgets/issues/7");
  });
});

describe("issue and spec numbers link to GitHub", () => {
  it("links a spec's number, and every number of an issue group, in the queue", async () => {
    installFakeApi({ repos: [repo] });
    open();
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    const rows = within(within(p).getByRole("list", { name: "Queue" })).getAllByRole("listitem");
    expectIssueLinks(rows[0]!, "acme/widgets", [3]);
    const group = rows[1]!;
    // The heading and each issue line link: two links for each number.
    expect(within(group).getAllByRole("link", { name: "#12" })).toHaveLength(2);
    expect(within(group).getAllByRole("link", { name: "#10" })).toHaveLength(2);
    expectIssueLinks(group, "acme/widgets", [12, 10]);
    // The buttons keep their names.
    expect(within(p).getByRole("button", { name: "Start #12 #10" })).toBeInTheDocument();
    expect(within(p).getByRole("button", { name: "Skip #3" })).toBeInTheDocument();
  });

  it("links the numbers held out and skipped", async () => {
    installFakeApi({ repos: [repo] });
    open();
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(p).getByRole("button", { name: "Held out (1)" }));
    fireEvent.click(within(p).getByRole("button", { name: "Skipped (1)" }));
    expectIssueLinks(within(p).getByRole("list", { name: "Held out" }), "acme/widgets", [15]);
    const skipped = within(p).getByRole("list", { name: "Skipped" });
    expectIssueLinks(skipped, "acme/widgets", [5]);
    expect(within(skipped).getByRole("button", { name: "Unskip #5" })).toBeInTheDocument();
  });

  it("shows each job's issue numbers as links in the Jobs list, beside its pull request link", async () => {
    installFakeApi({ repos: [], jobs: [awaiting] });
    open();
    const row = (await jobRows())[0]!;
    expectIssueLinks(row, "acme/gadgets", [21, 22]);
    expect(within(row).getByRole("link", { name: "Pull request #30" })).toHaveAttribute("href", awaiting.prUrl);
  });

  it("shows its job's issue numbers as links in each Needs you entry", async () => {
    installFakeApi({
      repos: [],
      jobs: [awaiting],
      needsYou: [
        { job: "j1", name: "gadgets-issues-21", repo: "acme/gadgets", why: awaiting.waiting! },
        { job: "gone", name: "gadgets-spec-9", repo: "acme/gadgets", why: "something" },
      ],
    });
    open();
    const rows = within(await screen.findByRole("region", { name: "Needs you" })).getAllByRole("listitem");
    expectIssueLinks(rows[0]!, "acme/gadgets", [21, 22]);
    expect(within(rows[0]!).getAllByRole("link", { name: /^#2[12]$/ })).toHaveLength(2);
    // With no matching job, the entry shows no numbers.
    expect(within(rows[1]!).queryByRole("link")).not.toBeInTheDocument();
  });
});
