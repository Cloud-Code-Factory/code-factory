import { fileURLToPath } from "node:url";

import { expect, it } from "vitest";

import { runWithFakeGh, type Scenario } from "./testdata/run-with-fake-gh.ts";

const script = fileURLToPath(new URL("./wait-for-checks.ts", import.meta.url));

/** Runs wait-for-checks against a fake `gh` that gives these replies, polling without a pause. */
function runWith(extraEnv: Record<string, string>, scenario: Scenario, args = ["12"]) {
  return runWithFakeGh(script, scenario, {
    args,
    env: { WAIT_FOR_CHECKS_INTERVAL_MS: "0", ...extraEnv },
  });
}
const run = (scenario: Scenario, args = ["12"]) => runWith({}, scenario, args);

const prView = (mergeable: string, head = "abc1234def") => ({
  stdout: JSON.stringify({ mergeable, headRefOid: head }),
});
const checks = (list: { name: string; bucket: string }[], status = 0) => ({
  stdout: JSON.stringify(list.map((c) => ({ ...c, link: `https://example.test/${c.name}` }))),
  status,
});

it("exits 0 when every check on the head commit passed", () => {
  const ran = run({
    "pr view": [prView("MERGEABLE")],
    "pr checks": [checks([{ name: "Test", bucket: "pass" }, { name: "Lint", bucket: "pass" }])],
  });
  expect(ran.stderr).toBe("");
  expect(ran.status).toBe(0);
});

it("exits 1 naming the check that failed, with its link", () => {
  const ran = run({
    "pr view": [prView("MERGEABLE")],
    // gh exits 1 when a check failed, and still prints the list.
    "pr checks": [checks([{ name: "Test", bucket: "fail" }, { name: "Lint", bucket: "pass" }], 1)],
  });
  expect(ran.status).toBe(1);
  expect(ran.stdout).toContain("failed: Test https://example.test/Test");
  expect(ran.stdout).not.toContain("Lint");
});

it("exits 2 when the pull request conflicts with its base, without watching checks", () => {
  const ran = run({ "pr view": [prView("CONFLICTING")] });
  expect(ran.status).toBe(2);
  expect(ran.calls.some((call) => call[1] === "checks")).toBe(false);
});

it("waits while GitHub works out whether it merges, then watches the checks", () => {
  const ran = run({
    "pr view": [prView("UNKNOWN"), prView("UNKNOWN"), prView("MERGEABLE")],
    "pr checks": [checks([{ name: "Test", bucket: "pass" }])],
  });
  expect(ran.status).toBe(0);
  expect(ran.calls.filter((call) => call[1] === "view")).toHaveLength(3);
});

it("exits 3 when GitHub never works out whether it merges", () => {
  const ran = run({ "pr view": [prView("UNKNOWN")] });
  expect(ran.status).toBe(3);
  expect(ran.stdout).toContain("checks: not-started");
});

it("keeps watching while checks are pending, then reports the outcome", () => {
  const ran = run({
    "pr view": [prView("MERGEABLE")],
    "pr checks": [
      // gh exits 8 while checks are pending.
      checks([{ name: "Test", bucket: "pending" }, { name: "Lint", bucket: "pass" }], 8),
      checks([{ name: "Test", bucket: "pending" }, { name: "Lint", bucket: "pass" }], 8),
      checks([{ name: "Test", bucket: "pass" }, { name: "Lint", bucket: "pass" }]),
    ],
  });
  expect(ran.status).toBe(0);
  expect(ran.stdout).toContain("checks: green");
  expect(ran.calls.filter((call) => call[1] === "checks")).toHaveLength(3);
});

it("waits for checks to start on a new head, and exits 3 when none ever do", () => {
  const none = { stderr: "no checks reported on the 'feature' branch\n", status: 1 };
  const started = run({
    "pr view": [prView("MERGEABLE")],
    "pr checks": [none, none, checks([{ name: "Test", bucket: "pass" }])],
  });
  expect(started.status).toBe(0);

  const never = run({ "pr view": [prView("MERGEABLE")], "pr checks": [none] });
  expect(never.status).toBe(3);
  expect(never.stdout).toContain("checks: not-started");
  expect(never.stderr).toContain("abc1234d");
});

it("doesn't count a skipped check against the pull request, but does a cancelled one", () => {
  const skipped = run({
    "pr view": [prView("MERGEABLE")],
    "pr checks": [checks([{ name: "Test", bucket: "pass" }, { name: "Deploy", bucket: "skipping" }])],
  });
  expect(skipped.status).toBe(0);

  const cancelled = run({
    "pr view": [prView("MERGEABLE")],
    "pr checks": [checks([{ name: "Test", bucket: "cancel" }], 1)],
  });
  expect(cancelled.status).toBe(1);
  expect(cancelled.stdout).toContain("failed: Test");
});

it("exits 4 naming what is still pending when it stops waiting", () => {
  const ran = runWith({ WAIT_FOR_CHECKS_MAX_POLLS: "3" }, {
    "pr view": [prView("MERGEABLE")],
    "pr checks": [checks([{ name: "Test", bucket: "pending" }], 8)],
  });
  expect(ran.status).toBe(4);
  expect(ran.stdout).toContain("pending: Test https://example.test/Test");
  expect(ran.calls.filter((call) => call[1] === "checks")).toHaveLength(3);
});

it("exits 5 when GitHub can't be read", () => {
  const ran = run({ "pr view": [{ stderr: "HTTP 502\n", status: 1 }] });
  expect(ran.status).toBe(5);
});

it("exits 64 with its usage on a missing or non-numeric argument, asking gh nothing", () => {
  for (const args of [[], ["not-a-number"]]) {
    const ran = run({}, args);
    expect(ran.status).toBe(64);
    expect(ran.stderr).toContain("usage:");
    expect(ran.calls).toEqual([]);
  }
});
