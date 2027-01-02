// Pins the GitHub workflows' trust model (docs/agents/trust.md), so a later edit can't quietly open a
// workflow's secrets to a fork's pull request or a stranger's comment:
// - no workflow runs on pull_request_target or workflow_run (both run with secrets on a fork's code);
// - a workflow that reads a secret runs only on pushes to main, tags, workflow_dispatch, or a comment, or when another
//   workflow calls it: the caller, which must pass it each secret, is checked for what starts it;
// - every job of a comment-triggered workflow requires a trusted author_association, read from the field its event
//   carries (the comment's, the review's, the issue's or the discussion's);
// - a workflow that runs on a pushed tag and reads a secret checks the tag and the branch first, and reads each secret
//   only in a step that needs the check's answer, in a job that names the release environment, restores no cache, installs
//   nothing and keeps no checkout credentials; only such a job may write to the repo (releaseProblems);
// - the one other way such a workflow may use secrets is to pass Cloudflare's, by name, to a workflow of this repo, once
//   a job with that check has published a release (callProblems);
// - in any workflow, a job that reads a signing or tap secret names the release environment (environmentProblems);
// - a workflow that runs Claude (anthropics/claude-code-action) gives it the workflow's own token, with permission to
//   read the repo and write to pull requests and nothing else (reviewProblems);
// - each workflow's header states its trust model on a `# Trust:` line;
// - a workflow this can't understand (invalid YAML, no events, no jobs) is a problem, never a pass.
// Workflows are read as YAML (parseWorkflow), so how one is written doesn't change what is checked.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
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
const readsSecret = (value) => secretsRead(value).length > 0;

