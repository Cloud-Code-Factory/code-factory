// The merge gate, read once, right before /code-factory:merge merges: is this pull request ready,
// what is left to fix, and what is still on its way.
//
//   sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh merge-gate.ts <pr number>
//
//   gate: pass | fix | wait | merged | closed
//   head: <the head commit it checked>     (pass it to merge-pr.ts)
//   fix: <what> …                          (one per thing to fix or answer, after `gate: fix`)
//   wait: <what> …                         (one per thing still on its way)
//   stale: yes, <k> commits after it <url> (a stale Claude review: report it, it doesn't block)
//   missing: claude-review <url> (failed | skipped | not-started)
//                                          (a Claude review that can't come: report it, it doesn't block)
//   untrusted: <k> unresolved review threads left
//                                          (untrusted authors' threads, never their text: report it, it doesn't block)
//
// It judges only the checked-out branch's own pull request, in the repo itself. Any other (a fork's,
// another branch's, or any at all with no branch checked out) it refuses before reading anything
// else, with the reason on stderr and no gate lines (own-pull-request.ts).
//
// The gate, the same under Ask and Auto: every check that ran on the head is green, no review
// thread a trusted author (docs/agents/trust.md) or the Claude review opened is unresolved, no review requests changes, and
// where the repo describes a Claude review (docs/agents/claude-review.md) a `changes-needed` summary
// is fixed (it reads as stale) or answered (a trusted author's comment after it). With no summary, it waits while the
// review is on its way (never requested yet, just requested, or its run queued or running) and goes
// ahead without it when it can't come: a review run finished with no summary (a missing secret, an
// expired token, plan limits, a request whose commit isn't the pull request's), the repo's workflow
// skipped the pull request (the request's own run skipped its Review job, though the pull request was no
// draft when it was posted; when it was one, the gate waits), or the `@claude review` comment started no run. Only a trusted
// author's `@claude review`, with or without a commit, counts as a request. It never waits and
// never posts: wait-for-checks.ts and claude-review.ts do the waiting.
//
// A repo can add to the gate with a repo gate check: an executable committed at
// `.code-factory/merge-gate` (ADR 0014). It can block a merge, never allow one. Its contract:
//
//   - The gate runs the version on GitHub's current default branch, from a temporary copy, never the
//     pull request's or the checkout's. So it is one self-contained file that starts with a `#!` line,
//     and a change to it takes effect only once merged. Files it reads from the checkout are the pull
//     request's, not the default branch's.
//   - It is run as `merge-gate <pr number> <head sha>`, from the top of the repo's checkout, with the
//     session's environment (so `gh` works) and no stdin. It doesn't run for a merged or closed pull
//     request.
//   - It exits 0 within 2 minutes, having printed nothing (nothing to add) or any number of
//     `fix: <text>` and `wait: <text>` lines. The gate adds them after its own as
//     `fix: repo-gate-check <text>` and `wait: repo-gate-check <text>`, and decides over all of them.
//   - Anything else is a failure, and the gate exits 3 with the reason on stderr rather than pass: the
//     file can't be read (other than not existing), can't start, exits non-zero, runs past 2 minutes
//     or prints any other non-blank line.
//
// Exits 0 on pass (and on merged: nothing to do), 1 on fix, 4 on wait, 6 when the pull request is
// closed, 5 when it isn't this branch's pull request, 3 when the gate couldn't be decided (GitHub couldn't be read, or the repo gate check
// failed), 64 on a bad argument.
// REPO_GATE_CHECK_TIMEOUT_MS shortens the repo gate check's 2 minutes, for tests; it can't lengthen them.
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { COMMENT_JQ, commitsAfter, currentSummary, latestSummary, REVIEWERS, type Comment, type Commit } from "./claude-review.ts";
import { isTrusted } from "./issue-context.ts";
import { NOT_OWN_EXIT, notOwn, OWN_FIELDS, type PullRequestHead } from "./own-pull-request.ts";
import {
  COMMENT_RUN_WITHIN_MS,
  draftChanges,
  latestRequest,
  LOOKBACK_MS,
  reviewRuns,
  skippedOwnRun,
  startedByUntrusted,
  underway,
  wasDraftAt,
  type ReviewRun,
} from "./request-claude-review.ts";

