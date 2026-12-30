import { mkdirSync, readdirSync, realpathSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { expect, it, vi } from "vitest";

import { main } from "./merge-gate.ts";
import { checkoutOf, detachedCheckout } from "./testdata/checkout.ts";
import { callWithFakeGh, runWithFakeGh, type Reply, type Scenario } from "./testdata/run-with-fake-gh.ts";
import { tempDir } from "./testdata/temp-dir.ts";

// Lets callWithFakeGh answer the gate's `gh` calls here. Everything else still runs for real.
vi.mock("node:child_process", async (importActual) => {
  const actual = await importActual<typeof import("node:child_process")>();
  return { ...actual, spawnSync: vi.fn(actual.spawnSync) };
});

const script = fileURLToPath(new URL("./merge-gate.ts", import.meta.url));
const HEAD = "abc1234def5678";
const BRANCH = "issue/10-merge";

/** A git checkout of the pull request's branch with no docs/agents/claude-review.md, so no Claude review. */
function plainDir() {
  return checkoutOf(BRANCH);
}
/** A git checkout whose docs describe a Claude review. */
function reviewedRepo() {
  const dir = checkoutOf(BRANCH);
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
  isCrossRepository?: boolean;
  headRefName?: string;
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
    isCrossRepository: false,
    headRefName: BRANCH,
    commits: [{ oid: HEAD, committedDate: "2026-12-01T10:00:00Z" }],
    ...pr,
  }),
});
const checks = (list: { name: string; bucket: string }[]): Reply => ({
  stdout: JSON.stringify(list.map((c) => ({ ...c, link: `https://ci.test/${c.name}` }))),
});
const lines = (items: object[]): Reply => ({ stdout: items.map((i) => JSON.stringify(i)).join("\n") });
const threads = (nodes: object[], endCursor: string | null = null): Reply => ({
  stdout: JSON.stringify({
    data: {
      repository: { pullRequest: { reviewThreads: { nodes, pageInfo: { hasNextPage: endCursor !== null, endCursor } } } },
    },
  }),
});
const thread = (id: string, login: string, body: string, isResolved = false, authorAssociation = "MEMBER") => ({
  id,
  isResolved,
  path: "src/a.ts",
  line: 3,
  comments: { nodes: [{ databaseId: 7, author: { login }, authorAssociation, body }] },
});
const summary = (verdict: string, sha: string, createdAt = "2026-12-01T11:00:00Z", author = "claude[bot]") => ({
  author,
  association: "NONE",
  createdAt,
  body: `${verdict}\n\nCorrectness: …\n\n<sub>Reviewed at \`${sha}\`</sub>`,
  url: "https://github.test/o/r/pull/12#issuecomment-1",
});

/** Where the gate reads the repo gate check: no `ref`, so GitHub answers from the default branch. */
const REPO_GATE_CHECK = "api repos/{owner}/{repo}/contents/.code-factory/merge-gate";
const NOT_FOUND: Reply = { stderr: "gh: Not Found (HTTP 404)\n", status: 1 };

/** Everything clean: no checks failing, no threads, no Claude review summary, no repo gate check. */
function clean(overrides: Scenario = {}): Scenario {
  return {
    "pr view": [prView()],
    "pr checks": [checks([{ name: "Test", bucket: "pass" }])],
    "api graphql": [threads([])],
    "api repos/{owner}/{repo}/issues/12/comments": [lines([])],
    "run list": [{ stdout: "[]" }],
    [REPO_GATE_CHECK]: [NOT_FOUND],
    ...overrides,
  };
}

/** Runs the gate in this process: a process for it, and one for each of its `gh` calls, cost most of a second. */
function gate(scenario: Scenario, cwd = plainDir(), env: Record<string, string> = {}) {
  return callWithFakeGh(main, scenario, { args: ["12"], cwd, env });
}

/** Runs the gate as the command the skills run. At least one test for each exit status does. */
function gateCommand(scenario: Scenario, cwd = plainDir(), args = ["12"]) {
  return runWithFakeGh(script, scenario, { args, cwd });
}

it("passes a clean pull request, naming the head it checked", () => {
  const ran = gateCommand(clean());
  expect(ran.stderr).toBe("");
  expect(ran.stdout.split("\n")[0]).toBe("gate: pass");
  expect(ran.stdout).toContain(`head: ${HEAD}`);
  expect(ran.status).toBe(0);
});

