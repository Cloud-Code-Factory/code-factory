import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { expect, it } from "vitest";

import { runWithFakeGh, type Reply, type Scenario } from "./testdata/run-with-fake-gh.ts";

const script = fileURLToPath(new URL("./merge-gate.ts", import.meta.url));
const HEAD = "abc1234def5678";

/** A checkout outside any git repo: no docs/agents/claude-review.md, so no Claude review. */
function plainDir() {
  return mkdtempSync(join(tmpdir(), "gate-plain-"));
}
/** A git checkout whose docs describe a Claude review. */
function reviewedRepo() {
  const dir = mkdtempSync(join(tmpdir(), "gate-reviewed-"));
  execFileSync("git", ["init", "-q"], { cwd: dir });
  mkdirSync(join(dir, "docs", "agents"), { recursive: true });
  writeFileSync(join(dir, "docs", "agents", "claude-review.md"), "# Claude review\n");
  return dir;
}

interface Pr {
  state?: string;
  isDraft?: boolean;
  mergeable?: string;
  headRefOid?: string;
  reviewDecision?: string;
  commits?: { oid: string; committedDate: string }[];
}
const prView = (pr: Pr = {}): Reply => ({
  stdout: JSON.stringify({
    state: "OPEN",
    isDraft: false,
    mergeable: "MERGEABLE",
    headRefOid: HEAD,
    reviewDecision: "",
    url: "https://github.test/o/r/pull/12",
    commits: [{ oid: HEAD, committedDate: "2026-12-01T10:00:00Z" }],
    ...pr,
  }),
});
const checks = (list: { name: string; bucket: string }[]): Reply => ({
  stdout: JSON.stringify(list.map((c) => ({ ...c, link: `https://ci.test/${c.name}` }))),
});
const lines = (items: object[]): Reply => ({ stdout: items.map((i) => JSON.stringify(i)).join("\n") });
const threads = (nodes: object[]): Reply => ({
  stdout: JSON.stringify({ data: { repository: { pullRequest: { reviewThreads: { nodes } } } } }),
});
const thread = (id: string, login: string, body: string, isResolved = false) => ({
  id,
  isResolved,
  path: "src/a.ts",
  line: 3,
  comments: { nodes: [{ databaseId: 7, author: { login }, body }] },
});
const summary = (verdict: string, sha: string, createdAt = "2026-12-01T11:00:00Z") => ({
  author: "claude[bot]",
  createdAt,
  body: `${verdict}\n\nCorrectness: …\n\n<sub>Reviewed at \`${sha}\`</sub>`,
  url: "https://github.test/o/r/pull/12#issuecomment-1",
});

/** Everything clean: no checks failing, no threads, and no Claude review summary. */
function clean(overrides: Scenario = {}): Scenario {
  return {
    "pr view": [prView()],
    "pr checks": [checks([{ name: "Test", bucket: "pass" }])],
    "api graphql": [threads([])],
    "api repos/{owner}/{repo}/issues/12/comments": [lines([])],
    "run list": [{ stdout: "[]" }],
    ...overrides,
  };
}

function gate(scenario: Scenario, cwd = plainDir(), args = ["12"]) {
  return runWithFakeGh(script, scenario, { args, cwd });
}

it("passes a clean pull request, naming the head it checked", () => {
  const ran = gate(clean());
  expect(ran.stderr).toBe("");
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
  expect(ran.stdout).toContain(`head: ${HEAD}`);
  expect(ran.status).toBe(0);
});

it("asks to fix each failed or cancelled check, naming it with its link", () => {
  const ran = gate(
    clean({
      "pr checks": [
        { ...checks([{ name: "Test", bucket: "fail" }, { name: "Lint", bucket: "cancel" }, { name: "Build", bucket: "pass" }]), status: 1 },
      ],
    }),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout.split("\n")[0]).toBe("gate: fix");
  expect(ran.stdout).toContain("fix: check Test https://ci.test/Test");
  expect(ran.stdout).toContain("fix: check Lint https://ci.test/Lint");
  expect(ran.stdout).not.toContain("Build");
});

it("waits on checks still pending, and on GitHub working out whether it merges", () => {
  const ran = gate(
    clean({
      "pr view": [prView({ mergeable: "UNKNOWN" })],
      "pr checks": [{ ...checks([{ name: "Test", bucket: "pending" }, { name: "Lint", bucket: "pass" }]), status: 8 }],
    }),
  );
  expect(ran.status).toBe(4);
  expect(ran.stdout.split("\n")[0]).toBe("gate: wait");
  expect(ran.stdout).toContain("wait: check Test https://ci.test/Test");
  expect(ran.stdout).toContain("wait: mergeable");
});