export interface Check {
  name: string;
  bucket: string;
  link: string;
}
export interface Thread {
  id: string;
  isResolved: boolean;
  path: string;
  line: number | null;
  comments: { nodes: { author: { login: string } | null; authorAssociation: string; body: string }[] };
}
export interface PullRequest extends PullRequestHead {
  state: string;
  isDraft: boolean;
  mergeable: string;
  headRefOid: string;
  reviewDecision: string | null;
  url: string;
  commits: Commit[];
}

/** Everything the gate reads about one pull request, at one head. */
export interface GateInput {
  pr: PullRequest;
  checks: Check[];
  threads: Thread[];
  /** Conversation comments, for the Claude review summary and answers to it. */
  comments: Comment[];
  /** Whether the repo describes a Claude review, so the gate waits for one that is on its way. */
  claudeReview: boolean;
  /** Where the Claude review stands while no summary has posted; undefined once one has, or in a repo without the review. */
  missing: MissingReview | undefined;
  /** What the repo gate check asks for; empty without one. */
  repoGateCheck: RepoGateLine[];
}

/** One `fix: <text>` or `wait: <text>` line a repo gate check printed. */
export interface RepoGateLine {
  kind: "fix" | "wait";
  text: string;
}

/**
 * How long an `@claude review` with no run is taken as one GitHub is still starting.
 * request-claude-review.ts watches a minute for the run; this leaves room past it.
 */
export const NOT_STARTED_AFTER_MS = 5 * 60_000;

/** Where a Claude review with no summary stands: on its way, or one that can't come. */
export type MissingReview = { state: "waiting" } | { state: "failed" | "skipped" | "not-started"; url: string };

/** Works that out. `wasDraft` says whether the pull request was a draft at a time, and is asked only when it matters. */
export function missingReview(
  comments: Comment[],
  runs: ReviewRun[],
  now: number,
  wasDraft: (at: string) => boolean,
): MissingReview {
  if (underway(runs, comments, now) !== undefined) return { state: "waiting" };
  const asked = latestRequest(comments);
  // Only a run that started at or after the latest request answers it: an older failed run (one
  // before a re-request, or an earlier pull request's on the same branch) says nothing about it.
  const failed = runs.find(
    (run) =>
      run.review === "done" &&
      (asked === undefined || Date.parse(run.createdAt) >= Date.parse(asked.createdAt)),
  );
  if (failed !== undefined) return { state: "failed", url: failed.url };
  // Never requested: the skill requests it first.
  if (asked === undefined) return { state: "waiting" };
  // A request posted on a draft is skipped for that, and a review could still come, so it stays a wait
  // (the merge skill calls a wait that never moves stuck). Skipped on a ready pull request, the workflow
  // doesn't review this one, and none is coming.
  const skipped = skippedOwnRun(asked, comments, runs, now);
  if (skipped !== undefined) {
    return wasDraft(asked.createdAt) ? { state: "waiting" } : { state: "skipped", url: skipped.url };
  }
  // A request whose own run was cancelled did start one, so it isn't `not-started`, and a review could
  // still come. Its own is the first at or after it, within a minute of it.
  const askedAt = Date.parse(asked.createdAt);
  const strangers = startedByUntrusted(runs, comments);
  const own = runs
    .filter((run) => Date.parse(run.createdAt) >= askedAt && !strangers.has(run))
    .sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt))[0];
  if (own?.review === "cancelled" && Date.parse(own.createdAt) - askedAt <= COMMENT_RUN_WITHIN_MS) {
    return { state: "waiting" };
  }
  if (askedAt < now - NOT_STARTED_AFTER_MS) return { state: "not-started", url: asked.url };
  // Requested a moment ago.
  return { state: "waiting" };
}

/** The Claude review's logins as GraphQL gives them: without REST's `[bot]`. */
const THREAD_REVIEWERS = REVIEWERS.map((login) => login.replace(/\[bot\]$/, ""));

/**
 * Whether a thread is work for the session: its first comment is a trusted author's or, in a repo that has one, the Claude
 * review's. Elsewhere those logins are some other workflow's or app's, which may be passing on anyone's text.
 */
function isWork(thread: Thread, claudeReview: boolean): boolean {
  const first = thread.comments.nodes[0];
  if (first === undefined) return false;
  return isTrusted(first.authorAssociation) || (claudeReview && THREAD_REVIEWERS.includes(first.author?.login ?? ""));
}

export interface GateResult {
  gate: "pass" | "fix" | "wait" | "merged" | "closed";
  lines: string[];
}

