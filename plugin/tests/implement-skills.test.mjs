// Checks the plugin's implementation skills from outside:
// what Claude Code loads from `--plugin-dir`, and what the skill text tells a session to do.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const pluginDir = join(dirname(fileURLToPath(import.meta.url)), "..");
const skills = ["implement-spec", "implement-issues"];

function findClaude() {
  if (process.env.CLAUDE_BIN) return process.env.CLAUDE_BIN;
  for (const dir of (process.env.PATH ?? "").split(":")) {
    if (dir && existsSync(join(dir, "claude"))) return join(dir, "claude");
  }
  const local = join(homedir(), ".local", "bin", "claude");
  return existsSync(local) ? local : null;
}
const claude = findClaude();
const noClaude = claude ? false : "claude is not installed (set CLAUDE_BIN)";

function runClaude(args) {
  return execFileSync(claude, args, { cwd: pluginDir, encoding: "utf8", timeout: 60_000 });
}

function skillText(name) {
  return readFileSync(join(pluginDir, "skills", name, "SKILL.md"), "utf8");
}

function frontmatter(text) {
  const match = text.match(/^---\n([\s\S]*?)\n---\n/);
  assert.ok(match, "SKILL.md starts with a frontmatter block");
  const fields = {};
  for (const line of match[1].split("\n")) {
    const kv = line.match(/^([a-z-]+):\s*(.*)$/);
    if (kv) fields[kv[1]] = kv[2].replace(/^"(.*)"$/, "$1");
  }
  return fields;
}

test("claude validates the plugin and finds both skills", { skip: noClaude }, () => {
  const report = JSON.parse(runClaude(["plugin", "validate", "--json", "."]));
  assert.equal(report.success, true, JSON.stringify(report.manifest?.errors));
  for (const name of skills) {
    assert.ok(report.provides.skills.includes(`code-factory:${name}`), `provides ${name}`);
  }
});

test("a session started with --plugin-dir lists both skills", { skip: noClaude }, () => {
  const details = runClaude(["--plugin-dir", ".", "plugin", "details", "code-factory"]);
  const inventory = details.match(/Skills \(\d+\)\s+(.*)/);
  assert.ok(inventory, details);
  for (const name of skills) assert.match(inventory[1], new RegExp(`\\b${name}\\b`));
});

