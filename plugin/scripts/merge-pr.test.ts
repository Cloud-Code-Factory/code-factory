import { fileURLToPath } from "node:url";

import { expect, it } from "vitest";

import { runWithFakeGh, type Reply, type Scenario } from "./testdata/run-with-fake-gh.ts";

const script = fileURLToPath(new URL("./merge-pr.ts", import.meta.url));
const HEAD = "abc1234def5678";
const BRANCH = "issue/10-merge";
const REF = `api repos/{owner}/{repo}/git/refs/heads/${BRANCH}`;

const view = (state: string): Reply => ({
  stdout: JSON.stringify({ state, headRefName: BRANCH, url: "https://github.test/o/r/pull/12" }),
});
const merge = (args = ["12", HEAD], scenario: Scenario) => runWithFakeGh(script, scenario, { args });

it("squash-merges the head the gate checked, then deletes the branch", () => {
  const ran = merge(undefined, {
    "pr view": [view("OPEN"), view("MERGED")],
    "pr merge": [{}],
    [REF]: [{}],
  });
  expect(ran.stderr).toBe("");
  expect(ran.status).toBe(0);
  expect(ran.stdout).toContain("merged: https://github.test/o/r/pull/12");
  expect(ran.stdout).toContain("branch: deleted");
  const mergeCall = ran.calls.find((c) => c[1] === "merge");
  expect(mergeCall).toEqual(["pr", "merge", "12", "--squash", "--match-head-commit", HEAD]);
  // --delete-branch would check out the base in this worktree, which another worktree holds.
  expect(ran.calls.flat()).not.toContain("--delete-branch");
  expect(ran.calls.find((c) => c[1] === REF.split(" ")[1])).toEqual(["api", REF.split(" ")[1], "-X", "DELETE"]);
});

it("takes a branch the repo already deleted on merge as deleted", () => {
  const ran = merge(undefined, {
    "pr view": [view("OPEN"), view("MERGED")],
    "pr merge": [{}],
    [REF]: [{ stderr: "gh: Reference does not exist (HTTP 422)\n", status: 1 }],
  });
  expect(ran.status).toBe(0);
  expect(ran.stdout).toContain("branch: already-gone");
});

it("exits 1 without touching the branch when GitHub refuses the merge", () => {
  const ran = merge(undefined, {
    "pr view": [view("OPEN")],
    "pr merge": [{ stderr: "Head branch was modified. Review and try the merge again.\n", status: 1 }],
  });
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("merged: no");
  expect(ran.calls.some((c) => c[0] === "api")).toBe(false);
});

it("doesn't merge twice: an already merged pull request only has its branch deleted", () => {
  const ran = merge(undefined, { "pr view": [view("MERGED")], [REF]: [{}] });
  expect(ran.status).toBe(0);
  expect(ran.calls.some((c) => c[1] === "merge")).toBe(false);
  expect(ran.stdout).toContain("branch: deleted");
});

it("exits 64 without the head commit", () => {
  expect(merge(["12"], {}).status).toBe(64);
});
