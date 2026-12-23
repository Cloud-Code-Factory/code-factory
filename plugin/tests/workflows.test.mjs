// Pins the GitHub workflows' trust model (docs/agents/trust.md), so a later edit can't quietly open a
// workflow's secrets to a fork's pull request or a stranger's comment:
// - no workflow runs on pull_request_target or workflow_run (both run with secrets on a fork's code);
// - a workflow that reads a secret runs only on pushes to main, tags, workflow_dispatch, or a comment;
// - every job of a comment-triggered workflow requires a trusted author_association, read from the field its event
//   carries (the comment's, the review's, the issue's or the discussion's);
// - each workflow's header states its trust model on a `# Trust:` line;
// - a workflow this can't understand (invalid YAML, no events, no jobs) is a problem, never a pass.
// Workflows are read as YAML (parseWorkflow), so how one is written doesn't change what is checked.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { isMap, parseDocument } from "yaml";

const workflowsDir = join(dirname(fileURLToPath(import.meta.url)), "..", "..", ".github", "workflows");
const files = readdirSync(workflowsDir).filter((f) => /\.ya?ml$/.test(f));

/** The gate a job's `if:` must carry for an event whose author_association is at `field`. */
export const gate = (field) =>
  `contains(fromJSON('[\"OWNER\",\"MEMBER\",\"COLLABORATOR\"]'), ${field}.author_association)`;

/** The exact gate a comment-triggered job's `if:` must carry. */
export const TRUSTED_AUTHOR = gate("github.event.comment");

/** The events anyone can trigger by writing, each with the object whose author_association a job must check. */
const GATED_EVENTS = new Map([
  ["issue_comment", "github.event.comment"],
  ["pull_request_review_comment", "github.event.comment"],
  ["discussion_comment", "github.event.comment"],
  ["pull_request_review", "github.event.review"],
  ["issues", "github.event.issue"],
  ["discussion", "github.event.discussion"],
]);

const isMapping = (v) => typeof v === "object" && v !== null && !Array.isArray(v);

/** A value that may be written as one item or a list of them, as a list. */
const asList = (v) => (v === undefined || v === null ? [] : Array.isArray(v) ? v : [v]);

/** `on:` as a Map of each event to its settings ({} when it has none), empty when it isn't one of on's three forms. */
function eventsOf(on) {
  if (isMapping(on)) return new Map(Object.entries(on).map(([event, settings]) => [event, settings ?? {}]));
  const names = asList(on);
  return new Map(names.every((n) => typeof n === "string" && n) ? names.map((n) => [n, {}]) : []);
}

/**
 * A workflow's text as what the rules check:
 * - header: the text above `on:`, comments included;
 * - workflow: the whole file as plain values, anchors and merge keys resolved;
 * - events: a Map of each trigger to its settings;
 * - jobs: a Map of each job's id to its values, as written in the file (if, permissions, environment, steps, ...);
 * - errors: why it can't be understood, if it can't.
 */
export function parseWorkflow(text) {
  const failed = (error) => ({ header: "", workflow: {}, events: new Map(), jobs: new Map(), errors: [error] });
  // YAML 1.2, as GitHub reads it: `on` is a string, not 1.1's true.
  const doc = parseDocument(text, { version: "1.2", merge: true });
  const invalid = [...doc.errors, ...doc.warnings];
  if (invalid.length > 0) return failed(`not valid YAML: ${invalid[0].message}`);
  let workflow;
  try {
    workflow = doc.toJS();
  } catch (err) {
    return failed(`not valid YAML: ${err.message}`);
  }
  if (workflow !== null && !isMapping(workflow)) return failed("not a mapping");
  workflow ??= {};

  const errors = [];
  const events = eventsOf(workflow.on);
  if (events.size === 0) errors.push("no events under on:");
  const jobs = new Map(isMapping(workflow.jobs) ? Object.entries(workflow.jobs) : []);
  if (jobs.size === 0) errors.push("no jobs under jobs:");
  for (const [id, job] of jobs) {
    if (isMapping(job)) continue;
    errors.push(`job ${id} is not a mapping`);
    jobs.set(id, {});
  }
  const on = isMap(doc.contents) ? doc.contents.items.find((pair) => pair.key?.value === "on") : undefined;
  return { header: text.slice(0, on?.key.range[0] ?? 0), workflow, events, jobs, errors };
}