/** The secrets a value reads, by name in capitals; "*" for a read that doesn't name one as secrets.NAME. */
const secretsRead = (value) =>
  [...strings(value)].flatMap((s) =>
    [...s.matchAll(new RegExp(`\\$\\{\\{((?:${LITERAL}|[^'])*?)\\}\\}`, "g"))].flatMap(([, expr]) =>
      [
        ...expr
          .replace(new RegExp(LITERAL, "g"), "''")
          .matchAll(/(?<![\w.-])secrets\b(?!\s*\.\s*GITHUB_TOKEN\b)(?:\s*\.\s*([\w-]+))?/gi),
      ].map(([, name]) => name?.toUpperCase() ?? "*"),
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

/** The environment whose rules (a required reviewer, which refs may use it) stand in front of the release's secrets. */
const RELEASE_ENVIRONMENT = "release";
const namesReleaseEnvironment = (job) =>
  (isMapping(job.environment) ? job.environment.name : job.environment) === RELEASE_ENVIRONMENT;

/** Whether a value reads a signing or tap secret, or secrets it doesn't name, which may be one. */
const readsReleaseSecret = (value) =>
  secretsRead(value).some((name) => name === "*" || /^(MACOS|NOTARY|HOMEBREW)_/.test(name));

/** The problems with where any workflow reads the signing and tap secrets: only a job in the release environment may. */
function environmentProblems(name, { workflow, jobs }) {
  const found = [];
  const { jobs: _, ...outsideJobs } = workflow;
  if (readsReleaseSecret(outsideJobs)) found.push(`${name}: reads a signing or tap secret outside a job`);
  for (const [id, job] of jobs) {
    if ((readsReleaseSecret(job) || job.secrets === "inherit") && !namesReleaseEnvironment(job)) {
      found.push(`${name}: job ${id} may read a signing or tap secret without naming the ${RELEASE_ENVIRONMENT} environment`);
    }
  }
  return found;
}

/** Whether a job's token can only read. With no permissions set anywhere, it has the repo's default, which may write. */
function readOnly(job, workflow) {
  const permissions = job.permissions ?? workflow.permissions;
  if (isMapping(permissions)) return Object.values(permissions).every((p) => p === "read" || p === "none");
  return permissions === "read-all";
}

/** All the actions a job that reads a release's secrets may use: none that restores a cache or installs anything. */
const SIGNING_ACTIONS = /^actions\/(checkout|download-artifact|upload-artifact)@/;

/** Whether a step reads a secret, or says something, only for a commit the job's tag and branch check passed. */
const needsRefCheck = (step, check) => requires(step.if, `steps.${check.id}.outputs.on_default == 'true'`);

/**
 * The problems with a job of a tag's workflow that passes secrets to another workflow. It may pass only Cloudflare's, each
 * by name, to a workflow in this repo (which comes from the same commit), and only when a job it needs says it published a
 * release: an output named published, of a step that requires the tag and branch check's answer.
 */
function callProblems(name, id, job, jobs) {
  const found = [];
  if (!String(job.uses).startsWith("./")) found.push(`${name}: job ${id} passes secrets to a workflow outside this repo`);
  if (!secretsRead(job.secrets).every((s) => s.startsWith("CLOUDFLARE_"))) {
    found.push(`${name}: job ${id} passes a workflow a secret other than Cloudflare's`);
  }
  const published = asList(job.needs).some((need) => {
    const steps = asList(jobs.get(need)?.steps);
    const check = steps.find(isRefCheck);
    const says = steps.find(
      (s) => s?.id && jobs.get(need).outputs?.published === `\${{ steps.${s.id}.outputs.published }}`,
    );
    return check && says && needsRefCheck(says, check) && requires(job.if, `needs.${need}.outputs.published == 'true'`);
  });
  if (!published) found.push(`${name}: job ${id} passes secrets to a workflow without requiring a release`);
  return found;
}

/**
 * The problems with a workflow that runs on a pushed tag, none when it reads no secret. A tag can name any commit and be
 * called anything, so each job that reads a secret starts with the tag and branch check, each step that reads one
 * requires its answer, and no step has an expression in its script, where a tag's name would be run. A job that reads a
 * secret is in the release environment, uses only SIGNING_ACTIONS and keeps no checkout credentials; any other job, such
 * as the build, has a token that can only read. A job that passes secrets to another workflow has callProblems' rules.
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
    if (typeof job.uses === "string" && isMapping(job.secrets) && readsSecret(job.secrets)) {
      found.push(...callProblems(name, id, job, parsed.jobs));
      delete outsideSteps.secrets;
    }
    if (readsSecret(outsideSteps) || job.secrets === "inherit") {
      found.push(`${name}: job ${id} reads a secret outside a step`);
    }
    if (!namesReleaseEnvironment(job) && !readOnly(job, parsed.workflow)) {
      found.push(`${name}: job ${id} has a token that may write, outside the ${RELEASE_ENVIRONMENT} environment`);
    }
    if (!readsSecret(steps)) continue;
    if (!namesReleaseEnvironment(job)) {
      found.push(`${name}: job ${id} reads a secret without naming the ${RELEASE_ENVIRONMENT} environment`);
    }
    for (const step of steps.filter((s) => isMapping(s) && "uses" in s)) {
      if (!SIGNING_ACTIONS.test(step.uses)) {
        found.push(`${name}: job ${id} reads a secret and uses ${step.uses}, which may restore a cache or install something`);
      } else if (/^actions\/checkout@/.test(step.uses) && step.with?.["persist-credentials"] !== false) {
        found.push(`${name}: job ${id} reads a secret and keeps a checkout's credentials`);
      }
    }
    const at = steps.findIndex(isRefCheck);
    if (at < 1 || !steps.slice(0, at).every(isRefCheckout)) {
      found.push(`${name}: job ${id} reads a secret without starting with the tag and branch check`);
      continue;
    }
    for (const step of steps.filter((s) => readsSecret(s))) {
      if (!needsRefCheck(step, steps[at])) {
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
      // Its caller passes it every secret but an environment's, which a job that names one reads by itself.
      if (event === "workflow_call" && [...jobs.values()].every((job) => !("environment" in job))) continue;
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
  return [...found, ...environmentProblems(name, parsed), ...releaseProblems(name, parsed)];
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

test("Mac tests runs only nightly or by hand, reads no secret, and tests as the release's Build job does", () => {
  const read = (name) => parseWorkflow(readFileSync(join(workflowsDir, name), "utf8"));
  const mac = read("mac-tests.yml");
  assert.deepEqual([...mac.events.keys()], ["schedule", "workflow_dispatch"]);
  assert.deepEqual(mac.workflow.permissions, { contents: "read" });
  assert.ok(!workflowReadsSecret(mac));
  const job = (parsed, id) => new Map(parsed.jobs).get(id);
  const step = (parsed, id) => job(parsed, id).steps.find((s) => s.name === "Test");
  const release = read("release.yml");
  assert.equal(job(mac, "test")["runs-on"], job(release, "build")["runs-on"]);
  // The signing keys are only ever on GitHub's own machine.
  assert.match(job(release, "sign")["runs-on"], /^macos-/);
  assert.deepEqual(step(mac, "test"), step(release, "build"));
});

test("Test's Go jobs test every package once between them, a new one too, and fail when they can't list them", () => {
  const parsed = parseWorkflow(readFileSync(join(workflowsDir, "test.yml"), "utf8"));
  assert.ok(!workflowReadsSecret(parsed));
  const job = parsed.jobs.get("go");
  // A matrix cancels its other jobs when one fails, unless it says not to.
  assert.equal(job.strategy["fail-fast"], false);
  assert.equal(job.env.CODE_FACTORY_REQUIRE_TMUX, "1");
  assert.equal(job.env.CODE_FACTORY_REQUIRE_WORKER, "1");
  const suites = job.strategy.matrix.include;
  assert.equal(suites.length, 3);
  const step = job.steps.find((s) => s.run?.includes("make test-go"));
  assert.ok(!("if" in step) && !("continue-on-error" in step) && !("continue-on-error" in job));

  const temp = mkdtempSync(join(tmpdir(), "go-jobs-"));
  try {
    const made = join(temp, "made");
    // The step as the runner runs it, with a go that lists a module m, and a make that records what it is asked for.
    const run = (suite, goList) => {
      writeFileSync(join(temp, "go"), `#!/bin/sh\n[ "$1" = list ] && shift || exit 2\n${goList}\n`, { mode: 0o755 });
      writeFileSync(join(temp, "make"), `#!/bin/sh\nprintf '%s\\n' "$@" > '${made}'\n`, { mode: 0o755 });
      rmSync(made, { force: true });
      const env = { PATH: `${temp}:${process.env.PATH}` };
      for (const [name, value] of Object.entries(step.env)) {
        env[name] = value.replace(/\$\{\{ matrix\.([\w-]+) \}\}/g, (_, key) => suite[key] ?? "");
      }
      const { status } = spawnSync("bash", ["-e", "-c", step.run], { env, encoding: "utf8" });
      if (!existsSync(made)) return { failed: status !== 0 };
      const [target, pkg, ...more] = readFileSync(made, "utf8").trimEnd().split("\n");
      assert.deepEqual([status, target, more], [0, "test-go", []]);
      assert.match(pkg, /^PKG=\S/);
      return pkg.slice("PKG=".length).split(" ").map((p) => p.replace(/^\.\//, "m/"));
    };
    const named = 'for p; do echo "m/${p#./}"; done';
    const lists = (all) => `if [ "$*" = ./... ]; then ${all}; else ${named}; fi`;

    const packages = ["m/cmd/new", "m/internal/server", "m/internal/server/sub", "m/internal/serverless", "m/internal/testworker"];
    const split = suites.map((suite) => run(suite, lists(`printf '%s\\n' ${packages.join(" ")}`)));
    assert.deepEqual(split, [
      ["m/internal/server"],
      ["m/internal/testworker"],
      ["m/cmd/new", "m/internal/server/sub", "m/internal/serverless"],
    ]);

    const others = suites[2];
    const failures = {
      "go list fails": "exit 1",
      "go list fails partway": lists("echo m/cmd/new; exit 1"),
      "it lists nothing": lists(":"),
      "only the other jobs' packages are left": lists("printf '%s\\n' m/internal/server m/internal/testworker"),
      "a package the other jobs name is gone": `if [ "$*" = ./... ]; then echo m/cmd/new; else echo m/internal/server; exit 1; fi`,
    };
    for (const [why, goList] of Object.entries(failures)) assert.deepEqual(run(others, goList), { failed: true }, why);
    // An entry that names no packages would otherwise run them all.
    assert.deepEqual(run({}, lists("echo m/cmd/new")), { failed: true });
  } finally {
    rmSync(temp, { recursive: true, force: true });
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

  // The workflow with its sign job changed, as problems() sees it.
  const changed = (change) => {
    const copy = structuredClone(workflow);
    const job = copy.jobs.sign;
    change(job, job.steps.findIndex((s) => s.run?.includes("release_ref.sh")), copy);
    return problems("x", TRUSTED + stringify(copy)).join("\n");
  };
  assert.equal(changed(() => {}), "");
  const secret = "${{ secrets.T }}";
  const noCheck = /without starting with the tag and branch check/;
  const notRequired = /doesn't require a commit on the default branch/;
  const outside = /reads a secret outside a step/;
  const unpublished = /passes secrets to a workflow without requiring a release/;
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
    ["the site's secrets inherited", outside, (job, at, wf) => (wf.jobs.site.secrets = "inherit")],
    [
      "a signing secret passed to the site",
      /passes a workflow a secret other than Cloudflare's/,
      (job, at, wf) => (wf.jobs.site.secrets.T = "${{ secrets.NOTARY_API_KEY_P8 }}"),
    ],
    [
      "the site's secrets passed to another repo's workflow",
      /passes secrets to a workflow outside this repo/,
      (job, at, wf) => (wf.jobs.site.uses = "a/b/.github/workflows/site.yml@main"),
    ],
    ["the site's secrets passed on any run", unpublished, (job, at, wf) => delete wf.jobs.site.if],
    ["the site's secrets passed whatever happened", unpublished, (job, at, wf) => (wf.jobs.site.if += " || always()")],
    ["a site that doesn't wait for the release", unpublished, (job, at, wf) => (wf.jobs.site.needs = "build")],
    ["a published that another job says", unpublished, (job, at, wf) => (wf.jobs.sign.outputs.published = "true")],
    [
      "a published that doesn't need the check",
      unpublished,
      (job) => delete job.steps.find((s) => s.id === "published").if,
    ],
    ["no environment", /reads a secret without naming the release environment/, (job) => delete job.environment],
    ["another environment", /reads a secret without naming the release environment/, (job) => (job.environment = "dev")],
    ["a cache", /may restore a cache/, (job) => job.steps.push({ uses: "actions/cache/restore@v6" })],
    ["a toolchain", /may restore a cache or install/, (job) => job.steps.push({ uses: "actions/setup-go@v7" })],
    ["kept credentials", /keeps a checkout's credentials/, (job) => delete job.steps[0].with["persist-credentials"]],
    ["a second checkout's", /keeps a checkout's credentials/, (job) => job.steps.push({ uses: "actions/checkout@v7" })],
    ["a build that can write", /job build has a token that may write/, (job, at, wf) => (wf.jobs.build.permissions = { contents: "write" })],
    ["a build with write-all", /job build has a token that may write/, (job, at, wf) => (wf.jobs.build.permissions = "write-all")],
    [
      "a build with the repo's default token",
      /job build has a token that may write/,
      (job, at, wf) => {
        delete wf.permissions;
        delete wf.jobs.build.permissions;
      },
    ],
  ]) {
    assert.match(changed(change), want, what);
  }
});

test("Release signs what a build job without secrets built, once its tests passed", () => {
  const { jobs, workflow } = parseWorkflow(readFileSync(join(workflowsDir, "release.yml"), "utf8"));
  assert.deepEqual([...jobs.keys()], ["build", "sign", "site"]);
  const { build, sign } = Object.fromEntries(jobs);
  assert.ok(!readsSecret(build));
  assert.ok(readOnly(build, workflow));
  assert.deepEqual(sign.permissions, { contents: "write" });

  // A failing test ends the build job before it uploads anything, and the sign job never starts.
  const runs = (job, command) => job.steps.findIndex((s) => new RegExp(`^\\s*${command}\\b`, "m").test(s.run ?? ""));
  assert.ok(runs(build, "make test") > 0 && runs(build, "make test") < runs(build, "make release-build"));
  assert.ok(!("continue-on-error" in build) && build.steps.every((s) => !("continue-on-error" in s) && !("if" in s)));
  assert.deepEqual(asList(sign.needs), ["build"]);
  assert.ok(!("if" in sign));

  // The one artifact the sign job takes is the build's, checked against the digest the build gave for it.
  const uses = (job, action) => job.steps.filter((s) => s.uses?.startsWith(`actions/${action}@`));
  assert.equal(uses(build, "upload-artifact").length, 1);
  assert.deepEqual(uses(sign, "download-artifact").map((s) => s.with.name), [uses(build, "upload-artifact")[0].with.name]);
  assert.notEqual(uses(sign, "upload-artifact")[0].with.name, uses(build, "upload-artifact")[0].with.name);
  assert.ok(sign.steps.some((s) => s.env?.SHA256 === "${{ needs.build.outputs.sha256 }}"));
});

test("Release deploys the site last, from the commit it published, for a plain version only", () => {
  const { jobs } = parseWorkflow(readFileSync(join(workflowsDir, "release.yml"), "utf8"));
  const { build, sign, site } = Object.fromEntries(jobs);
  assert.equal(site.uses, "./.github/workflows/site.yml");
  assert.deepEqual(site.with, { ref: "${{ github.sha }}" });
  assert.deepEqual(asList(site.needs), ["sign"]);
  assert.ok(requires(site.if, "needs.sign.outputs.published == 'true'"));
  // What release_ref.sh lets through has a hyphen only in a pre-release part.
  assert.ok(requires(site.if, "!contains(github.ref_name, '-')"));
  assert.ok(!("continue-on-error" in site), "a failed deploy shows");
  for (const job of [build, sign]) assert.ok(!asList(job.needs).includes("site"), "the release never waits for the site");

  // Published only once the cask is updated, and by a run that publishes, which one by hand never is.
  const at = sign.steps.findIndex((s) => s.id === "published");
  assert.ok(at > sign.steps.findIndex((s) => s.name === "Update the cask"));
  assert.ok(requires(sign.steps[at].if, "steps.secrets.outputs.publish == 'true'"));
  const which = sign.steps.find((s) => s.id === "secrets").run;
  assert.match(which, /"\$GITHUB_EVENT_NAME" = push \] && \[ "\$GITHUB_REF_TYPE" = tag \]; then\n\s*publish=true/);
});

test("Deploy site starts only from the Release workflow or by hand", () => {
  const { events, jobs, workflow } = parseWorkflow(readFileSync(join(workflowsDir, "site.yml"), "utf8"));
  assert.deepEqual([...events.keys()], ["workflow_call", "workflow_dispatch"]);
  assert.ok(readOnly(jobs.get("deploy"), workflow));
  // A ref typed by hand reaches the checkout, and no script.
  const { steps } = jobs.get("deploy");
  for (const step of steps) assert.ok(!String(step.run ?? "").includes("${{"), step.name);
  const checkout = steps.find((s) => s.uses?.startsWith("actions/checkout@"));
  assert.equal(checkout.with.ref, "${{ inputs.ref || steps.latest.outputs.ref }}");
  assert.equal(steps.find((s) => s.id === "latest").if, "inputs.ref == ''");
});

test("Deploy site with no ref takes the latest plain version on the tap, and stops when there is none", () => {
  const { jobs } = parseWorkflow(readFileSync(join(workflowsDir, "site.yml"), "utf8"));
  const { run } = jobs.get("deploy").steps.find((s) => s.id === "latest");
  const temp = mkdtempSync(join(tmpdir(), "site-ref-"));
  try {
    const output = join(temp, "output");
    const latest = (gh) => {
      writeFileSync(join(temp, "gh"), `#!/bin/sh\n${gh}\n`, { mode: 0o755 });
      writeFileSync(output, "");
      const env = { PATH: `${temp}:${process.env.PATH}`, GITHUB_OUTPUT: output };
      const { status } = spawnSync("bash", ["-e", "-c", run], { env, encoding: "utf8" });
      return [status, readFileSync(output, "utf8")];
    };
    // The tap doesn't mark a pre-release as one, and a patch to an older version can be the newest release.
    assert.deepEqual(latest("printf '%s\\n' v0.9.2 v0.11.0-rc.1 v0.10.0 v0.9.1"), [0, "ref=refs/tags/v0.10.0\n"]);
    assert.deepEqual(latest("echo v0.1.0-rc.1"), [1, ""]);
    assert.deepEqual(latest("exit 1"), [1, ""]);
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
});

test("Deploy site has the full history and the tags, which the pages' dates come from, and stops without them", () => {
  const { jobs } = parseWorkflow(readFileSync(join(workflowsDir, "site.yml"), "utf8"));
  const { steps } = jobs.get("deploy");
  const checkout = steps.findIndex((s) => s.uses?.startsWith("actions/checkout@"));
  assert.equal(steps[checkout].with["fetch-depth"], 0);
  const check = steps.findIndex((s) => s.name === "Check the history and the tags");
  assert.ok(checkout < check && check < steps.findIndex((s) => s.name === "Build"));

  const temp = mkdtempSync(join(tmpdir(), "site-history-"));
  try {
    const env = { PATH: process.env.PATH, HOME: temp, GIT_CONFIG_NOSYSTEM: "1" };
    const git = (...args) => {
      const { status, stderr } = spawnSync("git", ["-c", "user.name=t", "-c", "user.email=t@t", ...args], { cwd: temp, env, encoding: "utf8" });
      assert.equal(status, 0, stderr);
    };
    const run = (dir) => {
      const { status, stdout } = spawnSync("bash", ["-e", "-c", steps[check].run], { cwd: join(temp, dir), env, encoding: "utf8" });
      return [status, stdout];
    };
    git("init", "-q", "full");
    for (const message of ["one", "two"]) git("-C", "full", "commit", "-q", "--allow-empty", "-m", message);
    const untagged = run("full");
    assert.equal(untagged[0], 1);
    assert.match(untagged[1], /^::error::.*tags/);

    git("-C", "full", "tag", "v1.0.0");
    assert.deepEqual(run("full"), [0, ""]);

    git("clone", "-q", "--depth", "1", "--branch", "v1.0.0", `file://${join(temp, "full")}`, "shallow");
    const shallow = run("shallow");
    assert.equal(shallow[0], 1);
    assert.match(shallow[1], /^::error::.*history/);
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
});

test("a workflow others call may read secrets, but not an environment's, which its caller never passes", () => {
  const wf = (job) => `${TRUSTED}on: {workflow_call: }\njobs:\n  a: ${JSON.stringify(job)}\n`;
  const steps = [{ run: "x", env: { T: "${{ secrets.T }}" } }];
  assert.deepEqual(problems("x", wf({ steps })), []);
  assert.match(problems("x", wf({ steps, environment: "release" })).join("\n"), /triggers on workflow_call/);
  // The caller is what answers for them.
  const caller = `${TRUSTED}on: pull_request\njobs: {a: {uses: ./x.yml, secrets: {T: "\${{ secrets.T }}"}}}\n`;
  assert.match(problems("x", caller).join("\n"), /reads a secret and triggers on pull_request/);
});

test("Release removes the keychain and the keys whatever happened, an import that stopped halfway included", () => {
  const { jobs } = parseWorkflow(readFileSync(join(workflowsDir, "release.yml"), "utf8"));
  const cleanup = jobs.get("sign").steps.at(-1);
  assert.equal(cleanup.if, "always()");
  const temp = mkdtempSync(join(tmpdir(), "release-cleanup-"));
  try {
    const left = ["cert.p12", "notary.p8", "release.keychain-db"].map((f) => join(temp, f));
    writeFileSync(join(temp, "security"), "#!/bin/sh\nexit 1\n", { mode: 0o755 });
    // As the runner runs it, with nothing from the import but the runner's own variables; then with nothing to remove.
    for (const files of [left, left.slice(0, 1), []]) {
      for (const f of files) writeFileSync(f, "x");
      const env = { PATH: `${temp}:${process.env.PATH}`, RUNNER_TEMP: temp };
      const { status, stderr } = spawnSync("bash", ["-e", "-c", cleanup.run], { env, encoding: "utf8" });
      assert.equal(status, 0, stderr);
      assert.deepEqual(left.filter((f) => existsSync(f)), []);
    }
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
});

test("a signing or tap secret is read only by a job that names the release environment, in any workflow", () => {
  const want = /job a may read a signing or tap secret without naming the release environment/;
  const wf = (job) => `${TRUSTED}on: {push: {branches: main}}\njobs:\n  a: ${JSON.stringify(job)}\n`;
  const names = [
    "MACOS_CERTIFICATE_P12",
    "MACOS_CERTIFICATE_PASSWORD",
    "NOTARY_API_KEY_P8",
    "NOTARY_API_KEY_ID",
    "NOTARY_API_ISSUER_ID",
    "HOMEBREW_TAP_TOKEN",
  ];
  const reads = [...names.map((n) => `secrets.${n}`), "secrets . homebrew_tap_token", "secrets['NOTARY_API_KEY_P8']", "toJSON(secrets)"];
  for (const expr of reads) {
    const steps = [{ run: "x", env: { S: `\${{ ${expr} }}` } }];
    assert.match(problems("x", wf({ steps })).join("\n"), want, expr);
    assert.match(problems("x", wf({ steps, environment: "github-pages" })).join("\n"), want, expr);
    assert.deepEqual(problems("x", wf({ steps, environment: "release" })), [], expr);
    assert.deepEqual(problems("x", wf({ steps, environment: { name: "release" } })), [], expr);
  }
  assert.match(problems("x", wf({ uses: "./x.yml", secrets: "inherit" })).join("\n"), want);
  assert.deepEqual(problems("x", wf({ env: { S: "${{ secrets.CLOUDFLARE_API_TOKEN }}" } })), []);
  const shared = `${TRUSTED}on: {push: {branches: main}}\nenv: {T: "\${{ secrets.HOMEBREW_TAP_TOKEN }}"}\njobs: {a: {runs-on: x}}\n`;
  assert.match(problems("x", shared).join("\n"), /reads a signing or tap secret outside a job/);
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
    const text = `${TRUSTED}on: {push: ${push}}\njobs: {a: {environment: release, steps: [{run: x, env: {T: "${secret}"}}]}}\n`;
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
