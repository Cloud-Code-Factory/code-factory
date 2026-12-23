// Which commit a Claude review runs on: the workflow step that runs .claude/skills/pr-review-ci/requested-commit.mjs on
// the `@claude review` comment, before any file of the pull request is on the runner. The script is run as the workflow
// runs it, with a fake gh that knows one pull request, 9, with its head at HEAD.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { runWithFakeGh } from "../scripts/testdata/run-with-fake-gh.ts";

const repo = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const script = join(repo, ".claude", "skills", "pr-review-ci", "requested-commit.mjs");
const temp = mkdtempSync(join(tmpdir(), "requested-commit-"));
after(() => rmSync(temp, { recursive: true, force: true }));

const sha = (start) => start.padEnd(40, "0");
const HEAD = sha("abc1234f");
const EARLIER = sha("def5678a");
const TWIN = sha("def5678b"); // starts as EARLIER does
const BASE_COMMIT = sha("ba5e001");
const ELSEWHERE = sha("0ddba11"); // a commit of another pull request, or one force-pushed away
const MERGE_BASE = sha("5ba5e");

const API = "api repos/{owner}/{repo}";
const json = (value) => [{ stdout: JSON.stringify(value) }];
const NOT_FOUND = [{ stderr: "gh: Not Found (HTTP 404)\n", status: 1 }];
const pull = { head: HEAD, headRepo: 1, baseRepo: 1, base: "feat/base", baseSha: BASE_COMMIT, merged: false, commits: 3 };
const compare = (from, to) => `${API}/compare/${from}...${to}?per_page=1`;
const ahead = (ahead_by) => json({ status: "diverged", ahead_by, merge_base: MERGE_BASE });
const BASE = "refs%2Fheads%2Ffeat%2Fbase";

let files = 0;
/** Runs the script on a comment and returns its status, its outputs and what it printed. */
function request(comment, { pr = {}, replies = {} } = {}) {
  const output = join(temp, `output-${files++}`);
  writeFileSync(output, "");
  const r = runWithFakeGh(
    script,
    {
      [`${API}/pulls/9`]: json({ ...pull, ...pr }),
      [`${API}/pulls/9/commits?per_page=100`]: [{ stdout: `${[EARLIER, TWIN, HEAD].join("\n")}\n` }],
      // Whether a commit is in the head's history.
      [compare(HEAD, HEAD)]: json({ status: "identical", ahead_by: 0, merge_base: HEAD }),
      [compare(EARLIER, HEAD)]: json({ status: "ahead", ahead_by: 2, merge_base: EARLIER }),
      [compare(BASE_COMMIT, HEAD)]: json({ status: "ahead", ahead_by: 9, merge_base: BASE_COMMIT }),
      [compare(ELSEWHERE, HEAD)]: json({ status: "diverged", ahead_by: 3, merge_base: MERGE_BASE }),
      // Whether it is the base branch's.
      [compare(BASE, HEAD)]: ahead(3),
      [compare(BASE, EARLIER)]: ahead(1),
      [compare(BASE, BASE_COMMIT)]: json({ status: "behind", ahead_by: 0, merge_base: BASE_COMMIT }),
      ...replies,
    },
    { args: ["9"], env: { COMMENT: comment, GITHUB_OUTPUT: output } },
  );
  return { status: r.status, out: readFileSync(output, "utf8"), said: r.stdout, stderr: r.stderr, calls: r.calls };
}

function reviews(comment, commit, options) {
  const r = request(comment, options);
  assert.equal(r.status, 0, `${JSON.stringify(comment)}: ${r.said}${r.stderr}`);
  assert.equal(r.out, `commit=${commit}\nmerge_base=${MERGE_BASE}\n`, JSON.stringify(comment));
}
/** The job stops: a failed step, so nothing after it runs, no commit for it, and one notice that says why. */
function refuses(comment, why, options) {
  const r = request(comment, options);
  assert.equal(r.status, 1, `${JSON.stringify(comment)}: ${r.said}${r.stderr}`);
  assert.equal(r.out, "", JSON.stringify(comment));
  assert.match(r.said, /^::notice title=No Claude review::[^\n]+\n$/);
  assert.match(r.said, why);
  return r;
}