export function decide(input: GateInput): GateResult {
  const { pr } = input;
  if (pr.state === "MERGED") return { gate: "merged", lines: [`url: ${pr.url}`] };
  if (pr.state === "CLOSED") return { gate: "closed", lines: [`url: ${pr.url}`] };
  const fix: string[] = [];
  const wait: string[] = [];
  const notes: string[] = [];

  if (pr.isDraft) fix.push("draft the pull request is a draft: gh pr ready <n>");
  if (pr.mergeable === "CONFLICTING") fix.push("conflict it conflicts with its base: merge the base in and push");
  if (pr.mergeable === "UNKNOWN") wait.push("mergeable GitHub hasn't worked out whether it merges");

  for (const check of input.checks) {
    if (check.bucket === "fail" || check.bucket === "cancel") fix.push(`check ${check.name} ${check.link}`);
    if (check.bucket === "pending") wait.push(`check ${check.name} ${check.link}`);
  }

  const unresolved = input.threads.filter((thread) => !thread.isResolved);
  for (const thread of unresolved.filter((thread) => isWork(thread, input.claudeReview))) {
    const first = thread.comments.nodes[0];
    const login = first?.author?.login ?? "ghost";
    const where = thread.line === null ? thread.path : `${thread.path}:${thread.line}`;
    const said = (first?.body ?? "").split("\n")[0].slice(0, 120);
    fix.push(`thread ${thread.id} ${where} @${login}: ${said}`);
  }
  // Anyone can open a thread on a public repo: an untrusted author's is counted, never quoted, and never blocks.
  const untrusted = unresolved.filter((thread) => !isWork(thread, input.claudeReview)).length;
  if (untrusted > 0) notes.push(`untrusted: ${untrusted} unresolved review thread${untrusted === 1 ? "" : "s"} left`);
  if (pr.reviewDecision === "CHANGES_REQUESTED") {
    fix.push("changes-requested a review requests changes: fix or answer it, then re-request that review");
  }

  if (input.claudeReview) {
    const found = currentSummary(input.comments, pr.commits);
    if (found === undefined) {
      const { missing } = input;
      if (missing === undefined || missing.state === "waiting") {
        wait.push("claude-review no summary has posted: see request-claude-review.ts and claude-review.ts");
      } else {
        // It can't come: merge without it, and say so. A re-run is a person's call, never ours.
        notes.push(`missing: claude-review ${missing.url} (${missing.state})`);
      }
    } else {
      const after = commitsAfter(found, pr.commits);
      if (after.length > 0) {
        // Commits came after it: its items were fixed by them or are answered; a fresh review is a
        // person's call, so a stale one never blocks.
        notes.push(`stale: yes, ${after.length} commit${after.length === 1 ? "" : "s"} after it ${found.url}`);
      } else if (found.verdict === "changes-needed") {
        const answered = input.comments.some(
          (c) => !REVIEWERS.includes(c.author) && isTrusted(c.association) && Date.parse(c.createdAt) > Date.parse(found.createdAt),
        );
        if (!answered) fix.push(`claude-review ${found.url}`);
      }
    }
  }

  for (const line of input.repoGateCheck) {
    (line.kind === "fix" ? fix : wait).push(`repo-gate-check ${line.text}`);
  }

  const gate = fix.length ? "fix" : wait.length ? "wait" : "pass";
  return {
    gate,
    lines: [`head: ${pr.headRefOid}`, ...fix.map((l) => `fix: ${l}`), ...wait.map((l) => `wait: ${l}`), ...notes],
  };
}

const EXIT = { pass: 0, merged: 0, fix: 1, wait: 4, closed: 6 } as const;

/** Something the gate needs couldn't be read, so it can't be decided: exit 3. */
class ReadError extends Error {}

/** It isn't the checked-out branch's own pull request, so the gate doesn't judge it: exit 5. */
class NotOwnError extends Error {}

function gh(args: string[]): string {
  const result = spawnSync("gh", args, { encoding: "utf8", maxBuffer: 256 * 1024 * 1024 });
  if (result.status !== 0) throw new ReadError(`gh ${args.slice(0, 2).join(" ")}: ${result.stderr.trim()}`);
  return result.stdout;
}
function json<T>(text: string, what: string): T {
  try {
    return JSON.parse(text) as T;
  } catch {
    throw new ReadError(`${what}: not JSON`);
  }
}
function jsonLines<T>(text: string, what: string): T[] {
  return text
    .split("\n")
    .filter((line) => line.trim() !== "")
    .map((line) => json<T>(line, what));
}