/** Every string in a parsed value, keys included. */
function* strings(value) {
  if (typeof value === "string") yield value;
  else if (Array.isArray(value)) for (const v of value) yield* strings(v);
  else if (isMapping(value)) for (const [k, v] of Object.entries(value)) yield* [k, ...strings(v)];
}

// An expression's string literal: '...', with '' escaping a quote.
const LITERAL = "'(?:[^']|'')*'";

// Any read of the secrets context inside an expression but GITHUB_TOKEN (secrets.X, toJSON(secrets), secrets['X'],
// secrets.*, format('{0}', secrets.X); names are case-insensitive). The word inside an expression's string literal or
// outside any expression reads nothing.
const readsSecret = (value) =>
  [...strings(value)].some((s) =>
    [...s.matchAll(new RegExp(`\\$\\{\\{((?:${LITERAL}|[^'])*?)\\}\\}`, "g"))].some(([, expr]) =>
      /(?<![\w.-])secrets\b(?!\s*\.\s*GITHUB_TOKEN\b)/i.test(expr.replace(new RegExp(LITERAL, "g"), "''")),
    ),
  );

/** Whether anything in a workflow reads a secret, a reusable workflow's `secrets: inherit` included. */
const workflowReadsSecret = ({ workflow, jobs }) =>
  readsSecret(workflow) || [...jobs.values()].some((job) => job.secrets === "inherit");

/** An expression's tokens: spacing dropped, and all but string literals lowercased, since names ignore case. */
const tokens = (expr) =>
  (expr.match(new RegExp(`${LITERAL}|&&|\\|\\||[\\w.*-]+|\\S`, "g")) ?? []).map((t) =>
    t.startsWith("'") ? t : t.toLowerCase(),
  );

/** Tokens split at an operator outside any brackets. */
function splitAt(toks, operator) {
  const parts = [[]];
  let depth = 0;
  for (const t of toks) {
    if (t === "(" || t === "[") depth++;
    if (t === ")" || t === "]") depth--;
    if (depth === 0 && t === operator) parts.push([]);
    else parts.at(-1).push(t);
  }
  return parts;
}

/** Whether the whole of toks is inside one pair of parentheses. */
function wrapped(toks) {
  if (toks[0] !== "(") return false;
  let depth = 0;
  const close = toks.findIndex((t) => (t === "(" ? ++depth : t === ")" ? --depth : depth) === 0);
  return close === toks.length - 1;
}

/** The conditions that must all hold for toks to: its parts joined by &&, through parentheses but never into an ||. */
function conjuncts(toks) {
  if (wrapped(toks)) return conjuncts(toks.slice(1, -1));
  if (splitAt(toks, "||").length > 1) return [toks];
  const parts = splitAt(toks, "&&");
  return parts.length > 1 ? parts.flatMap(conjuncts) : [toks];
}

/** Whether a job's `if:` can't hold unless the condition does: not negated, compared, or one side of an ||. */
function requires(jobIf, condition) {
  let expr = String(jobIf ?? "");
  if (expr.includes("${{")) {
    // Anything around the braces, a newline too, makes the condition a non-empty string, which always holds.
    const whole = expr.match(/^\$\{\{([\s\S]*)\}\}$/);
    if (!whole || whole[1].includes("${{")) return false;
    expr = whole[1];
  }
  const want = tokens(condition).join(" ");
  return conjuncts(tokens(expr)).some((c) => c.join(" ") === want);
}

/** Whether a push trigger runs only for main, or only for tags. */
function pushesOnlyMainOrTags(push) {
  const branches = asList(push.branches);
  if (branches.length > 0) return branches.every((b) => b === "main");
  return asList(push.tags).length > 0 && !("branches" in push) && !("branches-ignore" in push);
}