it("asks to fix a conflict with the base and a draft, ahead of anything still pending", () => {
  const ran = gate(
    clean({
      "pr view": [prView({ mergeable: "CONFLICTING", isDraft: true })],
      "pr checks": [{ ...checks([{ name: "Test", bucket: "pending" }]), status: 8 }],
    }),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout.split("\n")[0]).toBe("gate: fix");
  expect(ran.stdout).toContain("fix: conflict");
  expect(ran.stdout).toContain("fix: draft");
  expect(ran.stdout).toContain("wait: check Test");
});

it("passes when no check ran at all", () => {
  const ran = gate(clean({ "pr checks": [{ stderr: "no checks reported on the 'x' branch\n", status: 1 }] }));
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
  expect(ran.status).toBe(0);
});

it("asks to answer each unresolved review thread, leaving resolved ones out", () => {
  const ran = gate(
    clean({
      "api graphql": [
        threads([
          thread("T_person", "octo", "Why not reuse the helper?\nIt exists already."),
          thread("T_claude", "claude", "Null check missing"),
          thread("T_done", "octo", "Fixed?", true),
        ]),
      ],
    }),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: thread T_person src/a.ts:3 @octo: Why not reuse the helper?");
  expect(ran.stdout).toContain("fix: thread T_claude src/a.ts:3 @claude: Null check missing");
  expect(ran.stdout).not.toContain("T_done");
});

it("asks to settle a review that requests changes", () => {
  const ran = gate(clean({ "pr view": [prView({ reviewDecision: "CHANGES_REQUESTED" })] }));
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: changes-requested");
});

const COMMENTS = "api repos/{owner}/{repo}/issues/12/comments";
const LATER = "fedcba9876543";
const twoCommits = prView({
  headRefOid: LATER,
  commits: [
    { oid: HEAD, committedDate: "2026-12-01T10:00:00Z" },
    { oid: LATER, committedDate: "2026-12-01T12:00:00Z" },
  ],
});
/** A clean pull request whose head is LATER, one commit after HEAD. */
const cleanAtLater = (overrides: Scenario) =>
  clean({
    "pr view": [twoCommits],
    ...overrides,
  });

it("waits for the Claude review where the repo describes one and no summary has posted", () => {
  const ran = gate(clean(), reviewedRepo());
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
});

const RUN_LIST = "run list";
const RUN_VIEW = "run view";
const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z");
const reviewRun = (id: number, createdAt: string) => ({
  databaseId: id,
  displayTitle: "Claude review #12",
  event: "issue_comment",
  headBranch: "main",
  createdAt,
  url: `https://github.test/o/r/actions/runs/${id}`,
});
const jobs = (status: string, conclusion = "") => ({
  stdout: JSON.stringify({ jobs: [{ name: "Review", status, conclusion }] }),
});
const request = (createdAt: string) => ({
  author: "octo",
  createdAt,
  body: "@claude review",
  url: "https://github.test/o/r/pull/12#issuecomment-9",
});

it("merges without a Claude review whose run finished with no summary, saying it is missing", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(20))])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(5, minutesAgo(19))]) }],
      [RUN_VIEW]: [jobs("completed", "failure")],
    }),
    reviewedRepo(),
  );
  expect(ran.stderr).toBe("");
  expect(ran.status).toBe(0);
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
  expect(ran.stdout).toContain("missing: claude-review https://github.test/o/r/actions/runs/5 (failed)");
  expect(ran.stdout).not.toContain("wait: claude-review");
});

it("merges without a Claude review whose request started no run, saying it is missing", () => {
  const ran = gate(
    clean({ [COMMENTS]: [lines([request(minutesAgo(20))])], [RUN_LIST]: [{ stdout: "[]" }] }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(0);
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
  expect(ran.stdout).toContain(
    "missing: claude-review https://github.test/o/r/pull/12#issuecomment-9 (not-started)",
  );
});

it("still waits for a Claude review whose run is queued or running", () => {
  for (const status of ["queued", "in_progress"]) {
    const ran = gate(
      clean({
        [COMMENTS]: [lines([request(minutesAgo(3))])],
        [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(6, minutesAgo(2))]) }],
        [RUN_VIEW]: [jobs(status)],
      }),
      reviewedRepo(),
    );
    expect(ran.status).toBe(4);
    expect(ran.stdout).toContain("wait: claude-review");
    expect(ran.stdout).not.toContain("missing:");
  }
});

it("still waits on a request whose own run was cancelled, rather than call it failed", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(20))])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(8, minutesAgo(20))]) }],
      [RUN_VIEW]: [jobs("completed", "cancelled")],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
  expect(ran.stdout).not.toContain("missing:");
});

