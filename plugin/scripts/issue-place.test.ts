import { fileURLToPath } from "node:url";

import { expect, it } from "vitest";

import { describe as line, type IssueTree, placeOf } from "./issue-place.ts";
import { runWithFakeGh } from "./testdata/run-with-fake-gh.ts";

const script = fileURLToPath(new URL("./issue-place.ts", import.meta.url));
const repo = { nameWithOwner: "acme/widgets" };

/** An open issue with these open sub-issues, each with its own count of open sub-issues. */
function node(number: number, subs: Record<number, number> = {}, state = "OPEN") {
  const nodes = Object.entries(subs).map(([n, open]) => ({
    number: Number(n),
    state: "OPEN",
    repository: repo,
    subIssuesSummary: { total: open, completed: 0 },
  }));
  return { number, state, repository: repo, subIssuesSummary: { total: nodes.length, completed: 0 }, subIssues: { nodes } };
}
const issue = (n: ReturnType<typeof node>, parent: ReturnType<typeof node> | null = null): IssueTree => ({ ...n, parent });

// A three-level tree: #7 over the specs #12 and #18 (and #20, with no tickets), each spec over its tickets.
const top = node(7, { 12: 2, 18: 1, 20: 0 });
const spec12 = node(12, { 89: 0, 94: 0 });

it("reads a three-level tree as the queue does", () => {
  expect(placeOf(issue(top))).toEqual({ kind: "container" });
  expect(placeOf(issue(spec12, top))).toEqual({ kind: "spec" });
  expect(placeOf(issue(node(89), spec12))).toEqual({ kind: "below-spec", of: 12 });
  expect(placeOf(issue(node(20), top))).toEqual({ kind: "below-container", of: 7 });
});

it("reads a two-level tree: the parent is a spec, its sub-issues are its own", () => {
  const spec = node(1, { 2: 0, 3: 0 });
  expect(placeOf(issue(spec))).toEqual({ kind: "spec" });
  expect(placeOf(issue(node(2), spec))).toEqual({ kind: "below-spec", of: 1 });
});

it("takes an issue with no open parent, or one in another repo, as plain, whatever its labels", () => {
  expect(placeOf(issue(node(5)))).toEqual({ kind: "plain" });
  expect(placeOf(issue(node(5), node(1, { 5: 0 }, "CLOSED")))).toEqual({ kind: "plain" });
  const elsewhere = { ...node(1, { 5: 0 }), repository: { nameWithOwner: "acme/other" } };
  expect(placeOf(issue(node(5), elsewhere))).toEqual({ kind: "plain" });
});

it("counts only its own repo's sub-issues towards a container, as the queue does", () => {
  const spec = node(1, { 2: 3 });
  spec.subIssues.nodes[0].repository = { nameWithOwner: "acme/other" };
  expect(placeOf(issue(spec))).toEqual({ kind: "spec" });
});

it("takes an issue whose sub-issues are all closed as plain", () => {
  const done = { ...node(5), subIssuesSummary: { total: 2, completed: 2 } };
  expect(placeOf(issue(done))).toEqual({ kind: "plain" });
});

it("prints one line per issue and exits 1 when any isn't plain, reading no labels", () => {
  const answer = (is: IssueTree) => ({ stdout: JSON.stringify({ data: { repository: { issue: is } } }) });
  const r = runWithFakeGh(script, { "api graphql": [answer(issue(node(89), spec12)), answer(issue(node(200)))] }, { args: ["89", "200"] });
  expect(r.stdout).toBe("#89 below-spec 12\n#200 plain\n");
  expect(r.status).toBe(1);
  expect(r.calls).toHaveLength(2);
  for (const c of r.calls) {
    expect(c.join(" ")).not.toMatch(/labels/);
    expect(c).toContain("owner={owner}");
  }
  expect(line(7, { kind: "container" })).toBe("#7 container");
});

it("exits 3 when GitHub can't be read, and 64 without issue numbers", () => {
  expect(runWithFakeGh(script, { "api graphql": [{ stderr: "HTTP 502", status: 1 }] }, { args: ["4"] }).status).toBe(3);
  expect(runWithFakeGh(script, {}, { args: [] }).status).toBe(64);
});
