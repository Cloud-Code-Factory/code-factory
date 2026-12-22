// Pins the GitHub workflows' trust model (docs/agents/trust.md), so a later edit can't quietly open a
// workflow's secrets to a fork's pull request or a stranger's comment:
// - no workflow runs on pull_request_target or workflow_run (both run with secrets on a fork's code);
// - a workflow that reads a secret runs only on pushes to main, tags, workflow_dispatch, or a comment;
// - every job of a comment-triggered workflow requires a trusted author_association, read from the field its event
//   carries (the comment's, the review's, the issue's or the discussion's);
// - each workflow's header states its trust model on a `# Trust:` line.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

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

/** A top-level block's children: each two-space-indented key, with the lines below it. */
function block(text, name) {
  const lines = text.split("\n");
  const start = lines.findIndex((l) => l === `${name}:` || l.startsWith(`${name}: `));
  if (start < 0) return null;
  const inline = lines[start].slice(name.length + 1).trim();
  const children = new Map();
  if (inline) {
    // `on: push` or `on: [push, pull_request]`
    for (const k of inline.replace(/[[\]]/g, "").split(",")) children.set(k.trim(), "");
    return children;
  }
  let current = null;
  for (const line of lines.slice(start + 1)) {
    if (/^\S/.test(line)) break;
    const key = line.match(/^ {2}([A-Za-z0-9_-]+):(.*)$/);
    if (key) {
      current = key[1];
      children.set(current, key[2]);
    } else if (current && line.trim() !== "" && !line.trim().startsWith("#")) {
      children.set(current, children.get(current) + "\n" + line);
    }
  }
  return children;
}

/** A job's `if:`, its continuation lines joined. */
function jobIf(jobText) {
  const lines = jobText.split("\n");
  const i = lines.findIndex((l) => /^ {4}if:/.test(l));
  if (i < 0) return "";
  const out = [lines[i].replace(/^ {4}if:\s*/, "")];
  for (const l of lines.slice(i + 1)) {
    if (!/^ {6}/.test(l)) break;
    out.push(l.trim());
  }
  return out.join(" ");
}

// Any read of the secrets context inside an expression but GITHUB_TOKEN (secrets.X, toJSON(secrets), secrets['X'],
// secrets.*, format('{0}', secrets.X); names are case-insensitive), or a reusable workflow's `secrets: inherit`. The
// word inside an expression's string literal ('...', '' escaping a quote) or outside any expression reads nothing.
const readsSecret = (text) =>
  [...text.matchAll(/\$\{\{([\s\S]*?)\}\}/g)].some(([, expr]) =>
    /(?<![\w.-])secrets\b(?!\s*\.\s*GITHUB_TOKEN\b)/i.test(expr.replace(/'(?:[^']|'')*'/g, "''")),
  ) || /^[^#\n]*\bsecrets:\s*["']?inherit\b/m.test(text);

/** A trigger's list under key, as a flow list (`branches: [main]`), a block list (`- main` lines) or one value. */
function listUnder(rest, key) {
  const lines = rest.split("\n");
  const i = lines.findIndex((l) => new RegExp(`^\\s*${key}:`).test(l));
  if (i < 0) return null;
  const inline = lines[i].replace(new RegExp(`^\\s*${key}:`), "").replace(/\s#.*$/, "").trim();
  const unquote = (v) => v.trim().replace(/^["']|["']$/g, "");
  if (inline.startsWith("[")) return inline.replace(/[[\]]/g, "").split(",").map(unquote).filter(Boolean);
  if (inline) return [unquote(inline)];
  const indent = lines[i].match(/^\s*/)[0].length;
  const out = [];
  for (const l of lines.slice(i + 1)) {
    const item = l.match(/^(\s*)-\s*(.*?)\s*(#.*)?$/);
    if (!item || item[1].length < indent) break;
    out.push(unquote(item[2]));
  }
  return out;
}

/** The problems with one workflow's text, none when it keeps the trust model. */
export function problems(name, text) {
  const found = [];
  const on = block(text, "on") ?? block(text, '"on"') ?? block(text, "true");
  if (!on) return [`${name}: no on: block`];
  const head = text.slice(0, text.search(/^"?on"?:/m));
  if (!/^# Trust: /m.test(head)) found.push(`${name}: its header has no "# Trust:" line`);
  for (const event of on.keys()) {
    if (event === "pull_request_target" || event === "workflow_run") {
      found.push(`${name}: triggers on ${event}, which runs with secrets on a fork's code`);
    }
  }
  if (readsSecret(text)) {
    for (const [event, rest] of on) {
      if (event === "workflow_dispatch" || GATED_EVENTS.has(event)) continue;
      if (event === "push") {
        const branches = listUnder(rest, "branches");
        const onlyMain = branches?.length > 0 && branches.every((b) => b === "main");
        const tagsOnly = /tags:/.test(rest) && !/branches/.test(rest);
        if (onlyMain || tagsOnly) continue;
      }
      found.push(`${name}: reads a secret and triggers on ${event}`);
    }
  }
  const fields = new Set([...on.keys()].filter((e) => GATED_EVENTS.has(e)).map((e) => GATED_EVENTS.get(e)));
  if (fields.size > 0) {
    const jobs = block(text, "jobs") ?? new Map();
    for (const [job, jobText] of jobs) {
      for (const field of fields) {
        if (!jobIf(jobText).includes(gate(field))) {
          found.push(`${name}: job ${job} runs on a comment without requiring a trusted ${field}.author_association`);
        }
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
  const jobs = block(text, "jobs");
  assert.deepEqual([...jobs.keys()], ["review", "reply"]);
  for (const [job, jobText] of jobs) assert.ok(jobIf(jobText).includes(TRUSTED_AUTHOR), job);
});

test("Download stats runs only daily or by hand, with contents: write and nothing more", () => {
  const text = readFileSync(join(workflowsDir, "download-stats.yml"), "utf8");
  assert.deepEqual([...block(text, "on").keys()], ["schedule", "workflow_dispatch"]);
  assert.deepEqual([...block(text, "permissions").keys()], ["contents"]);
  assert.match(block(text, "permissions").get("contents"), /^ write\b/);
  assert.doesNotMatch(text, /^ {4}permissions:/m, "no job widens them");
  assert.ok(!readsSecret(text));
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