/** The top of the checkout the gate runs in, or undefined outside one. */
function checkoutTop(): string | undefined {
  const top = spawnSync("git", ["rev-parse", "--show-toplevel"], { encoding: "utf8" });
  return top.status === 0 ? top.stdout.trim() : undefined;
}

function describesReview(top: string | undefined): boolean {
  return top !== undefined && existsSync(join(top, "docs/agents/claude-review.md"));
}

const REPO_GATE_CHECK = ".code-factory/merge-gate";
const REPO_GATE_CHECK_MAX_MS = 2 * 60_000;

function repoGateCheckTimeout(): number {
  const asked = Number(process.env.REPO_GATE_CHECK_TIMEOUT_MS);
  return asked >= 1 ? Math.min(Math.floor(asked), REPO_GATE_CHECK_MAX_MS) : REPO_GATE_CHECK_MAX_MS;
}

/** The repo gate check on GitHub's default branch, or undefined when the repo has none. */
function readRepoGateCheck(): Buffer | undefined {
  // No `ref`, so GitHub answers from whatever the default branch is now. Kept as bytes, not text.
  const result = spawnSync(
    "gh",
    ["api", `repos/{owner}/{repo}/contents/${REPO_GATE_CHECK}`, "-H", "Accept: application/vnd.github.raw+json"],
    { maxBuffer: 256 * 1024 * 1024 },
  );
  if (result.status === 0) return result.stdout;
  const said = String(result.stderr ?? "").trim();
  // The pull request was just read from the same repo, so a 404 is the file's, not the repo's.
  if (/\(HTTP 404\)/.test(said)) return undefined;
  throw new ReadError(`repo gate check couldn't be read: ${said || result.error?.message}`);
}

/** Runs the repo gate check, if the repo has one, and returns its lines. Any failure is a ReadError. */
function runRepoGateCheck(pr: string, head: string, cwd: string): RepoGateLine[] {
  const script = readRepoGateCheck();
  if (script === undefined) return [];
  // Checked here, as the system may run a file without one through sh.
  if (script.subarray(0, 2).toString() !== "#!") {
    throw new ReadError(`repo gate check couldn't start: ${REPO_GATE_CHECK} has no #! line`);
  }
  const timeout = repoGateCheckTimeout();
  let result;
  let dir: string | undefined;
  try {
    dir = mkdtempSync(join(tmpdir(), "repo-gate-check-"));
    const file = join(dir, "merge-gate");
    writeFileSync(file, script, { mode: 0o700 });
    result = spawnSync(file, [pr, head], {
      cwd,
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
      timeout,
      killSignal: "SIGKILL", // one it can't ignore
    });
  } catch (error) {
    throw new ReadError(`repo gate check couldn't start: ${(error as Error).message}`);
  } finally {
    if (dir !== undefined) rmSync(dir, { recursive: true, force: true });
  }
  if (result.error !== undefined) {
    const code = (result.error as NodeJS.ErrnoException).code;
    if (code === "ETIMEDOUT") throw new ReadError(`repo gate check ran past ${timeout / 1000} seconds`);
    if (code === "ENOBUFS") throw new ReadError("repo gate check printed too much");
    throw new ReadError(`repo gate check couldn't start: ${result.error.message}`);
  }
  if (result.status !== 0) {
    const how = result.status === null ? `was ended by ${result.signal}` : `exited ${result.status}`;
    const said = result.stderr.trim();
    throw new ReadError(`repo gate check ${how}${said && `: ${said}`}`);
  }
  return result.stdout
    .split("\n")
    .map((line) => line.trimEnd())
    .filter((line) => line !== "")
    .map((line) => {
      const match = /^(fix|wait): +(\S.*)$/.exec(line);
      if (match === null) {
        throw new ReadError(`repo gate check printed a line that is neither fix: nor wait: ${line.slice(0, 200)}`);
      }
      return { kind: match[1] as RepoGateLine["kind"], text: match[2] };
    });
}

function view(pr: string): PullRequest {
  return json<PullRequest>(
    gh(["pr", "view", pr, "--json", `state,isDraft,mergeable,headRefOid,reviewDecision,url,commits,${OWN_FIELDS}`]),
    "pr view",
  );
}