it("still waits on a request whose run skipped the Review job (posted on a draft)", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(20))])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(7, minutesAgo(19))]) }],
      [RUN_VIEW]: [jobs("completed", "skipped")],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
  expect(ran.stdout).not.toContain("missing:");
});

it("reports a request that started no run missing, though a later comment's run skipped", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(20))])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(8, minutesAgo(10))]) }],
      [RUN_VIEW]: [jobs("completed", "skipped")],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(0);
  expect(ran.stdout).toContain(
    "missing: claude-review https://github.test/o/r/pull/12#issuecomment-9 (not-started)",
  );
});

it("passes on a current summary though the review runs couldn't be read", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([summary("✅ Ready to approve", "abc1234")])],
      [RUN_LIST]: [{ status: 1, stdout: "" }],
    }),
    reviewedRepo(),
  );
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
});

it("still waits for a review just requested, whose run GitHub hasn't started yet", () => {
  const ran = gate(
    clean({ [COMMENTS]: [lines([request(minutesAgo(0))])], [RUN_LIST]: [{ stdout: "[]" }] }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
});

it("still waits for a re-requested review, though an earlier run failed", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(30)), request(minutesAgo(1))])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(5, minutesAgo(29))]) }],
      [RUN_VIEW]: [jobs("completed", "failure")],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
  expect(ran.stdout).not.toContain("missing:");
});

it("reads the review runs before the comments, so a summary posted as its run ends isn't missed", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(20))])],
      [RUN_LIST]: [{ stdout: "[]" }],
    }),
    reviewedRepo(),
  );
  const order = ran.calls.map((c) => `${c[0]} ${c[1]}`);
  expect(order.indexOf(RUN_LIST)).toBeGreaterThanOrEqual(0);
  expect(order.indexOf(RUN_LIST)).toBeLessThan(order.indexOf(COMMENTS));
});

it("asks to handle a current Changes-needed summary even after a failed run", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request("2026-12-01T10:30:00Z"), summary("⚠️ Changes needed", "abc1234")])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(5, minutesAgo(19))]) }],
      [RUN_VIEW]: [jobs("completed", "failure")],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: claude-review https://github.test/o/r/pull/12#issuecomment-1");
  expect(ran.stdout).not.toContain("missing:");
});

it("passes on a current Ready summary", () => {
  const ran = gate(clean({ [COMMENTS]: [lines([summary("✅ Ready to approve", "abc1234")])] }), reviewedRepo());
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
  expect(ran.stdout).not.toContain("stale:");
});

it("asks to handle a current Changes-needed summary nobody has answered", () => {
  const ran = gate(clean({ [COMMENTS]: [lines([summary("⚠️ Changes needed", "abc1234")])] }), reviewedRepo());
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: claude-review https://github.test/o/r/pull/12#issuecomment-1");
});

it("passes a current Changes-needed summary answered in a later comment", () => {
  const answer = { author: "chanan", createdAt: "2026-12-01T11:30:00Z", body: "1. Out of scope: …", url: "u" };
  const ran = gate(
    clean({ [COMMENTS]: [lines([summary("⚠️ Changes needed", "abc1234"), answer])] }),
    reviewedRepo(),
  );
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
});

it("reports a stale Claude review without blocking on it", () => {
  const ran = gate(cleanAtLater({ [COMMENTS]: [lines([summary("⚠️ Changes needed", "abc1234")])] }), reviewedRepo());
  expect(ran.status).toBe(0);
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
  expect(ran.stdout).toContain("stale: yes, 1 commit after it https://github.test/o/r/pull/12#issuecomment-1");
});

it("ignores Claude's summaries where the repo describes no Claude review", () => {
  const ran = gate(clean({ [COMMENTS]: [lines([summary("⚠️ Changes needed", "abc1234")])] }));
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
});

it("says merged for a merged pull request, and closed (exit 6) for a closed one", () => {
  const merged = gate(clean({ "pr view": [prView({ state: "MERGED" })] }));
  expect(merged.stdout.split("\n")[0]).toBe("gate: merged");
  expect(merged.status).toBe(0);
  const closed = gate(clean({ "pr view": [prView({ state: "CLOSED" })] }));
  expect(closed.stdout.split("\n")[0]).toBe("gate: closed");
  expect(closed.status).toBe(6);
});

it("waits when a push lands while it reads, rather than pass a head it didn't check", () => {
  const ran = gate(clean({ "pr view": [prView(), twoCommits] }));
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: push");
});

it("exits 3 when GitHub can't be read, and 64 on a bad argument", () => {
  const unreadable = gate(clean({ "api graphql": [{ stderr: "HTTP 502", status: 1 }] }));
  expect(unreadable.status).toBe(3);
  expect(unreadable.stdout).not.toContain("gate: pass");
  expect(gate(clean(), plainDir(), ["twelve"]).status).toBe(64);
});