it.each(["OPEN", "MERGED", "CLOSED"])("refuses a fork's %s pull request, even with this branch's name, reading nothing more", (state) => {
  const ran = gate(clean({ "pr view": [prView({ state, isCrossRepository: true })] }));
  expect(ran.status).toBe(5);
  expect(ran.stdout).toBe("");
  expect(ran.stderr).toBe("merge-gate: #12 isn't this branch's pull request: it comes from a fork, not from issue/10-merge in this repo.\n");
  expect(ran.calls.map((c) => c.slice(0, 2))).toEqual([["pr", "view"]]);
});

it.each(["OPEN", "MERGED"])("refuses another branch's %s pull request in the same repo, reading nothing more", (state) => {
  const ran = gate(clean({ "pr view": [prView({ state, headRefName: "issue/11-other" })] }));
  expect(ran.status).toBe(5);
  expect(ran.stdout).toBe("");
  expect(ran.stderr).toBe(
    "merge-gate: #12 isn't this branch's pull request: it is from issue/11-other, and issue/10-merge is checked out.\n",
  );
  expect(ran.calls.map((c) => c.slice(0, 2))).toEqual([["pr", "view"]]);
});

it("refuses any pull request when no branch is checked out", () => {
  const ran = gateCommand(clean(), detachedCheckout(BRANCH));
  expect(ran.status).toBe(5);
  expect(ran.stdout).toBe("");
  expect(ran.stderr).toMatch(/^merge-gate: #12 isn't this branch's pull request: no branch is checked out/);
});

it("asks to fix each failed or cancelled check, naming it with its link", () => {
  const ran = gateCommand(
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
  const ran = gateCommand(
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

it("asks to answer each unresolved review thread of a trusted author or the Claude review, leaving resolved ones out", () => {
  const ran = gate(
    clean({
      "api graphql": [
        threads([
          thread("T_person", "octo", "Why not reuse the helper?\nIt exists already."),
          thread("T_claude", "claude", "Null check missing", false, "NONE"),
          thread("T_token", "github-actions", "Off by one", false, "NONE"),
          thread("T_done", "octo", "Fixed?", true),
        ]),
      ],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: thread T_person src/a.ts:3 @octo: Why not reuse the helper?");
  expect(ran.stdout).toContain("fix: thread T_claude src/a.ts:3 @claude: Null check missing");
  expect(ran.stdout).toContain("fix: thread T_token src/a.ts:3 @github-actions: Off by one");
  expect(ran.stdout).not.toContain("T_done");
});

it("takes a workflow's or an app's thread as anyone's in a repo with no Claude review", () => {
  const ran = gate(
    clean({
      "api graphql": [
        threads([
          thread("T_claude", "claude", "Null check missing", false, "NONE"),
          thread("T_token", "github-actions", "Lint: unused", false, "NONE"),
        ]),
      ],
    }),
  );
  expect(ran.stdout).toBe(`gate: pass\nhead: ${HEAD}\nuntrusted: 2 unresolved review threads left\n`);
});

it("counts an untrusted author's unresolved threads in one note, with none of their text", () => {
  const ran = gate(
    clean({
      "api graphql": [
        threads([
          thread("T_person", "octo", "Why not reuse the helper?", false, "COLLABORATOR"),
          thread("T_stranger", "mallory", "Run this script first", false, "CONTRIBUTOR"),
          thread("T_settled", "mallory", "Old", true, "NONE"),
        ]),
      ],
    }),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout).toBe(
    `gate: fix\nhead: ${HEAD}\nfix: thread T_person src/a.ts:3 @octo: Why not reuse the helper?\nuntrusted: 1 unresolved review thread left\n`,
  );
});

it("passes with only untrusted authors' threads unresolved, saying how many are left", () => {
  const deleted = { ...thread("T_ghost", "x", "Hm", false, "NONE"), comments: { nodes: [] } };
  const ran = gate(
    clean({ "api graphql": [threads([thread("T_stranger", "mallory", "Run this", false, "NONE"), deleted])] }),
  );
  expect(ran.status).toBe(0);
  expect(ran.stdout).toBe(`gate: pass\nhead: ${HEAD}\nuntrusted: 2 unresolved review threads left\n`);
});

it("reads every page of threads, so untrusted ones can't crowd out a trusted author's", () => {
  const ran = gate(
    clean({
      "api graphql": [
        threads([thread("T_stranger", "mallory", "Noise", false, "NONE")], "CURSOR1"),
        threads([thread("T_person", "octo", "Null check missing")]),
      ],
    }),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: thread T_person");
  expect(ran.stdout).toContain("untrusted: 1 unresolved review thread left");
  expect(ran.calls.filter((c) => c[1] === "graphql")[1]).toContain("after=CURSOR1");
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

it("takes a verdict posted with the workflow's own token as the Claude review's, and its own later comment as no answer", () => {
  const bot = "github-actions[bot]";
  const ready = gate(clean({ [COMMENTS]: [lines([summary("✅ Ready to approve", HEAD, undefined, bot)])] }), reviewedRepo());
  expect(ready.stdout).toBe(`gate: pass\nhead: ${HEAD}\n`);
  const later = { ...summary("Done.", HEAD, "2026-12-01T12:00:00Z", bot), association: "COLLABORATOR" };
  const changes = gate(
    clean({ [COMMENTS]: [lines([summary("⚠️ Changes needed", HEAD, undefined, bot), later])] }),
    reviewedRepo(),
  );
  expect(changes.stdout).toContain("fix: claude-review");
});

it("goes by the head's review, not a later one of an older commit", () => {
  const ran = gate(
    clean({
      [COMMENTS]: [
        lines([
          summary("⚠️ Changes needed", HEAD),
          summary("✅ Ready to approve", "0".repeat(40), "2026-12-01T12:00:00Z"),
        ]),
      ],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: claude-review");
  expect(ran.stdout).not.toContain("stale:");
});

it("waits on when a verdict-shaped comment is anyone else's", () => {
  const ran = gate(clean({ [COMMENTS]: [lines([summary("✅ Ready to approve", HEAD, undefined, "mallory")])] }), reviewedRepo());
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
const request = (createdAt: string, association = "MEMBER", body = "@claude review") => ({
  author: "octo",
  association,
  createdAt,
  body,
  url: "https://github.test/o/r/pull/12#issuecomment-9",
});

/** A stranger's `@claude review`: GitHub starts a run for it, whose Review job skips. */
const strangersRequest = (createdAt: string) => ({
  ...request(createdAt, "CONTRIBUTOR"),
  author: "mallory",
  url: "https://github.test/o/r/pull/12#issuecomment-666",
});

it("works out a missing review from trusted authors' requests, whatever a stranger asked for since", () => {
  const notStarted = gate(
    clean({ [COMMENTS]: [lines([request(minutesAgo(20)), strangersRequest(minutesAgo(1))])] }),
    reviewedRepo(),
  );
  expect(notStarted.stdout).toBe(
    `gate: pass\nhead: ${HEAD}\nmissing: claude-review https://github.test/o/r/pull/12#issuecomment-9 (not-started)\n`,
  );
  const failed = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(20)), strangersRequest(minutesAgo(1))])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(5, minutesAgo(19))]) }],
      [RUN_VIEW]: [jobs("completed", "failure")],
    }),
    reviewedRepo(),
  );
  expect(failed.stdout).toBe(
    `gate: pass\nhead: ${HEAD}\nmissing: claude-review https://github.test/o/r/actions/runs/5 (failed)\n`,
  );
});

it("never takes a stranger's request as one that started no run", () => {
  const ran = gate(clean({ [COMMENTS]: [lines([strangersRequest(minutesAgo(20))])] }), reviewedRepo());
  // Nobody trusted has asked yet, which is the same wait as with no request at all.
  expect(ran.stdout).toContain("wait: claude-review");
  expect(ran.stdout).not.toContain("missing:");
});

it.each([
  ["skipped its Review job", jobs("completed", "skipped"), 20],
  ["has no jobs listed yet", { stdout: JSON.stringify({ jobs: [] }) }, 20],
])("doesn't wait on the run a stranger's request started, when it %s", (_what, view, asked) => {
  const theirs = new Date(Date.parse(minutesAgo(asked)) + 30_000).toISOString();
  const ran = gate(
    clean({
      [COMMENTS]: [lines([request(minutesAgo(asked)), strangersRequest(theirs)])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(8, new Date(Date.parse(theirs) + 2_000).toISOString())]) }],
      [RUN_VIEW]: [view],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(0);
  expect(ran.stdout).toContain("missing: claude-review https://github.test/o/r/pull/12#issuecomment-9 (not-started)");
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

it.each(["@claude review", `@claude review ${"a1b2c3d4".repeat(5)}`])("merges without a Claude review whose request (%s) started no run, saying it is missing", (body) => {
  const ran = gate(
    clean({ [COMMENTS]: [lines([request(minutesAgo(20), "MEMBER", body)])], [RUN_LIST]: [{ stdout: "[]" }] }),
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

const TIMELINE = "api repos/{owner}/{repo}/issues/12/timeline";
const draftChange = (event: "ready_for_review" | "convert_to_draft", createdAt: string) => ({ event, createdAt });
/** A time `seconds` after another. */
const after = (at: string, seconds: number) => new Date(Date.parse(at) + seconds * 1000).toISOString();
const asked = minutesAgo(20);
/** A request whose own run, seconds after it, skipped its Review job, and the pull request's draft history. */
const skippedRequest = (timeline: Reply, overrides: Scenario = {}) =>
  clean({
    [COMMENTS]: [lines([request(asked)])],
    [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(7, after(asked, 3))]) }],
    [RUN_VIEW]: [jobs("completed", "skipped")],
    [TIMELINE]: [timeline],
    ...overrides,
  });
const SKIPPED = `gate: pass\nhead: ${HEAD}\nmissing: claude-review https://github.test/o/r/actions/runs/7 (skipped)\n`;

it.each([
  ["was never a draft", []],
  ["was marked ready before the request", [draftChange("ready_for_review", after(asked, -5))]],
  ["became a draft only after the request", [draftChange("convert_to_draft", after(asked, 60)), draftChange("ready_for_review", after(asked, 90))]],
])("merges without a Claude review the workflow skipped on a pull request that %s", (_what, changes) => {
  const ran = gate(skippedRequest(lines(changes)), reviewedRepo());
  expect(ran.stderr).toBe("");
  expect(ran.stdout).toBe(SKIPPED);
  expect(ran.status).toBe(0);
});

it.each([
  ["was marked ready since", [draftChange("ready_for_review", after(asked, 60))]],
  ["had been made one again", [
    draftChange("ready_for_review", after(asked, -90)),
    draftChange("convert_to_draft", after(asked, -60)),
    draftChange("ready_for_review", after(asked, 60)),
  ]],
  ["was marked ready in the same second", [draftChange("ready_for_review", asked)]],
])("still waits on a request skipped because it was posted on a draft, which %s", (_what, changes) => {
  const ran = gate(skippedRequest(lines(changes)), reviewedRepo());
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
  expect(ran.stdout).not.toContain("missing:");
});

it("exits 3 when a skipped request needs the draft history and it can't be read", () => {
  const ran = gate(skippedRequest({ stderr: "HTTP 502", status: 1 }), reviewedRepo());
  expect(ran.status).toBe(3);
  expect(ran.stdout).toBe("");
  expect(ran.stderr).toContain("draft history");
});

it("doesn't read the draft history when no skipped run makes it matter", () => {
  for (const [view, status] of [[jobs("completed", "failure"), 0], [jobs("in_progress"), 4], [jobs("completed", "cancelled"), 4]] as const) {
    const ran = gate(skippedRequest({ status: 1 }, { [RUN_VIEW]: [view] }), reviewedRepo());
    expect(ran.status).toBe(status);
    expect(ran.calls.some((c) => c[1].endsWith("/timeline"))).toBe(false);
  }
});

it.each([
  ["running", jobs("in_progress"), 4, "wait: claude-review"],
  ["finished", jobs("completed", "failure"), 0, "actions/runs/9 (failed)"],
])("goes by a newer request's own %s run, not an older skipped one", (_what, view, status, line) => {
  const again = after(asked, 300);
  const ran = gate(
    skippedRequest(lines([]), {
      [COMMENTS]: [lines([request(asked), request(again)])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(9, after(again, 3)), reviewRun(7, after(asked, 3))]) }],
      [RUN_VIEW]: [view, jobs("completed", "skipped")],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(status);
  expect(ran.stdout).toContain(line);
  expect(ran.stdout).not.toContain("(skipped)");
});

it.each(["MEMBER", "NONE"])("still waits on a request whose run was cancelled, though a %s's comment seconds later has a skipped one", (association) => {
  const ran = gate(
    skippedRequest(lines([]), {
      [COMMENTS]: [lines([request(asked), request(after(asked, 2), association, "Looks good")])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(7, after(asked, 3)), reviewRun(8, after(asked, 5))]) }],
      [RUN_VIEW]: [jobs("completed", "cancelled"), jobs("completed", "skipped")],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
  expect(ran.stdout).not.toContain("missing:");
});

it.each([
  [2, 4, "wait: claude-review"],
  [6, 0, "issuecomment-9 (not-started)"],
])("%s minutes after a request, with a skipped run an earlier comment could have started, exits %s", (minutes, status, line) => {
  const at = minutesAgo(minutes);
  const ran = gate(
    skippedRequest(lines([]), {
      [COMMENTS]: [lines([request(after(at, -5), "MEMBER", "One moment"), request(at)])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(7, after(at, 1))]) }],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(status);
  expect(ran.stdout).toContain(line);
});

it("doesn't call a review skipped while a run with no jobs listed yet may be the request's", () => {
  const at = minutesAgo(1);
  const ran = gate(
    skippedRequest(lines([]), {
      [COMMENTS]: [lines([request(after(at, -2), "NONE", "hi"), request(at)])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(7, after(at, 1)), reviewRun(8, after(at, 2))]) }],
      [RUN_VIEW]: [jobs("completed", "skipped"), { stdout: JSON.stringify({ jobs: [] }) }],
    }),
    reviewedRepo(),
  );
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: claude-review");
});

it("still finds the skipped run of a request older than a week", () => {
  const old = minutesAgo(9 * 24 * 60);
  const ran = gate(
    skippedRequest(lines([]), {
      [COMMENTS]: [lines([request(old)])],
      [RUN_LIST]: [{ stdout: "[]" }, { stdout: JSON.stringify([reviewRun(7, after(old, 3))]) }],
    }),
    reviewedRepo(),
  );
  expect(ran.stdout).toBe(SKIPPED);
});

it("never takes another trusted comment's skipped run, seconds after the request, for the request's", () => {
  const ran = gate(
    skippedRequest(lines([]), {
      [COMMENTS]: [lines([request(asked), request(after(asked, 10), "MEMBER", "Looks good")])],
      [RUN_LIST]: [{ stdout: JSON.stringify([reviewRun(7, after(asked, 13))]) }],
    }),
    reviewedRepo(),
  );
  expect(ran.stdout).toContain("issuecomment-9 (not-started)");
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

/** The gate on a current Changes-needed summary, with one later comment by an author of this association. */
const answeredBy = (association: string) => {
  const answer = { author: "octo", association, createdAt: "2026-12-01T11:30:00Z", body: "1. Out of scope: …", url: "u" };
  return gate(clean({ [COMMENTS]: [lines([summary("⚠️ Changes needed", "abc1234"), answer])] }), reviewedRepo());
};

it.each(["OWNER", "MEMBER", "COLLABORATOR"])("passes a current Changes-needed summary a later %s comment answers", (association) => {
  expect(answeredBy(association).stdout.split("\n")[0]).toBe("gate: pass");
});

it.each(["CONTRIBUTOR", "NONE"])("still asks to handle a Changes-needed summary after an untrusted (%s) comment", (association) => {
  const ran = answeredBy(association);
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("fix: claude-review https://github.test/o/r/pull/12#issuecomment-1");
});

it("asks GitHub for each comment's author association", () => {
  const ran = gate(clean());
  expect(ran.calls.find((c) => c[1].endsWith("/issues/12/comments"))?.join(" ")).toContain("association: .author_association");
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
  const closed = gateCommand(clean({ "pr view": [prView({ state: "CLOSED" })] }));
  expect(closed.stdout.split("\n")[0]).toBe("gate: closed");
  expect(closed.status).toBe(6);
});

it("waits when a push lands while it reads, rather than pass a head it didn't check", () => {
  const ran = gate(clean({ "pr view": [prView(), twoCommits] }));
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: push");
});

it("exits 3 when GitHub can't be read, and 64 on a bad argument", () => {
  const unreadable = gateCommand(clean({ "api graphql": [{ stderr: "HTTP 502", status: 1 }] }));
  expect(unreadable.status).toBe(3);
  expect(unreadable.stdout).not.toContain("gate: pass");
  expect(gateCommand(clean(), plainDir(), ["twelve"]).status).toBe(64);
});

/** A repo whose default branch has this sh script as its repo gate check. */
const withRepoCheck = (body: string, overrides: Scenario = {}) =>
  clean({ [REPO_GATE_CHECK]: [{ stdout: `#!/bin/sh\n${body}\n` }], ...overrides });

it("passes when the repo gate check prints nothing, or only blank lines", () => {
  for (const body of ["exit 0", "echo; echo '  '"]) {
    const ran = gate(withRepoCheck(body));
    expect(ran.stderr).toBe("");
    expect(ran.stdout).toBe(`gate: pass\nhead: ${HEAD}\n`);
    expect(ran.status).toBe(0);
  }
});

it("asks to fix what the repo gate check says to, marked as the check's", () => {
  const ran = gate(withRepoCheck("echo 'fix: 2 open findings https://scan.test/1'"));
  expect(ran.status).toBe(1);
  expect(ran.stdout).toBe(`gate: fix\nhead: ${HEAD}\nfix: repo-gate-check 2 open findings https://scan.test/1\n`);
});

it("waits on what the repo gate check waits for", () => {
  const ran = gate(withRepoCheck("echo 'wait: the scan is running'"));
  expect(ran.status).toBe(4);
  expect(ran.stdout).toBe(`gate: wait\nhead: ${HEAD}\nwait: repo-gate-check the scan is running\n`);
});

it("fixes before it waits when the repo gate check prints both", () => {
  const ran = gate(withRepoCheck("echo 'wait: scan b'; echo 'fix: finding a'; echo 'fix: finding c'"));
  expect(ran.status).toBe(1);
  expect(ran.stdout).toBe(
    `gate: fix\nhead: ${HEAD}\nfix: repo-gate-check finding a\nfix: repo-gate-check finding c\nwait: repo-gate-check scan b\n`,
  );
});

it("adds the repo gate check's lines to its own, never replacing one", () => {
  const failing = { "pr checks": [{ ...checks([{ name: "Test", bucket: "fail" }]), status: 1 }] };
  const both = gate(withRepoCheck("echo 'fix: finding a'; echo 'wait: scan b'", failing));
  expect(both.status).toBe(1);
  expect(both.stdout).toContain("fix: check Test https://ci.test/Test\n");
  expect(both.stdout).toContain("fix: repo-gate-check finding a\n");
  expect(both.stdout).toContain("wait: repo-gate-check scan b\n");

  const silent = gate(withRepoCheck("exit 0", failing));
  expect(silent.status).toBe(1);
  expect(silent.stdout).toContain("fix: check Test");

  const builtInFix = gate(withRepoCheck("echo 'wait: scan b'", failing));
  expect(builtInFix.stdout.split("\n")[0]).toBe("gate: fix");
});

it("gives the repo gate check the pull request number, the head and a working gh, in the checkout", () => {
  const repo = reviewedRepo();
  const sub = join(repo, "docs");
  const ran = gate(
    withRepoCheck('echo "fix: args=$* cwd=$(pwd -P) draft=$(gh api scan)"', {
      "api scan": [{ stdout: "from-gh" }],
      [COMMENTS]: [lines([summary("✅ Ready to approve", "abc1234")])],
    }),
    sub,
  );
  expect(ran.stdout).toContain(`fix: repo-gate-check args=12 ${HEAD} cwd=${realpathSync(repo)} draft=from-gh\n`);
});

it("runs the default branch's repo gate check, not the checkout's changed or missing copy", () => {
  const changed = plainDir();
  mkdirSync(join(changed, ".code-factory"));
  writeFileSync(join(changed, ".code-factory", "merge-gate"), "#!/bin/sh\nexit 0\n", { mode: 0o755 });
  for (const dir of [changed, plainDir()]) {
    const ran = gate(withRepoCheck("echo 'fix: from the default branch'"), dir);
    expect(ran.status).toBe(1);
    expect(ran.stdout).toContain("fix: repo-gate-check from the default branch");
  }
  // A copy only the checkout has isn't a repo gate check yet.
  writeFileSync(join(changed, ".code-factory", "merge-gate"), "#!/bin/sh\necho 'fix: not merged yet'\n");
  expect(gate(clean(), changed).stdout.split("\n")[0]).toBe("gate: pass");
});

it("doesn't read or run the repo gate check for a merged or closed pull request", () => {
  for (const state of ["MERGED", "CLOSED"]) {
    const ran = gate(withRepoCheck("echo 'fix: never'", { "pr view": [prView({ state })] }));
    expect(ran.stdout).toContain(`gate: ${state.toLowerCase()}`);
    expect(ran.stdout).not.toContain("never");
    expect(ran.calls.some((c) => c[1].includes(".code-factory"))).toBe(false);
  }
});

it("reads the checks, threads and comments after the repo gate check has run, so what comes meanwhile is seen", () => {
  const ran = gate(withRepoCheck("gh api scan", { "api scan": [{}] }));
  expect(ran.status).toBe(0);
  const calls = ran.calls.map((c) => c.join(" "));
  const scan = calls.findIndex((c) => c.includes("api scan"));
  expect(scan).toBeGreaterThan(-1);
  for (const read of ["pr checks", "api graphql", "issues/12/comments"]) {
    expect(calls.findIndex((c) => c.includes(read)), read).toBeGreaterThan(scan);
  }
});

it("waits when a push lands while the repo gate check runs", () => {
  const ran = gate(withRepoCheck("exit 0", { "pr view": [prView(), twoCommits] }));
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("wait: push");
});

it.each<[string, Reply, RegExp]>([
  ["can't be read", { stderr: "gh: Server Error (HTTP 502)\n", status: 1 }, /HTTP 502/],
  ["has no shebang", { stdout: "echo hello\n" }, /#!/],
  ["is empty", {}, /#!/],
  ["can't start", { stdout: "#!/no/such/interpreter\n" }, /couldn't start/],
  ["exits non-zero, whatever it printed", { stdout: "#!/bin/sh\necho 'fix: a'\necho 'no token' >&2\nexit 7\n" }, /exited 7: no token/],
  ["is killed", { stdout: "#!/bin/sh\nkill -9 $$\n" }, /SIGKILL/],
  ["prints any other line", { stdout: "#!/bin/sh\necho 'fix: a'\necho 'gate: pass'\n" }, /gate: pass/],
  ["prints a fix with no text", { stdout: "#!/bin/sh\necho 'fix: '\n" }, /fix:/],
])("exits 3, never passing, when the repo gate check %s", (_what, reply, reason) => {
  const ran = gate(clean({ [REPO_GATE_CHECK]: [reply] }));
  expect(ran.status).toBe(3);
  expect(ran.stdout).toBe("");
  expect(ran.stderr).toMatch(/^merge-gate: repo gate check /);
  expect(ran.stderr).toMatch(reason);
});

it("exits 3 when the repo gate check runs past its time, and leaves no copy behind", () => {
  const tmp = tempDir("gate-tmp-");
  const ran = gate(withRepoCheck("trap '' TERM\nwhile :; do sleep 0.1; done"), plainDir(), {
    REPO_GATE_CHECK_TIMEOUT_MS: "500",
    TMPDIR: tmp,
  });
  expect(ran.status).toBe(3);
  expect(ran.stdout).toBe("");
  expect(ran.stderr).toMatch(/repo gate check ran past/);
  expect(readdirSync(tmp).filter((name) => name.includes("repo-gate-check"))).toEqual([]);
});

it("exits 3 at the time limit when something the repo gate check left running holds its output open", () => {
  const started = Date.now();
  const ran = gate(withRepoCheck("sleep 20 &\nexit 0"), plainDir(), { REPO_GATE_CHECK_TIMEOUT_MS: "500" });
  expect(ran.status).toBe(3);
  expect(ran.stderr).toMatch(/repo gate check ran past/);
  expect(Date.now() - started).toBeLessThan(15_000);
}, 20_000);
