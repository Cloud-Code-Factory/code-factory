// Checks the pull-request skill from outside: that Claude Code loads it from the plugin,
// and that every script it tells a session to run is one the plugin ships.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const pluginDir = join(dirname(fileURLToPath(import.meta.url)), "..");
const skill = readFileSync(join(pluginDir, "skills", "pull-request", "SKILL.md"), "utf8");

function findClaude() {
  if (process.env.CLAUDE_BIN) return process.env.CLAUDE_BIN;
  for (const dir of (process.env.PATH ?? "").split(":")) {
    if (dir && existsSync(join(dir, "claude"))) return join(dir, "claude");
  }
  const local = join(homedir(), ".local", "bin", "claude");
  return existsSync(local) ? local : null;
}
const claude = findClaude();

test("claude validates the plugin and finds pull-request", { skip: !claude && "no claude" }, () => {
  const report = JSON.parse(
    execFileSync(claude, ["plugin", "validate", "--json", "."], { cwd: pluginDir, encoding: "utf8", timeout: 60_000 }),
  );
  assert.equal(report.success, true);
  assert.ok(report.provides.skills.includes("code-factory:pull-request"));
});

test("pull-request: it runs only as a typed command", () => {
  assert.match(skill, /^---\nname: pull-request\n/);
  assert.match(skill, /\ndisable-model-invocation: true\n/);
});

test("pull-request: every script it runs ships in the plugin", () => {
  const scripts = [...skill.matchAll(/\$\{CLAUDE_PLUGIN_ROOT\}\/scripts\/([\w-]+\.ts)/g)].map((m) => m[1]);
  assert.deepEqual(
    [...new Set(scripts)].sort(),
    ["claude-review.ts", "request-claude-review.ts", "wait-for-checks.ts"],
  );
  for (const script of scripts) assert.ok(existsSync(join(pluginDir, "scripts", script)), script);
});

test("pull-request: the title is the session's own words, never an issue's title", () => {
  const text = skill.replace(/\s+/g, " ");
  assert.match(text, /--title "<your own short summary> \(#<issue>\)"/);
  assert.match(text, /never an issue's title/);
});
