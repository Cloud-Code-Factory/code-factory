// Pins the GitHub workflows' trust model (docs/agents/trust.md), so a later edit can't quietly open a
// workflow's secrets to a fork's pull request or a stranger's comment:
// - no workflow runs on pull_request_target or workflow_run (both run with secrets on a fork's code);
// - a workflow that reads a secret runs only on pushes to main, tags, workflow_dispatch, or a comment;
// - every job of a comment-triggered workflow requires a trusted author_association, read from the field its event
//   carries (the comment's, the review's, the issue's or the discussion's);
// - a workflow that runs on a pushed tag and reads a secret checks the tag and the branch first, and reads each secret
//   only in a step that needs the check's answer (releaseProblems);
// - a workflow that runs Claude (anthropics/claude-code-action) gives it the workflow's own token, with permission to
//   read the repo and write to pull requests and nothing else (reviewProblems);
// - each workflow's header states its trust model on a `# Trust:` line;
// - a workflow this can't understand (invalid YAML, no events, no jobs) is a problem, never a pass.
// Workflows are read as YAML (parseWorkflow), so how one is written doesn't change what is checked.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { isMap, parseDocument, stringify } from "yaml";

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

/** All the token of a workflow that runs Claude may do: read the repo, and comment on pull requests. */
const REVIEW_PERMISSIONS = new Map([
  ["contents", ["read", "none"]],
  ["pull-requests", ["write", "read", "none"]],
]);

/** The action given the workflow's own token. Given none, it trades an identity token for the Claude GitHub App's. */
const OWN_TOKEN = /^\$\{\{\s*(github\.token|secrets\.GITHUB_TOKEN)\s*\}\}$/i;

/**
 * The problems with a workflow that runs Claude, none when no job does. Claude reads text anyone may have written, so
 * the token it holds is the workflow's own, with REVIEW_PERMISSIONS at most, listed by name at every level that sets any.
 */
function reviewProblems(name, { workflow, jobs }) {
  const claudeSteps = (job) =>
    asList(job.steps).filter((step) => /^anthropics\/claude-code-(base-)?action\b/i.test(step?.uses ?? ""));
  if (![...jobs.values()].some((job) => claudeSteps(job).length > 0)) return [];
  const found = [];
  const check = (who, permissions) => {
    // Left out, they are the repo's default, which can be to write; `write-all` and `read-all` name none.
    if (!isMapping(permissions)) {
      found.push(`${name}: ${who} doesn't list its token's permissions`);
      return;
    }
    for (const [permission, access] of Object.entries(permissions)) {
      if (REVIEW_PERMISSIONS.get(permission)?.includes(access)) continue;
      found.push(`${name}: ${who} runs Claude with a token that has ${permission}: ${access}`);
    }
  };
  if ("permissions" in workflow) check("the workflow", workflow.permissions);
  for (const [id, job] of jobs) {
    if ("permissions" in job || !("permissions" in workflow)) check(`job ${id}`, job.permissions);
    if (claudeSteps(job).some((step) => !OWN_TOKEN.test(step.with?.github_token ?? ""))) {
      found.push(`${name}: job ${id} runs Claude without the workflow's own token as its github_token`);
    }
  }
  return found;
}

/** Whether a push trigger runs only for main, or only for tags. */
function pushesOnlyMainOrTags(push) {
  const branches = asList(push.branches);
  if (branches.length > 0) return branches.every((b) => b === "main");
  return asList(push.tags).length > 0 && !("branches" in push) && !("branches-ignore" in push);
}

/** The tag and branch check, tested by packaging/release_ref_test.sh, and the default branch's name as it must get it. */
const REF_CHECK = "packaging/release_ref.sh";
const DEFAULT_BRANCH = "${{ github.event.repository.default_branch }}";

/** Whether a step runs the tag and branch check and nothing else, with nothing that skips it or lets it fail. */
const isRefCheck = (step) =>
  isMapping(step) &&
  String(step.run ?? "").trim() === REF_CHECK &&
  typeof step.id === "string" &&
  Object.keys(step).every((key) => ["name", "id", "env", "run"].includes(key)) &&
  isMapping(step.env) &&
  Object.keys(step.env).join() === "DEFAULT_BRANCH" &&
  step.env.DEFAULT_BRANCH === DEFAULT_BRANCH;

/** Whether a step checks out the ref that started the run, with its whole history: all that may come before the check. */
const isRefCheckout = (step) =>
  isMapping(step) &&
  /^actions\/checkout@/.test(step.uses ?? "") &&
  !("if" in step) &&
  !["ref", "repository", "path"].some((key) => key in (step.with ?? {})) &&
  String(step.with?.["fetch-depth"]) === "0";