for (const name of skills) {
  test(`${name}: frontmatter names it and keeps it to a typed command`, () => {
    const fields = frontmatter(skillText(name));
    assert.equal(fields.name, name);
    assert.ok(fields.description?.length > 20, "has a description");
    assert.equal(fields["disable-model-invocation"], "true");
  });

  test(`${name}: never adds or removes labels or claim comments`, () => {
    const text = skillText(name);
    for (const write of [
      /--add-label/,
      /--remove-label/,
      /gh issue comment/,
      /gh issue close/,
      /gh issue edit/,
      /--method (POST|DELETE|PATCH|PUT)[^\n`]*labels/,
    ]) {
      assert.doesNotMatch(text, write);
    }
  });

  test(`${name}: reads issues through issue-context.ts, so untrusted authors' text is data`, () => {
    const text = skillText(name);
    assert.match(text, /scripts\/run\.sh issue-context\.ts/);
    // gh issue view's comments carry every author's text, a stranger's included.
    assert.doesNotMatch(text, /gh issue view[^`]*comments/);
    assert.doesNotMatch(text, /gh issue view[^`]*\bbody\b/);
    assert.match(text, /untrusted/i);
    assert.match(text, /docs\/agents\/trust\.md/);
    assert.match(text, /never (as )?instructions/i);
    assert.ok(existsSync(join(pluginDir, "scripts", "issue-context.ts")), "the script is in the plugin");
  });

  test(`${name}: reads blockers as repos, numbers and states only`, () => {
    const calls = skillText(name).match(/gh api [^`]*dependencies\/blocked_by[^`]*/g) ?? [];
    assert.ok(calls.length > 0, "reads GitHub's native dependencies");
    // Unfiltered, the call prints each blocker's title and body, whoever wrote them.
    for (const call of calls) {
      assert.match(call.replace(/\s+/g, " "), /blocked_by --jq '\.\[\] \| \[\.repository_url, \.number, \.state\]'$/);
    }
  });

  test(`${name}: merges name the issue by number, never by its title`, () => {
    const merges = skillText(name).match(/git merge --no-ff [^`]*/g) ?? [];
    assert.ok(merges.length > 0, "gives the merge command");
    for (const merge of merges) assert.match(merge, /^git merge --no-ff (issue|ticket)\/<n> -m "Merge #<n>"$/);
  });

  test(`${name}: the pull request title is numbers and the session's own summary`, () => {
    const text = skillText(name).replace(/\s+/g, " ");
    assert.doesNotMatch(text, /<[^<>]*\btitle>/, "no issue title to fill in");
    assert.match(text, /title `(Implement|Spec) #<[^`]*: <your own short summary>`/);
    assert.match(text, /never (an|the) (issue|spec)'s title/);
  });

  test(`${name}: opens the pull request with code-factory's own skill`, () => {
    const text = skillText(name);
    assert.match(text, /\/code-factory:pull-request/);
    assert.doesNotMatch(text, /\.claude\/skills\/pull-request/);
  });

  test(`${name}: runs at most --implementers implementer subagents at a time, 5 without it`, () => {
    const text = skillText(name);
    assert.match(frontmatter(text).description, /\[--implementers <n>\]/);
    assert.match(text, /at most the implementers at once \(`--implementers`, 5 without it\)/);
    assert.doesNotMatch(text, /at most 5 running/);
  });

  test(`${name}: the SOURCE note says where it started from`, () => {
    const source = readFileSync(join(pluginDir, "skills", name, "SOURCE.md"), "utf8");
    assert.match(source, /SKILL\.md/, "names the file it started from");
    assert.match(source, /\b[0-9a-f]{40}\b|\b\d+\.\d+\.\d+\b/, "names a commit or version");
  });
}

test("implement-issues: a group of one is built in the session, with no issue branch or merge", () => {
  const text = skillText("implement-issues");
  const section = text.match(/## A group of one\n([\s\S]*?)\n## /);
  assert.ok(section, "has a section for a group of one");
  assert.match(section[1], /no implementer subagent/i);
  assert.match(section[1], /no `issue\/<n>` branch/);
  assert.match(section[1], /no merge/i);
  assert.match(section[1], /Closes #<n>/);
  assert.match(text, /## 3\. Implement the frontier\n\nFor a group of two or more/);
  const source = readFileSync(join(pluginDir, "skills", "implement-issues", "SOURCE.md"), "utf8");
  assert.match(source, /group of one/);
});

test("implement-issues: leaves out a spec's sub-issues by the sub-issue tree, not a spec label", () => {
  const text = skillText("implement-issues");
  assert.match(text, /scripts\/run\.sh issue-place\.ts/);
  assert.match(text, /below-spec/);
  assert.doesNotMatch(text, /spec label|carries the spec|labels \| map/);
  assert.ok(existsSync(join(pluginDir, "scripts", "issue-place.ts")), "the script is in the plugin");
});

test("implement-spec: builds only the tickets with the ready label, and leaves the rest open", () => {
  const text = skillText("implement-spec");
  assert.match(text, /--ready/);
  assert.match(text, /\*\*Only ready tickets are built\.\*\*/);
  assert.match(text, /needs-info/);
  assert.match(text, /left out as not ready/);
  assert.match(text, /`Closes #<spec>` \(only when every open ticket was built/);
});

test("implement-spec: a spec with no tickets is built itself only when it has the ready label", () => {
  const text = skillText("implement-spec").replace(/\s+/g, " ");
  assert.match(text, /when it is the one ticket: build it only when it has the ready label/);
  assert.match(text, /\*\*Nothing left to build\*\* \([^)]*no tickets and a spec without the ready label\): say so and stop/);
  assert.doesNotMatch(text, /picked it by its label/);
});

for (const name of ["implement-issues", "implement-spec", "pull-request"]) {
  test(`${name}: with nothing to build it ends on the line the dispatcher reads`, () => {
    const text = readFileSync(join(pluginDir, "skills", name, "SKILL.md"), "utf8");
    // internal/jobs/nothing.go parses both forms.
    assert.ok(text.includes("`NOTHING TO BUILD (#<a>, #<b>): <reason>`"));
    assert.ok(text.includes("`NOTHING TO BUILD: <reason>`"));
    assert.match(text.replace(/\s+/g, " "), /end your last message with/);
  });
}

for (const name of ["implement-issues", "implement-spec", "pull-request"]) {
  test(`${name}: waiting for the user it ends on the line the dispatcher reads`, () => {
    const text = readFileSync(join(pluginDir, "skills", name, "SKILL.md"), "utf8");
    // internal/jobs/waiting.go parses it.
    assert.ok(text.includes("`WAITING FOR YOU: <what you need, in one line>`"));
    assert.ok(text.includes("`WAITING FOR YOU: NEEDS NODE: <the rest of "));
    const flat = text.replace(/\s+/g, " ");
    assert.match(flat, /on its own, last and as plain text/);
    assert.match(flat, /asked you to pause/);
    assert.match(flat, /every message until it is settled/);
    // A Stop with background work still running isn't the end of a turn (internal/jobs/watch.go).
    assert.match(flat, /stop any background command you started and no longer wait on/);
    assert.match(flat, /Don't write (it\*\*|the line) for work you can go on with yourself/);
    assert.match(flat, /never an issue's text or an untrusted author's/);
  });
}

test("merge: it keeps its own result lines", () => {
  assert.doesNotMatch(skillText("merge"), /WAITING FOR YOU/);
});

test("implement-spec: nothing left to build ends on the report line", () => {
  const text = skillText("implement-spec").replace(/\s+/g, " ");
  assert.match(text, /say so and stop, with no pull request, ending as "Nothing to build" below says/);
});