test("a named commit of the pull request's is the one reviewed, though the head has moved since", () => {
  for (const comment of [
    `@claude review ${EARLIER}`,
    `@claude review  ${EARLIER.toUpperCase()} please, look at the parser`,
    `@Claude Review \`${EARLIER}\`.`,
    `@claude review ${EARLIER}\r\nIt closes 0ddba11.`,
  ]) {
    reviews(comment, EARLIER);
  }
  reviews(`@claude review ${EARLIER}`, EARLIER, { pr: { headRepo: 2 } });
  reviews(`@claude review ${EARLIER}`, EARLIER, { pr: { headRepo: null } });
});

test("a short commit is looked up among the pull request's own, and only one match will do", () => {
  reviews("@claude review def5678a", EARLIER);
  refuses("@claude review def5678", /more than one/);
  refuses("@claude review 0ddba11", /isn't one of this pull request's commits/);
  refuses("@claude review abc12", /too short/);
  // GitHub lists only a pull request's first 250 commits.
  refuses("@claude review def5678a", /full 40-character/, { pr: { commits: 251 } });
  reviews(`@claude review ${EARLIER}`, EARLIER, { pr: { commits: 251 } });
});

test("a commit that isn't the pull request's is refused", () => {
  const why = /isn't one of this pull request's commits/;
  refuses(`@claude review ${ELSEWHERE}`, why);
  refuses(`@claude review ${BASE_COMMIT}`, why);
  const unknown = sha("123");
  refuses(`@claude review ${unknown}`, why, { replies: { [compare(unknown, HEAD)]: NOT_FOUND } });
});

test("a typo in a commit is refused, never reviewed at the head", () => {
  for (const word of [`${EARLIER}0`, EARLIER.replace("e", "o"), "def5678g", "abc1234..def5678a", `x-${EARLIER}`]) {
    refuses(`@claude review ${word}`, /commit/);
  }
});

test("a commit named anywhere but right after the request is refused, not passed over", () => {
  for (const words of [`at ${EARLIER}`, "commit def5678a please", `https://github.com/o/r/commit/${EARLIER}`]) {
    refuses(`@claude review ${words}`, /right after/);
  }
});

test("a request with no commit reviews the head of a pull request from the repo itself, whatever else it says", () => {
  for (const words of ["", " ", " please look at X", " again: added a decade facade", " v1.2.3", " #64", " #1234 again", " 2026 dates", " the 2nd fix"]) {
    reviews(`@claude review${words}`, HEAD);
  }
});

test("a request with no commit is refused for a pull request from another repository, a deleted one included", () => {
  for (const headRepo of [2, null]) {
    const { calls } = refuses("@claude review", /another repository.*name the commit/i, { pr: { headRepo } });
    assert.equal(calls.length, 1);
  }
});

test("a merged pull request is compared with its base as it was", () => {
  reviews("@claude review", HEAD, {
    pr: { merged: true },
    replies: { [compare(BASE, HEAD)]: json({ status: "behind", ahead_by: 0, merge_base: HEAD }), [compare(BASE_COMMIT, HEAD)]: ahead(3) },
  });
});

test("when GitHub can't be read, nothing is reviewed and the notice says so on one line", () => {
  const down = [{ stderr: "gh: HTTP 502\n::error::100%\n", status: 1 }];
  const { said } = refuses("@claude review", /couldn't be checked.*HTTP 502/, { replies: { [`${API}/pulls/9`]: down } });
  assert.match(said, /100%25\n$/);
  refuses(`@claude review ${EARLIER}`, /couldn't be checked/, { replies: { [compare(EARLIER, HEAD)]: down } });
  refuses("@claude review", /couldn't be checked/, { pr: { head: "main" } });
});

test("it only reads", () => {
  for (const call of request("@claude review def5678a").calls) {
    assert.equal(call[0], "api");
    assert.ok(!call.some((arg) => /^(-X|--method|-f|-F|--field|--raw-field|--input)/.test(arg)), call.join(" "));
  }
});