/** The problems with one workflow's text, none when it keeps the trust model. */
export function problems(name, text) {
  const parsed = parseWorkflow(text);
  const { header, events, jobs } = parsed;
  const found = parsed.errors.map((e) => `${name}: ${e}`);
  if (!/^# Trust: /m.test(header)) found.push(`${name}: its header has no "# Trust:" line`);
  for (const event of events.keys()) {
    if (event === "pull_request_target" || event === "workflow_run") {
      found.push(`${name}: triggers on ${event}, which runs with secrets on a fork's code`);
    }
  }
  if (workflowReadsSecret(parsed)) {
    for (const [event, settings] of events) {
      if (event === "workflow_dispatch" || GATED_EVENTS.has(event)) continue;
      if (event === "push" && pushesOnlyMainOrTags(settings)) continue;
      found.push(`${name}: reads a secret and triggers on ${event}`);
    }
  }
  const fields = new Set([...events.keys()].filter((e) => GATED_EVENTS.has(e)).map((e) => GATED_EVENTS.get(e)));
  for (const [id, job] of jobs) {
    for (const field of fields) {
      if (!requires(job.if, gate(field))) {
        found.push(`${name}: job ${id} runs on a comment without requiring a trusted ${field}.author_association`);
      }
    }
  }
  return found;
}

for (const file of files) {
  test(`${file} keeps the trust model`, () => {
    assert.deepEqual(problems(file, readFileSync(join(workflowsDir, file), "utf8")), []);
  });
}

test("Claude review's two jobs both require a trusted author", () => {
  const text = readFileSync(join(workflowsDir, "claude-review.yml"), "utf8");
  const { jobs } = parseWorkflow(text);
  assert.deepEqual([...jobs.keys()], ["review", "reply"]);
  for (const [id, job] of jobs) assert.ok(requires(job.if, TRUSTED_AUTHOR), id);
});

test("Download stats runs only daily or by hand, with contents: write and nothing more", () => {
  const text = readFileSync(join(workflowsDir, "download-stats.yml"), "utf8");
  const parsed = parseWorkflow(text);
  assert.deepEqual([...parsed.events.keys()], ["schedule", "workflow_dispatch"]);
  assert.deepEqual(parsed.workflow.permissions, { contents: "write" });
  for (const [id, job] of parsed.jobs) assert.ok(!("permissions" in job), `${id} doesn't widen them`);
  assert.ok(!workflowReadsSecret(parsed));
});

test("the check catches a job that loses the gate, a pull_request_target, and a secret on pull_request", () => {
  const review = readFileSync(join(workflowsDir, "claude-review.yml"), "utf8");
  const ungated = review.replace(`&& ${TRUSTED_AUTHOR}\n`, "");
  assert.notEqual(ungated, review, "the gate is written as `&& <gate>`");
  assert.match(problems("x", ungated).join("\n"), /job (review|reply) runs on a comment without/);

  const target = "# Trust: none\non:\n  pull_request_target:\njobs:\n  a:\n    runs-on: ubuntu-latest\n";
  assert.match(problems("x", target).join("\n"), /pull_request_target/);

  const leak =
    "# Trust: none\non:\n  pull_request:\njobs:\n  a:\n    steps:\n      - run: echo ${{ secrets.TOKEN }}\n";
  assert.match(problems("x", leak).join("\n"), /reads a secret and triggers on pull_request/);

  const inherit =
    "# Trust: none\non:\n  pull_request:\njobs:\n  a:\n    uses: ./.github/workflows/x.yml\n    secrets: inherit\n";
  assert.match(problems("x", inherit).join("\n"), /reads a secret and triggers on pull_request/);
  const all = "# Trust: none\non:\n  pull_request:\njobs:\n  a:\n    env:\n      S: ${{ toJSON(secrets) }}\n";
  assert.match(problems("x", all).join("\n"), /reads a secret and triggers on pull_request/);
  for (const expr of ["format('{0}', secrets.T)", "toJSON(secrets.*)", "secrets['T']"]) {
    const sneaky = `# Trust: none\non:\n  pull_request:\njobs:\n  a:\n    env:\n      S: \${{ ${expr} }}\n`;
    assert.match(problems("x", sneaky).join("\n"), /reads a secret and triggers on pull_request/, expr);
  }
  const quoted = inherit.replace("secrets: inherit", "secrets: 'inherit'");
  assert.match(problems("x", quoted).join("\n"), /reads a secret and triggers on pull_request/);
  const token = "# Trust: none\non:\n  pull_request:\njobs:\n  a:\n    env:\n      T: ${{ secrets.github_token }}\n      O: ${{ steps.secrets.outputs.sign }}\n";
  assert.deepEqual(problems("x", token), []);

  const branch = "# Trust: x\non:\n  push:\n    branches: [main, dev]\njobs:\n  a:\n    env:\n      T: ${{ secrets.T }}\n";
  assert.match(problems("x", branch).join("\n"), /triggers on push/);

  assert.match(problems("x", "on:\n  push:\n").join("\n"), /no "# Trust:" line/);

  const blockList = "# Trust: x\non:\n  push:\n    branches:\n      - main\n      - dev\njobs:\n  a:\n    env:\n      T: ${{ secrets.T }}\n";
  assert.match(problems("x", blockList).join("\n"), /triggers on push/);
  assert.deepEqual(problems("x", blockList.replace("      - dev\n", "")), []);
  assert.deepEqual(problems("x", blockList.replace("      - main\n      - dev\n", "      - 'main'  # only\n")), []);
});

test("a string literal naming secrets reads none", () => {
  const literal =
    "# Trust: none\non:\n  pull_request:\njobs:\n  a:\n    steps:\n      - run: echo \"${{ format('no secrets here, {0}', github.sha) }}\"\n        name: uses secrets\n";
  assert.deepEqual(problems("x", literal), []);
  const escaped = literal.replace("'no secrets here, {0}'", "'it''s {0}', secrets.T");
  assert.match(problems("x", escaped).join("\n"), /reads a secret and triggers on pull_request/);
});

test("each event's gate reads the author_association its event carries", () => {
  const wf = (event, field) =>
    `# Trust: x\non:\n  ${event}:\njobs:\n  a:\n    if: >-\n      true\n      && ${gate(field)}\n`;
  for (const [event, field] of [
    ["issue_comment", "github.event.comment"],
    ["pull_request_review", "github.event.review"],
    ["issues", "github.event.issue"],
    ["discussion", "github.event.discussion"],
  ]) {
    assert.deepEqual(problems("x", wf(event, field)), [], event);
  }
  for (const event of ["issues", "discussion", "pull_request_review"]) {
    assert.match(
      problems("x", wf(event, "github.event.comment")).join("\n"),
      /without requiring a trusted github\.event\.(issue|discussion|review)\.author_association/,
      event,
    );
  }
  const both = "# Trust: x\non:\n  issue_comment:\n  issues:\njobs:\n  a:\n    if: " + TRUSTED_AUTHOR + "\n";
  assert.match(problems("x", both).join("\n"), /github\.event\.issue\.author_association/);
});

const TRUSTED = "# Trust: x\n";

test("a workflow that can't be understood is reported, never passed", () => {
  const jobs = "jobs:\n  a:\n    runs-on: x\n";
  for (const [text, want] of [
    ["", /no events/],
    ["- on\n- jobs\n", /not a mapping/],
    [`on:\n${jobs}`, /no events/],
    [`on: []\n${jobs}`, /no events/],
    [`on: {}\n${jobs}`, /no events/],
    [`on: 3\n${jobs}`, /no events/],
    [`on: [push, {pull_request_target: }]\n${jobs}`, /no events/],
    [`name: x\n${jobs}`, /no events/],
    // YAML 1.1 reads the key as the boolean true.
    [`%YAML 1.1\n---\non: push\n${jobs}`, /no events/],
    ["on: push\n", /no jobs/],
    ["on: push\njobs:\n", /no jobs/],
    ["on: push\njobs: {}\n", /no jobs/],
    ["on: push\njobs: [a]\n", /no jobs/],
    ["on: push\njobs:\n  a:\n", /job a is not a mapping/],
    [`on: push\non: pull_request\n${jobs}`, /not valid YAML/],
    [`on: [push\n${jobs}`, /not valid YAML/],
    [`on: *missing\n${jobs}`, /not valid YAML/],
    [`on: push\n${jobs}---\non: push\n${jobs}`, /not valid YAML/],
  ]) {
    assert.match(problems("x", TRUSTED + text).join("\n"), want, JSON.stringify(text));
  }
});

test("the same rules hold however the YAML is written", () => {
  const secret = "${{ secrets.T }}";
  for (const text of [
    `on:\n    pull_request:\njobs:\n    a:\n        env:\n            T: ${secret}\n`,
    `"on":\n  "pull_request":\n"jobs":\n  "a":\n    "env": {"T": "${secret}"}\n`,
    `'on': pull_request\njobs: {a: {env: {T: "${secret}"}}}\n`,
    `on: [push, pull_request]\njobs:\n  a:\n    env:\n      T: >-\n        \${{\n        secrets.T }}\n`,
    `on: {pull_request: {branches: [main]}}\njobs: {a: {uses: ./x.yml, secrets: inherit}}\n`,
    `on: pull_request\njobs:\n  a:\n    "secrets":\n      inherit\n`,
    `on: pull_request\njobs:\n  a:\n    env:\n      T: "\\u0024{{ secrets.T }}"\n`,
    `on: pull_request\njobs:\n  a:\n    env:\n      T: \${{ format('}}', secrets.T) }}\n`,
  ]) {
    assert.match(problems("x", TRUSTED + text).join("\n"), /reads a secret and triggers on pull_request/, text);
  }
  for (const on of [
    '"on": {"pull_request_target": {}}',
    "on: [push, pull_request_target]",
    "on:\n- pull_request_target",
    "x: &e\n  pull_request_target:\non: *e",
    "x: &e\n  pull_request_target:\non:\n  <<: *e\n  push:",
  ]) {
    const text = `${TRUSTED}${on}\njobs: {a: {runs-on: x}}\n`;
    assert.match(problems("x", text).join("\n"), /triggers on pull_request_target/, on);
  }
  for (const push of ["{branches: main}", '{"branches": ["main"]}', "{tags: ['v*']}"]) {
    const text = `${TRUSTED}on: {push: ${push}}\njobs: {a: {env: {T: "${secret}"}}}\n`;
    assert.deepEqual(problems("x", text), [], push);
  }
  for (const push of ["", "{branches: [main, dev]}", "{branches-ignore: [main], tags: ['v*']}", "{paths: ['tags:']}"]) {
    const text = `${TRUSTED}on: {push: ${push}}\njobs: {a: {env: {T: "${secret}"}}}\n`;
    assert.match(problems("x", text).join("\n"), /triggers on push/, push);
  }
  // The word in a comment, or under another key, reads nothing.
  const comment = `${TRUSTED}on: pull_request\njobs:\n  a: # ${secret}\n    with: {secrets: inherit}\n`;
  assert.deepEqual(problems("x", comment), []);
});

test("the trusted-author check must be one a comment job can't run without", () => {
  const g = TRUSTED_AUTHOR;
  const check = (cond) =>
    problems("x", `${TRUSTED}on: issue_comment\njobs:\n  a:\n    if: ${JSON.stringify(cond)}\n`).join("\n");
  for (const cond of [
    g,
    `\${{ ${g} }}`,
    `${g}\n`,
    `(${g})`,
    `x && (y || z) && ${g}`,
    `((x && ${g}) && y)`,
    `github.event.comment.body == '|| (' && ${g}`,
    `Contains( fromJson('["OWNER","MEMBER","COLLABORATOR"]'),github.event.comment.author_association )`,
  ]) {
    assert.equal(check(cond), "", cond);
  }
  for (const cond of [
    "",
    `!${g}`,
    `! ${g}`,
    `!(${g})`,
    `x && !(y && ${g})`,
    `\${{ !${g} }}`,
    `${g} == false`,
    `false == ${g}`,
    `${g} || x`,
    `x || ${g}`,
    `x && ${g} || y`,
    `x && (${g} || y)`,
    `\${{ ${g} || x }}`,
    `x == '${g.replaceAll("'", "''")}'`,
    // Text around ${{ }} makes the condition a non-empty string, which is always true.
    `\${{ ${g} }} && x`,
    `!\${{ ${g} }}`,
    `\${{ ${g} }}\n`,
    `\${{ ${g} }} \${{ x }}`,
  ]) {
    assert.match(check(cond), /job a runs on a comment without requiring/, cond);
  }
  const none = `${TRUSTED}"on": {"issue_comment": {}}\njobs: {a: {runs-on: x}}\n`;
  assert.match(problems("x", none).join("\n"), /job a runs on a comment without requiring/);
});