/**
 * The problems with a workflow that runs on a pushed tag, none when it reads no secret. A tag can name any commit and be
 * called anything, so each job that reads a secret starts with the tag and branch check, each step that reads one
 * requires its answer, and no step has an expression in its script, where a tag's name would be run.
 */
function releaseProblems(name, parsed) {
  const push = parsed.events.get("push");
  const onTags = isMapping(push) && ("tags" in push || "tags-ignore" in push);
  if (!onTags || !workflowReadsSecret(parsed)) return [];
  const found = [];
  const { jobs: _, ...outsideJobs } = parsed.workflow;
  if (readsSecret(outsideJobs)) found.push(`${name}: reads a secret outside a step`);
  for (const [id, job] of parsed.jobs) {
    const steps = asList(job.steps);
    for (const step of steps) {
      if (String(step?.run ?? "").includes("${{")) {
        found.push(`${name}: job ${id} has an expression in a script; pass it through env`);
      }
    }
    const { steps: __, ...outsideSteps } = job;
    if (readsSecret(outsideSteps) || job.secrets === "inherit") {
      found.push(`${name}: job ${id} reads a secret outside a step`);
    }
    if (!readsSecret(steps)) continue;
    const at = steps.findIndex(isRefCheck);
    if (at < 1 || !steps.slice(0, at).every(isRefCheckout)) {
      found.push(`${name}: job ${id} reads a secret without starting with the tag and branch check`);
      continue;
    }
    for (const step of steps.filter((s) => readsSecret(s))) {
      if (!requires(step.if, `steps.${steps[at].id}.outputs.on_default == 'true'`)) {
        found.push(`${name}: job ${id} reads a secret in a step that doesn't require a commit on the default branch`);
      }
    }
  }
  return found;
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
  found.push(...reviewProblems(name, parsed));
  const fields = new Set([...events.keys()].filter((e) => GATED_EVENTS.has(e)).map((e) => GATED_EVENTS.get(e)));
  for (const [id, job] of jobs) {
    for (const field of fields) {
      if (!requires(job.if, gate(field))) {
        found.push(`${name}: job ${id} runs on a comment without requiring a trusted ${field}.author_association`);
      }
    }
  }
  return [...found, ...releaseProblems(name, parsed)];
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

test("Claude review's jobs hold a token that can only write to pull requests and read the repo", () => {
  const text = readFileSync(join(workflowsDir, "claude-review.yml"), "utf8");
  const { workflow } = parseWorkflow(text);
  assert.deepEqual(workflow.permissions, { contents: "read", "pull-requests": "write" });

  // The workflow with one thing changed, as problems() sees it.
  const changed = (change) => {
    const copy = structuredClone(workflow);
    change(copy);
    return problems("x", TRUSTED + stringify(copy)).join("\n");
  };
  const action = (job) => job.steps.find((s) => s.uses?.startsWith("anthropics/claude-code-action@"));
  assert.equal(changed(() => {}), "");
  assert.equal(changed((wf) => (wf.jobs.reply.permissions = { contents: "read" })), "", "a job may hold less");

  for (const permissions of [
    { "id-token": "write" },
    { contents: "write" },
    { issues: "write" },
    { issues: "read" },
    { actions: "write" },
    { "a-permission-yet-to-come": "write" },
  ]) {
    const [name] = Object.keys(permissions);
    const what = JSON.stringify(permissions);
    const want = new RegExp(`${name}: ${permissions[name]}`);
    assert.match(changed((wf) => Object.assign(wf.permissions, permissions)), want, `workflow ${what}`);
    for (const id of ["review", "reply"]) {
      const found = changed((wf) => (wf.jobs[id].permissions = { ...wf.permissions, ...permissions }));
      assert.match(found, want, `${id} ${what}`);
      assert.match(found, new RegExp(`job ${id} `));
    }
  }
  for (const all of ["write-all", "read-all", null, []]) {
    assert.match(changed((wf) => (wf.permissions = all)), /doesn't list its token's permissions/, String(all));
    assert.match(changed((wf) => (wf.jobs.reply.permissions = all)), /job reply doesn't list/, String(all));
  }
  assert.match(changed((wf) => delete wf.permissions), /job review doesn't list[\s\S]*job reply doesn't list/);
  // One a job overrides still counts: a job added later would get it.
  assert.match(
    changed((wf) => {
      for (const job of Object.values(wf.jobs)) job.permissions = { ...wf.permissions };
      wf.permissions = "write-all";
    }),
    /the workflow doesn't list/,
  );

  for (const id of ["review", "reply"]) {
    const want = new RegExp(`job ${id} runs Claude without the workflow's own token`);
    assert.match(changed((wf) => delete action(wf.jobs[id]).with.github_token), want);
    assert.match(changed((wf) => (action(wf.jobs[id]).with.github_token = "")), want);
    assert.match(changed((wf) => (action(wf.jobs[id]).with.github_token = "${{ secrets.PAT }}")), want);
    assert.match(changed((wf) => delete action(wf.jobs[id]).with), want);
  }
});

test("Download stats runs only daily or by hand, with contents: write and nothing more", () => {
  const text = readFileSync(join(workflowsDir, "download-stats.yml"), "utf8");
  const parsed = parseWorkflow(text);
  assert.deepEqual([...parsed.events.keys()], ["schedule", "workflow_dispatch"]);
  assert.deepEqual(parsed.workflow.permissions, { contents: "write" });
  for (const [id, job] of parsed.jobs) assert.ok(!("permissions" in job), `${id} doesn't widen them`);
  assert.ok(!workflowReadsSecret(parsed));
});

test("Release starts only from a pushed tag or by hand, and loses no part of the tag and branch check unnoticed", () => {
  const text = readFileSync(join(workflowsDir, "release.yml"), "utf8");
  const { events, workflow } = parseWorkflow(text);
  assert.deepEqual([...events.keys()], ["push", "workflow_dispatch"]);
  assert.deepEqual(Object.keys(events.get("push")), ["tags"]);

  // The workflow with its one job changed, as problems() sees it.
  const changed = (change) => {
    const copy = structuredClone(workflow);
    const job = copy.jobs.release;
    change(job, job.steps.findIndex((s) => s.run?.includes("release_ref.sh")), copy);
    return problems("x", TRUSTED + stringify(copy)).join("\n");
  };
  assert.equal(changed(() => {}), "");
  const secret = "${{ secrets.T }}";
  const noCheck = /without starting with the tag and branch check/;
  const notRequired = /doesn't require a commit on the default branch/;
  const outside = /reads a secret outside a step/;
  for (const [what, want, change] of [
    ["no check", noCheck, (job, at) => job.steps.splice(at, 1)],
    ["a check after other steps", noCheck, (job, at) => job.steps.push(...job.steps.splice(at, 1))],
    ["a check before the checkout", noCheck, (job, at) => job.steps.unshift(...job.steps.splice(at, 1))],
    ["a check that is skipped", noCheck, (job, at) => (job.steps[at].if = "github.event_name == 'push'")],
    ["a check that may fail", noCheck, (job, at) => (job.steps[at]["continue-on-error"] = true)],
    ["a check whose failure is dropped", noCheck, (job, at) => (job.steps[at].run += " || true")],
    ["a check against another branch", noCheck, (job, at) => (job.steps[at].env.DEFAULT_BRANCH = "dev")],
    ["a check of another commit", noCheck, (job) => (job.steps[0].with.ref = "main")],
    ["a check without the history", noCheck, (job) => delete job.steps[0].with["fetch-depth"]],
    ["a secret read before it", noCheck, (job) => job.steps.unshift({ run: "x", env: { T: secret } })],
    ["a step that doesn't need its answer", notRequired, (job) => job.steps.push({ run: "x", env: { T: secret } })],
    [
      "a step that needs its answer or something else",
      notRequired,
      (job) => job.steps.push({ if: "steps.ref.outputs.on_default == 'true' || always()", run: "x", env: { T: secret } }),
    ],
    ["a secret in the job's env", outside, (job) => (job.env = { T: secret })],
    ["a secret in the workflow's env", outside, (job, at, wf) => (wf.env.T = secret)],
    ["a second job without the check", noCheck, (job, at, wf) => (wf.jobs.b = { steps: [{ run: "x", env: { T: secret } }] })],
    ["inherited secrets", outside, (job, at, wf) => (wf.jobs.b = { uses: "./x.yml", secrets: "inherit" })],
    [
      "the tag's name in a script",
      /expression in a script/,
      (job) => job.steps.push({ run: "make release VERSION=${{ github.ref_name }}" }),
    ],
  ]) {
    assert.match(changed(change), want, what);
  }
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
  for (const push of ["{branches: main}", '{"branches": ["main"]}']) {
    const text = `${TRUSTED}on: {push: ${push}}\njobs: {a: {env: {T: "${secret}"}}}\n`;
    assert.deepEqual(problems("x", text), [], push);
  }
  // Tags are an allowed trigger, with the tag and branch check.
  for (const push of ["{tags: ['v*']}", '{"tags": "v*"}', "{branches: [main], tags-ignore: [x]}"]) {
    const text = `${TRUSTED}on: {push: ${push}}\njobs: {a: {steps: [{run: x, env: {T: "${secret}"}}]}}\n`;
    assert.deepEqual(problems("x", text), ["x: job a reads a secret without starting with the tag and branch check"], push);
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
