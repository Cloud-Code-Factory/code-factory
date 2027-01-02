// Checks needs-node.sh and the skills that run it: each skill that runs a node script checks node first,
// before its first script, and stops on a NEEDS NODE line; the script reads the minimum from package.json.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const pluginDir = join(dirname(fileURLToPath(import.meta.url)), "..");
const script = join(pluginDir, "scripts", "needs-node.sh");
const minimum = JSON.parse(readFileSync(join(pluginDir, "package.json"), "utf8")).engines.node.replace(/^>=/, "");

// run runs needs-node.sh with a PATH holding only a fake node that prints version (none: no node at all).
function run(version) {
  const bin = mkdtempSync(join(tmpdir(), "needs-node-"));
  if (version !== undefined) {
    writeFileSync(join(bin, "node"), `#!/bin/sh\necho ${version}\n`);
    chmodSync(join(bin, "node"), 0o755);
  }
  const ran = spawnSync("/bin/sh", [script], { encoding: "utf8", env: { PATH: `${bin}:/usr/bin:/bin` } });
  rmSync(bin, { recursive: true, force: true });
  return ran;
}

test("needs-node: silent with the minimum or newer", () => {
  for (const v of [`v${minimum}`, "v999.0.0"]) {
    const r = run(v);
    assert.equal(r.status, 0, v);
    assert.equal(r.stdout, "");
  }
});

test("needs-node: no node names the minimum", () => {
  const r = run(undefined);
  assert.equal(r.status, 1);
  assert.match(r.stdout, new RegExp(`^NEEDS NODE: node >=${minimum.replaceAll(".", "\\.")} isn't installed`));
});

test("needs-node: an older node names the version found and the one needed", () => {
  const r = run("v20.11.1");
  assert.equal(r.status, 1);
  assert.ok(r.stdout.startsWith(`NEEDS NODE: node >=${minimum}, but this machine has v20.11.1`), r.stdout);
});

test("needs-node: a node that doesn't run is no node", () => {
  const r = run("");
  assert.equal(r.status, 1);
  assert.match(r.stdout, /^NEEDS NODE: .*doesn't run/);
});

// A Mac's sh is bash, which can stop at a quote that dash takes.
test("the scripts parse in bash", { skip: spawnSync("bash", ["-c", ":"]).status !== 0 && "no bash here" }, () => {
  for (const name of ["needs-node.sh", "run.sh", "repo-node.sh"]) {
    const r = spawnSync("bash", ["-n", join(pluginDir, "scripts", name)], { encoding: "utf8" });
    assert.equal(r.status, 0, `${name}: ${r.stderr}`);
  }
});

for (const name of ["implement-issues", "implement-spec", "pull-request", "merge", "explain-issue"]) {
  test(`${name}: checks node before its first script, and never works around it`, () => {
    const skill = readFileSync(join(pluginDir, "skills", name, "SKILL.md"), "utf8");
    const check = skill.indexOf("sh ${CLAUDE_PLUGIN_ROOT}/scripts/needs-node.sh");
    const first = skill.indexOf("sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh ");
    assert.ok(check >= 0, "no needs-node.sh");
    assert.ok(first > check, "a node script comes before needs-node.sh");
    assert.doesNotMatch(skill, /node (\$\{CLAUDE_PLUGIN_ROOT\}|<plugin root>)/, "a script run on the repo's node");
    assert.match(skill, /NEEDS NODE:/);
    assert.match(skill, /Never work around it/);
  });
}

// A pre-release or build suffix is dropped, the numbers before it standing for the version, as plugin.ParseVersion
// (Go) does: the worker readiness check and the skills agree.
test("needs-node: a pre-release or build suffix is dropped", () => {
  const [major, minor, patch] = minimum.split(".").map(Number);
  for (const v of [`v${minimum}-rc.1`, `v${major + 1}.0.0-nightly20261201abc`, `v${minimum}+build.5`]) {
    const r = run(v);
    assert.equal(r.status, 0, `${v}: ${r.stdout}${r.stderr}`);
    assert.equal(r.stdout, "", v);
    assert.equal(r.stderr, "", v);
  }
  const older = patch > 0 ? `v${major}.${minor}.${patch - 1}-rc.1` : `v${major - 1}.99.0-rc.1`;
  const r = run(older);
  assert.equal(r.status, 1, older);
  assert.ok(r.stdout.startsWith(`NEEDS NODE: node >=${minimum}, but this machine has ${older}`), r.stdout);
  assert.equal(r.stderr, "");
});

test("needs-node: a version that isn't one is refused", () => {
  for (const v of ["v26.x.1", "v26..1", "v26.15.1."]) {
    const r = run(v);
    assert.equal(r.status, 1, v);
    assert.match(r.stdout, /^NEEDS NODE: .*which isn't one/, v);
  }
});

// machine is a temporary folder with a fake node in each folder nodes names, which prints its version, or its arguments
// when it is asked to run a script.
function machine(nodes) {
  const root = mkdtempSync(join(tmpdir(), "needs-node-"));
  for (const [dir, version] of Object.entries(nodes)) {
    mkdirSync(join(root, dir));
    writeFileSync(join(root, dir, "node"), `#!/bin/sh\n[ "$1" = --version ] && echo ${version} && exit\necho "${version}" "$@"\n`);
    chmodSync(join(root, dir, "node"), 0o755);
  }
  return root;
}

const runScript = (root, args, env = {}) =>
  spawnSync("/bin/sh", [join(pluginDir, "scripts", "run.sh"), ...args], {
    encoding: "utf8",
    env: { PATH: `${join(root, "path")}:/usr/bin:/bin`, ...env },
  });

test("run.sh: runs the script on the Node Code Factory found, else the one on PATH", (t) => {
  const root = machine({ path: "v25.2.0", found: "v999.0.0" });
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const script = join(pluginDir, "scripts", "issue-context.ts");
  let r = runScript(root, ["issue-context.ts", "3", "a b"], { CODE_FACTORY_NODE: join(root, "found", "node") });
  assert.equal(r.stdout, `v999.0.0 ${script} 3 a b\n`);
  // One that has gone since, or was too old when it was found: a good one on PATH is taken.
  writeFileSync(join(root, "path", "node"), `#!/bin/sh\necho v${minimum}\n`);
  for (const gone of [join(root, "gone", "node"), ""]) {
    r = runScript(root, ["issue-context.ts", "3"], { CODE_FACTORY_NODE: gone });
    assert.equal(r.stdout, `v${minimum}\n`);
  }
});

test("run.sh: with no good enough Node, one NEEDS NODE line names the one found", (t) => {
  const root = machine({ path: "v22.1.0", found: "v25.2.0" });
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const r = runScript(root, ["issue-context.ts", "3"], { CODE_FACTORY_NODE: join(root, "found", "node") });
  assert.equal(r.status, 1);
  assert.match(r.stdout, /^NEEDS NODE: node >=[0-9.]+, but this machine has v25\.2\.0 [^\n]*\n$/);
});

test("run.sh: only the plugin's own scripts", () => {
  for (const args of [[], ["../tests/needs-node.test.mjs"], ["/tmp/x.ts"]]) {
    const r = spawnSync("/bin/sh", [join(pluginDir, "scripts", "run.sh"), ...args], { encoding: "utf8" });
    assert.equal(r.status, 2);
    assert.match(r.stderr, /^usage:/);
  }
});