interface ThreadPage {
  nodes: Thread[];
  pageInfo: { hasNextPage: boolean; endCursor: string | null };
}

/** Every review thread, all pages of them, so untrusted authors' threads can't push a trusted one out of sight. */
function reviewThreads(pr: string): Thread[] {
  const threads: Thread[] = [];
  let after: string | null = null;
  do {
    const page: ThreadPage = json<{ data: { repository: { pullRequest: { reviewThreads: ThreadPage } } } }>(
      gh([
        "api",
        "graphql",
        "-F",
        `n=${pr}`,
        "-F",
        "owner={owner}",
        "-F",
        "repo={repo}",
        ...(after === null ? [] : ["-f", `after=${after}`]),
        "-f",
        "query=query($owner: String!, $repo: String!, $n: Int!, $after: String) { repository(owner: $owner, name: $repo) { pullRequest(number: $n) { reviewThreads(first: 100, after: $after) { pageInfo { hasNextPage endCursor } nodes { id isResolved path line comments(first: 1) { nodes { author { login } authorAssociation body } } } } } } }",
      ]),
      "review threads",
    ).data.repository.pullRequest.reviewThreads;
    threads.push(...page.nodes);
    after = page.pageInfo.hasNextPage ? page.pageInfo.endCursor : null;
  } while (after !== null);
  return threads;
}

/** Reads the pull request at one head: the head first and last, so a push in between is seen. */
export function read(pr: string): GateInput | "moved" {
  const first = view(pr);
  const refusal = notOwn(pr, first);
  if (refusal !== undefined) throw new NotOwnError(refusal);
  const head = first.headRefOid;
  const top = checkoutTop();
  // Before the other reads: it may take 2 minutes, and a thread, comment or failed check that comes meanwhile must
  // still be seen.
  const repoGateCheck = first.state === "OPEN" ? runRepoGateCheck(pr, head, top ?? process.cwd()) : [];
  const checksOut = spawnSync("gh", ["pr", "checks", pr, "--json", "name,bucket,link"], { encoding: "utf8" });
  // gh exits 8 while checks are pending and 1 when one failed, printing the list either way.
  const checks =
    checksOut.stdout.trim() === "" && /no checks reported/i.test(checksOut.stderr ?? "")
      ? []
      : json<Check[]>(checksOut.stdout, "pr checks");
  const threads = reviewThreads(pr);
  // The review runs before the comments: a run that ends between the two reads has posted its
  // summary by then, so it is never taken for one that finished without one.
  const claudeReview = describesReview(top);
  const now = Date.now();
  const readRuns = claudeReview ? reviewRuns(pr, first.headRefName, now - LOOKBACK_MS) : [];
  const comments = jsonLines<Comment>(
    gh([
      "api",
      `repos/{owner}/{repo}/issues/${pr}/comments`,
      "--paginate",
      "--jq",
      COMMENT_JQ,
    ]),
    "comments",
  );
  // The runs matter only while no summary has posted: one that has stands without them.
  let missing: MissingReview | undefined;
  if (claudeReview && latestSummary(comments) === undefined) {
    if (readRuns === null) throw new ReadError("claude review runs: couldn't be read");
    missing = missingReview(comments, readRuns, now, (at) => {
      const changes = draftChanges(pr);
      if (changes === null) throw new ReadError("the pull request's draft history: couldn't be read");
      return wasDraftAt(changes, first.isDraft, at);
    });
  }
  const last = view(pr);
  if (last.headRefOid !== head) return "moved";
  return { pr: last, checks, threads, comments, claudeReview, missing, repoGateCheck };
}

if (import.meta.main) {
  const pr = process.argv[2];
  if (!pr || !/^\d+$/.test(pr)) {
    process.stderr.write("usage: sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh merge-gate.ts <pr number>\n");
    process.exit(64);
  }
  try {
    const input = read(pr);
    if (input === "moved") {
      console.log("gate: wait");
      console.log("wait: push the head moved while the gate read it; run this again");
      process.exit(EXIT.wait);
    }
    const result = decide(input);
    console.log(`gate: ${result.gate}`);
    for (const line of result.lines) console.log(line);
    process.exit(EXIT[result.gate]);
  } catch (error) {
    if (!(error instanceof ReadError || error instanceof NotOwnError)) throw error;
    process.stderr.write(`merge-gate: ${error.message}\n`);
    process.exit(error instanceof NotOwnError ? NOT_OWN_EXIT : 3);
  }
}
