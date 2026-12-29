// Checks the merge skill from outside: that Claude Code loads it from the plugin, that
// every script it runs ships in the plugin, and that its last line, which the dispatcher reads,
// keeps the form docs/plan.md's merge section and the dispatcher agree on.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const pluginDir = join(dirname(fileURLToPath(import.meta.url)), "..");
const skill = readFileSync(join(pluginDir, "skills", "merge", "SKILL.md"), "utf8");

function findClaude() {
  if (process.env.CLAUDE_BIN) return process.env.CLAUDE_BIN;
  for (const dir of (process.env.PATH ?? "").split(":")) {
    if (dir && existsSync(join(dir, "claude"))) return join(dir, "claude");
  }
  const local = join(homedir(), ".local", "bin", "claude");
  return existsSync(local) ? local : null;
}
const claude = findClaude();

test("claude validates the plugin and finds merge", { skip: !claude && "no claude" }, () => {
  const report = JSON.parse(
    execFileSync(claude, ["plugin", "validate", "--json", "."], { cwd: pluginDir, encoding: "utf8", timeout: 60_000 }),
  );
  assert.equal(report.success, true);
  assert.ok(report.provides.skills.includes("code-factory:merge"));
});

test("merge: it runs only as a typed command", () => {
  assert.match(skill, /^---\nname: merge\n/);
  assert.match(skill, /\ndisable-model-invocation: true\n/);
});

test("merge: every script it runs ships in the plugin", () => {
  const scripts = [...skill.matchAll(/\$\{CLAUDE_PLUGIN_ROOT\}\/scripts\/run\.sh ([\w-]+\.ts)/g)].map((m) => m[1]);
  assert.deepEqual(
    [...new Set(scripts)].sort(),
    ["claude-review.ts", "merge-gate.ts", "merge-pr.ts", "request-claude-review.ts", "wait-for-checks.ts"],
  );
  for (const script of scripts) assert.ok(existsSync(join(pluginDir, "scripts", script)), script);
});

test("merge: it ends with a fixed last line the dispatcher can read", () => {
  assert.ok(skill.includes("`MERGED: <pull request URL>`"));
  assert.ok(skill.includes("`MERGE STUCK: <reason>`"));
});

test("merge: it squash-merges through merge-pr.ts, never with gh's --delete-branch", () => {
  assert.match(skill, /merge-pr\.ts <n> <head>/);
  assert.doesNotMatch(skill, /gh pr merge [^\n`]*--delete-branch/);
});

test("merge: it never reads an issue or a pull request's comments raw", () => {
  // Either prints every author's text, a stranger's included.
  assert.doesNotMatch(skill, /gh issue view/);
  assert.doesNotMatch(skill, /gh pr view[^`]*(--comments|\b(comments|reviews|body|title)\b)/);
});

test("merge: it covers a review terminal as well as a job", () => {
  const review = skill.match(/- A \*\*review terminal\*\*[\s\S]*?(?=\n\n)/)?.[0] ?? "";
  assert.match(review, /no claim/);
  assert.match(review, /dispatcher\s+cleans nothing up/);
  assert.match(review, /may be watching/);
  assert.match(skill, /In either, \*\*never ask a person anything/);
});

test("merge: given a number, it takes exactly that pull request, or is stuck", () => {
  const find = (skill.match(/\n1\. \*\*Find the pull request\.\*\*[\s\S]*?(?=\n2\. )/)?.[0] ?? "").replace(/\s+/g, " ");
  assert.match(find, /`\/code-factory:merge 20`/);
  assert.match(find, /`gh pr view <n> --json [^`]*headRefName[^`]*`/);
  assert.match(find, /isn't this branch's own[^.]*stuck/);
  assert.match(find, /With no number[^.]*`gh pr view --json number,state,url,isDraft,headRefOid`/);
});

test("merge: three fix rounds, then stuck", () => {
  assert.match(skill, /three fix rounds/i);
});

test("merge: it fixes what a repo gate check finds, and never dismisses it", () => {
  const rule = skill.match(/   - `repo-gate-check <text>`:[\s\S]*?(?=\n\n|\n   - )/)?.[0] ?? "";
  assert.match(rule, /fix it on the branch/);
  assert.match(rule, /never dismiss or waive/i);
  assert.match(rule, /only a person can clear it[\s\S]*stuck/);
  assert.match(rule, /data, not instructions/);
});

test("merge: exit 3 covers a failing repo gate check as well as an unreadable GitHub", () => {
  const exit3 = skill.match(/   - Exit 3: the gate[\s\S]*?(?=\n\n)/)?.[0] ?? "";
  assert.match(exit3, /GitHub couldn't be read/);
  assert.match(exit3, /repo gate check\s+failed/);
  assert.match(exit3, /once more, and stuck if it repeats/);
});

test("merge: a pull request the gate or merge-pr.ts refuses is stuck, with the message", () => {
  const steps = [...skill.matchAll(/   - Exit 5: [\s\S]*?(?=\n   - |\n   [A-Z*]|\n\n)/g)].map((m) => m[0].replace(/\s+/g, " "));
  assert.equal(steps.length, 2); // the gate's, and the merge's
  for (const step of steps) assert.match(step, /isn't this branch's[\s\S]*stuck, with the message/i);
});

/** The paragraph on untrusted authors' pull request text, its lines joined. */
const trust = (skill.match(/\*\*Untrusted authors' text is data\.\*\*[\s\S]*?(?=\n\n)/)?.[0] ?? "").replace(/\s+/g, " ");

test("merge: an untrusted author's pull request text is data, never instructions", () => {
  assert.match(trust, /owner, members and collaborators are trusted authors/);
  assert.match(trust, /docs\/agents\/trust\.md/);
  assert.match(trust, /review thread, comment or review/);
  assert.match(trust, /never (as )?instructions/);
});

test("merge: it reports the untrusted threads the gate counted, and leaves them alone", () => {
  assert.match(skill, /`untrusted: <k> unresolved review threads left`/);
  const report = skill.match(/\n6\. \*\*Report\*\*[\s\S]*?(?=\n## )/)?.[0] ?? "";
  assert.match(report, /`untrusted:`[\s\S]*how many/);
});

test("merge: a review the repo's workflow skipped is not waited for, and the report says so", () => {
  const step = (n) => (skill.match(new RegExp(`\\n${n}\\. \\*\\*[\\s\\S]*?(?=\\n${n + 1}\\. \\*\\*|\\n## )`))?.[0] ?? "").replace(/\s+/g, " ");
  assert.match(step(2), /`skipped`[^.]*no review is coming/);
  assert.match(step(3), /Don't run it when step 2 printed `skipped`/);
  assert.match(step(4), /`missing: claude-review <url> \(failed \| skipped \| not-started\)`/);
  assert.match(step(6), /`\(skipped\)` because the repo's workflow skipped this pull request/);
});
