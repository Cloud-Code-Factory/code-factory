// Asks for the CI Claude review by commenting `@claude review <commit>` on a ready pull request, and checks
// GitHub actually started a run for it:
//
//   sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh request-claude-review.ts <pr number>
//
//   review: requested | exists | already-requested | running | failed | skipped | draft | not-started | not-configured
//   url: <the summary comment, the run, or the earlier request>  (all but draft, not-started, not-configured)
//
// The commit is the pull request's head as GitHub has it, so the review runs on that one whatever is pushed later. Right
// after a push GitHub can still give the head before it: when this checkout pushed another, it looks again a few times,
// then names GitHub's anyway and says so on stderr. A workflow that knows no commits takes it as a bare `@claude review`.
//
// code-factory's copy (from an internal repo at ef6e7ce, see SOURCE.md) asks at most once per pull
// request: `not-configured` when the checkout has no docs/agents/claude-review.md (nothing is read or
// posted); `already-requested` when a trusted author's `@claude review` comment is already on it
// (docs/agents/trust.md: anyone else's starts no review, so it is as if it weren't there); and it never posts a second comment when the first starts no run (`not-started`). It also
// counts runs the pull request's own events started (a workflow on `ready_for_review`).
//
// `exists`: a summary is already posted (stale or not, whether to re-run is claude-review.ts's
// report and the user's call), so nothing is posted. `running`: a review run is already under way.
// `failed`: an earlier review run for this pull request (in the last week) finished without a
// summary; a re-run spends the token owner's plan, so nothing is posted: tell the user.
// `skipped`: the request's own run skipped its Review job though the pull request was no draft when it
// was posted, so the repo's workflow doesn't review this pull request (Dependabot's, say). Run again, this
// says so again. None of `failed`, `skipped` and `not-started` stops a merge: the merge gate goes ahead
// without a review that can't come and reports it missing (merge-gate.ts).
// `draft`: the review skips drafts; mark it ready first. `not-started`: the comment started no run;
// tell the user. Exits 0 on any of these, 2 on a bad argument, 3 when GitHub couldn't be read or
// written. The review used to start on `ready_for_review`, which GitHub sometimes never delivered
// (docs/agents/claude-review.md); a comment, checked, is the one way in.
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { join } from "node:path";

import { COMMENT_JQ, latestSummary, type Comment } from "./claude-review.ts";
import { isTrusted } from "./issue-context.ts";

/** The comment the workflow's Review job answers, alone or followed by a space and the commit to review. */
export const REQUEST = "@claude review";
/** The workflow's `run-name` for a pull request's runs, the one way a comment's run names it. */
export const runName = (pr: string): string => `Claude review #${pr}`;

/** A Claude review run for this pull request, by the state of its Review job. */
export interface ReviewRun {
  createdAt: string;
  url: string;
  /**
   * active: queued or running; done: finished, with or without a summary; cancelled: stopped
   * before it finished (replaced by a later run, or by a person); skipped: its `if` said no;
   * unknown: no jobs yet.
   */
  review: "active" | "done" | "cancelled" | "skipped" | "unknown";
  /** What started it: `issue_comment`, or `pull_request` for the pull request's own events. */
  event?: string;
}

/** One change of a pull request between draft and ready, named as REST's timeline does (a webhook's is `converted_to_draft`). */
export interface DraftChange {
  event: "ready_for_review" | "convert_to_draft";
  createdAt: string;
}

/** What requesting the review reaches outside itself, so a test can stand in for each. */
export interface RequestDeps {
  /** Whether the repo describes a Claude review (its docs/agents/claude-review.md). */
  configured: () => boolean;
  /** The pull request, or null when it couldn't be read. */
  pr: () => { isDraft: boolean; head: string } | null;
  /** The commit this checkout last pushed to (or fetched from) the pull request's branch, if it knows one. */
  pushed: () => string | undefined;
  /** Its conversation comments, or null when they couldn't be read. */
  comments: () => Comment[] | null;
  /** Its Claude review runs created at or after `sinceMs`, or null when they couldn't be read. */
  runs: (sinceMs: number) => ReviewRun[] | null;
  /** When it was marked ready or made a draft again, or null when that couldn't be read. */
  draftChanges: () => DraftChange[] | null;
  /** Posts a comment on the pull request; false when it couldn't. */
  post: (body: string) => boolean;
  now: () => number;
  sleep: (ms: number) => void;
  /** The contract lines the skills read (stdout). */
  log: (line: string) => void;
  /** Diagnostics, kept off the contract (stderr). */
  warn: (line: string) => void;
}

/**
 * How long to watch for the run a comment starts (a minute), and how many comments to post:
 * one, since code-factory requests the review at most once per pull request.
 */
export const watch = { intervalMs: 10_000, attempts: 6, posts: 1 };
/** How long GitHub gets to show a push as the pull request's head: 15 seconds. */
export const headWait = { intervalMs: 5_000, attempts: 3 };
/** A run older than this isn't taken as one still going (a stuck one times out at 25 minutes). */
export const RUNNING_WINDOW_MS = 30 * 60_000;
/**
 * How far back a finished review run counts as this pull request's earlier, failed review. The
 * repo makes about 125 comment runs a day, so a week stays inside one `gh run list` of 1000.
 */
export const LOOKBACK_MS = 7 * 24 * 60 * 60_000;
/**
 * Slack for the clocks of this machine and GitHub when matching a run to a comment. Generous: a
 * run missed through skew means a second, paid post, while an earlier run inside the slack was
 * already ruled out (a recent one counts as `running` before anything is posted).
 */
const CLOCK_SLACK_MS = 30_000;

/** A comment that asks for the review, as the workflow's Review job reads one: only a trusted author's counts. */
export const isRequest = (comment: Comment): boolean => {
  // Not trimmed: the workflow compares the body as it is, so one with a line break after it starts no review.
  const text = comment.body;
  return isTrusted(comment.association) && (text === REQUEST || text.startsWith(`${REQUEST} `));
};

/**
 * How soon after a comment its own run is taken to start. A comment's run is created within
 * seconds; kept short, so another comment's run is seldom taken for it.
 */
export const COMMENT_RUN_WITHIN_MS = 60_000;

/**
 * How long an `@claude review` with no run is taken as one GitHub is still starting.
 * `watch` looks a minute for the run; this leaves room past it.
 */
export const NOT_STARTED_AFTER_MS = 5 * 60_000;

/** Whether a comment starts a run: GitHub starts none for one a workflow posted with its own token. */
const startsRun = (comment: Comment): boolean => comment.author !== "github-actions[bot]";

/**
 * The comment each run looks to have been started by. Every other comment starts one run, which doesn't name
 * it, so each run, in order, is paired with the last comment just before it that no earlier run took:
 * with another comment right after a request, one of the two runs stays the request's.
 */
function starters(runs: ReviewRun[], comments: Comment[]): Map<ReviewRun, Comment> {
  const paired = new Map<ReviewRun, Comment>();
  const taken = new Set<Comment>();
  const byTime = (a: { createdAt: string }, b: { createdAt: string }) => Date.parse(a.createdAt) - Date.parse(b.createdAt);
  // The pull request's own events start runs too, with no comment.
  for (const run of runs.filter((r) => r.event !== "pull_request").sort(byTime)) {
    const starter = comments
      .filter((comment) => {
        const age = Date.parse(run.createdAt) - Date.parse(comment.createdAt);
        return startsRun(comment) && !taken.has(comment) && age >= 0 && age <= COMMENT_RUN_WITHIN_MS;
      })
      // Of two in the same second, a trusted author's.
      .sort((a, b) => byTime(a, b) || Number(isTrusted(a.association)) - Number(isTrusted(b.association)))
      .at(-1);
    if (starter === undefined) continue;
    taken.add(starter);
    paired.set(run, starter);
  }
  return paired;
}

/**
 * The runs untrusted authors' comments look to have started: the Review job skips theirs, so no review
 * comes of them.
 */
export function startedByUntrusted(runs: ReviewRun[], comments: Comment[]): Set<ReviewRun> {
  const theirs = [...starters(runs, comments)].filter(([, comment]) => !isTrusted(comment.association));
  return new Set(theirs.map(([run]) => run));
}

/**
 * A review run queued or running. One whose jobs aren't listed yet counts while it's recent, unless an
 * untrusted author's comment started it: its Review job will skip.
 */
export function underway(runs: ReviewRun[], comments: Comment[], now: number): ReviewRun | undefined {
  const strangers = startedByUntrusted(runs, comments);
  return runs.find(
    (run) =>
      run.review === "active" ||
      (run.review === "unknown" && Date.parse(run.createdAt) >= now - RUNNING_WINDOW_MS && !strangers.has(run)),
  );
}

/** The latest request by a trusted author: a person may ask again, and that ask is what counts. */
export function latestRequest(comments: Comment[]): Comment | undefined {
  return comments.filter(isRequest).sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt))[0];
}

/**
 * Whether a Review job was cancelled in the minute after the request. Only a request's run gets that far, so
 * it is the request's, whichever comment `starters()` paired it with.
 */
export function wasCancelled(asked: Comment, runs: ReviewRun[]): boolean {
  return runs.some((run) => {
    const age = Date.parse(run.createdAt) - Date.parse(asked.createdAt);
    return run.review === "cancelled" && age >= 0 && age <= COMMENT_RUN_WITHIN_MS;
  });
}

/**
 * The request's own run, when it skipped the Review job. Any other comment's run skips that job too, and
 * must not be taken for the request's. So there is none while another run may be the request's: one that
 * got further than a skip (only a request's does), or one with no jobs listed yet. Nor is there when an
 * earlier comment has no run of its own, as the skipped one could be that comment's.
 */
export function skippedOwnRun(asked: Comment, comments: Comment[], runs: ReviewRun[]): ReviewRun | undefined {
  const askedAt = Date.parse(asked.createdAt);
  const maybeOwn = runs.some((run) => {
    const age = Date.parse(run.createdAt) - askedAt;
    return age >= 0 && (run.review === "done" || (run.review === "unknown" && age <= NOT_STARTED_AFTER_MS));
  });
  if (maybeOwn || wasCancelled(asked, runs)) return undefined;
  const paired = starters(runs, comments);
  const own = runs.find((run) => paired.get(run) === asked);
  if (own?.review !== "skipped") return undefined;
  const withRun = new Set(paired.values());
  const unsettled = comments.some((comment) => {
    const age = Date.parse(own.createdAt) - Date.parse(comment.createdAt);
    return startsRun(comment) && !withRun.has(comment) && age >= 0 && age <= COMMENT_RUN_WITHIN_MS;
  });
  return unsettled ? undefined : own;
}

/**
 * How far back to read the runs: a week, or from just before the latest request when that is older, so its
 * own run is still found.
 */
export function runsSince(comments: Comment[], now: number): number {
  const asked = latestRequest(comments);
  const week = now - LOOKBACK_MS;
  return asked === undefined ? week : Math.min(week, Date.parse(asked.createdAt) - COMMENT_RUN_WITHIN_MS);
}

/**
 * Whether the pull request was a draft at a time, from its changes and whether it is one now. A change
 * in the very same second leaves open which came first: taken as a draft, whose review can still come.
 */
export function wasDraftAt(changes: DraftChange[], isDraft: boolean, at: string): boolean {
  const when = Date.parse(at);
  const byTime = [...changes].sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
  if (byTime.some((change) => Date.parse(change.createdAt) === when)) return true;
  const before = byTime.filter((change) => Date.parse(change.createdAt) < when).at(-1);
  if (before !== undefined) return before.event === "convert_to_draft";
  const after = byTime[0];
  return after === undefined ? isDraft : after.event === "ready_for_review";
}

/** Reports a request the workflow skipped on a pull request that was no draft. */
function reportSkipped(deps: RequestDeps, run: ReviewRun): number {
  deps.log("review: skipped");
  deps.log(`url: ${run.url}`);
  deps.log(
    "the repo's Claude review workflow skipped this pull request, so no review is coming; tell the user. " +
      "The merge goes ahead without a review.",
  );
  return 0;
}

export function requestReview(deps: RequestDeps): number {
  if (!deps.configured()) {
    deps.log("review: not-configured");
    deps.log("this repo has no docs/agents/claude-review.md, so it has no Claude review to request.");
    return 0;
  }
  let pr = deps.pr();
  if (pr === null) {
    deps.warn("request-claude-review: couldn't read the pull request.");
    return 3;
  }
  if (pr.isDraft) {
    deps.log("review: draft");
    deps.log("the Claude review skips drafts: `gh pr ready <n>` first, then run this again.");
    return 0;
  }

  const comments = deps.comments();
  if (comments === null) {
    deps.warn("request-claude-review: couldn't read the pull request's comments.");
    return 3;
  }
  const summary = latestSummary(comments);
  if (summary !== undefined) {
    deps.log("review: exists");
    deps.log(`url: ${summary.url}`);
    return 0;
  }
  // code-factory asks once per pull request, whichever trusted author asked first: a second ask is a second, paid run.
  const asked = comments.find((comment) => isRequest(comment));
  if (asked !== undefined) {
    const runs = deps.runs(runsSince(comments, deps.now()));
    if (runs === null) {
      deps.warn("request-claude-review: couldn't read the Claude review runs.");
      return 3;
    }
    // Read again after the runs, so a comment posted meanwhile is seen with its run, not that run taken for the request's.
    const since = deps.comments();
    if (since === null) {
      deps.warn("request-claude-review: couldn't read the pull request's comments.");
      return 3;
    }
    const latest = latestRequest(since) ?? asked;
    const skipped =
      underway(runs, since, deps.now()) === undefined
        ? skippedOwnRun(latest, since, runs)
        : undefined;
    if (skipped !== undefined) {
      const changes = deps.draftChanges();
      if (changes === null) {
        deps.warn("request-claude-review: couldn't read when the pull request was a draft.");
        return 3;
      }
      if (!wasDraftAt(changes, pr.isDraft, latest.createdAt)) return reportSkipped(deps, skipped);
    }
    deps.log("review: already-requested");
    deps.log(`url: ${asked.url}`);
    return 0;
  }

  const earlier = deps.runs(deps.now() - LOOKBACK_MS);
  if (earlier === null) {
    deps.warn("request-claude-review: couldn't read the Claude review runs.");
    return 3;
  }
  // A run whose jobs aren't listed yet counts as going while it's recent: it is likely an earlier
  // request's (a run that stopped half way, say), and posting over it would queue a second review.
  const running = underway(earlier, comments, deps.now());
  if (running !== undefined) {
    deps.log("review: running");
    deps.log(`url: ${running.url}`);
    return 0;
  }

  // A review run that finished with no summary posted failed (an expired token, plan limits), and
  // asking again is the user's call. Runs whose Review job was skipped (a draft, another comment)
  // never reviewed, so they don't count.
  const failed = earlier.find((run) => run.review === "done");
  if (failed !== undefined) {
    deps.log("review: failed");
    deps.log(`url: ${failed.url}`);
    deps.log(
      "an earlier Claude review run finished without a summary (a missing secret, an expired token, " +
        "plan limits, or a request whose commit isn't the pull request's); tell the user: a re-run is their call. The merge goes ahead without it.",
    );
    return 0;
  }

  const pushed = deps.pushed();
  for (let look = 0; pushed !== undefined && pr.head !== pushed && look < headWait.attempts; look++) {
    deps.sleep(headWait.intervalMs);
    pr = deps.pr();
    if (pr === null) {
      deps.warn("request-claude-review: couldn't read the pull request.");
      return 3;
    }
  }
  if (pushed !== undefined && pr.head !== pushed) {
    deps.warn(
      `request-claude-review: this checkout has ${pushed} as the pushed branch, but the pull request's head on ` +
        `GitHub is ${pr.head}: asking for a review of that one.`,
    );
  }

  for (let post = 0; post < watch.posts; post++) {
    let pending: ReviewRun | undefined;
    const postedAt = deps.now() - CLOCK_SLACK_MS;
    if (!deps.post(`${REQUEST} ${pr.head}`)) {
      deps.warn("request-claude-review: couldn't post the `@claude review` comment.");
      return 3;
    }
    for (let look = 0; look < watch.attempts; look++) {
      deps.sleep(watch.intervalMs);
      // From a minute further back, so a comment just before the request is seen with the run it started.
      const runs = deps.runs(postedAt - COMMENT_RUN_WITHIN_MS);
      if (runs === null) {
        deps.warn("request-claude-review: couldn't read the Claude review runs.");
        return 3;
      }
      const sincePost = runs.filter((run) => Date.parse(run.createdAt) >= postedAt);
      // Any review run of this pull request created after the post is a review on its way, whoever's
      // comment started it.
      const started = sincePost.find(
        (run) => run.review === "active" || run.review === "done" || run.review === "cancelled",
      );
      if (started !== undefined) {
        deps.log("review: requested");
        deps.log(`url: ${started.url}`);
        return 0;
      }
      pending = sincePost.find((run) => run.review === "unknown");
      if (pending !== undefined || !sincePost.some((run) => run.review === "skipped")) continue;
      // Read again for the request just posted: its time on GitHub's clock tells its run from another comment's.
      const since = deps.comments();
      if (since === null) {
        deps.warn("request-claude-review: couldn't read the pull request's comments.");
        return 3;
      }
      const mine = latestRequest(since);
      const skipped = mine && skippedOwnRun(mine, since, runs);
      if (mine === undefined || skipped === undefined) continue;
      const changes = deps.draftChanges();
      if (changes === null) {
        deps.warn("request-claude-review: couldn't read when the pull request was a draft.");
        return 3;
      }
      if (!wasDraftAt(changes, pr.isDraft, mine.createdAt)) return reportSkipped(deps, skipped);
      // Made a draft again just before the post: as when run again, asked for, and the merge gate waits.
      deps.log("review: already-requested");
      deps.log(`url: ${mine.url}`);
      return 0;
    }
    // A run whose jobs GitHub hasn't listed yet is likely this comment's: posting again would
    // queue a second, paid review behind it.
    if (pending !== undefined) {
      deps.log("review: requested");
      deps.log(`url: ${pending.url}`);
      return 0;
    }
  }

  deps.log("review: not-started");
  deps.log(
    `GitHub started no Claude review run for the \`${REQUEST}\` comment (Actions down, ` +
      "or the workflow disabled); tell the user. The merge goes ahead without it.",
  );
  return 0;
}

/** Runs gh; its stdout, or null when it failed. */
function gh(args: string[]): string | null {
  const result = spawnSync("gh", args, {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "inherit"],
    maxBuffer: 256 * 1024 * 1024, // anyone's comments can pass the 1 MiB default
  });
  return result.status === 0 ? result.stdout : null;
}

function json<T>(text: string | null): T | null {
  if (text === null) return null;
  try {
    return JSON.parse(text) as T;
  } catch {
    return null;
  }
}

/** The state of a run's Review job, as `gh run view --json jobs` gives it. */
export function reviewState(jobs: { name: string; status: string; conclusion: string }[]) {
  const job = jobs.find((j) => j.name === "Review");
  if (job === undefined) return "unknown";
  if (job.status !== "completed") return "active";
  if (job.conclusion === "skipped") return "skipped";
  return job.conclusion === "cancelled" ? "cancelled" : "done";
}

/** Whether the checkout this runs in describes a Claude review: docs/agents/claude-review.md at its root. */
function describesReview(): boolean {
  const top = spawnSync("git", ["rev-parse", "--show-toplevel"], { encoding: "utf8" });
  return top.status === 0 && existsSync(join(top.stdout.trim(), "docs/agents/claude-review.md"));
}

/**
 * The pull request's Claude review runs created at or after `sinceMs`, each with its Review job's
 * state, or null when GitHub couldn't be read. A comment's run names its pull request only through
 * the workflow's `run-name`. Every comment on the repo starts a run, so the list is bounded by time,
 * not just a count. A repo whose workflow also runs on the pull request's own events (such as
 * `ready_for_review`) has runs that name it only by their branch, so those count too when the branch
 * is the repo's own, not a fork's.
 */
export function reviewRuns(pr: string, branch: string | undefined, sinceMs: number): ReviewRun[] | null {
  const list = json<
    {
      databaseId: number;
      displayTitle: string;
      event: string;
      headBranch: string;
      createdAt: string;
      url: string;
    }[]
  >(
    gh([
      "run",
      "list",
      "--workflow",
      "claude-review.yml",
      // A disabled workflow (docs/agents/claude-review.md's "turn it off for a while") is found only
      // with --all; without it the list fails, and a request that starts no run reads as an error.
      "--all",
      "--created",
      `>=${new Date(sinceMs).toISOString().replace(/\.\d{3}Z$/, "Z")}`,
      "--limit",
      "1000",
      "--json",
      "databaseId,displayTitle,event,headBranch,createdAt,url",
    ]),
  );
  if (list === null) return null;
  const runs: ReviewRun[] = [];
  for (const run of list) {
    const ours =
      (run.event === "issue_comment" && run.displayTitle === runName(pr)) ||
      (run.event === "pull_request" && branch !== undefined && run.headBranch === branch);
    if (!ours || Date.parse(run.createdAt) < sinceMs) continue;
    if (run.event === "pull_request") {
      // A fork's branch can have the same name, and its run says nothing about this pull request's review.
      const own = json<boolean>(
        gh([
          "api",
          `repos/{owner}/{repo}/actions/runs/${run.databaseId}`,
          "--jq",
          ".head_repository.full_name == .repository.full_name",
        ]),
      );
      if (own === null) return null;
      if (!own) continue;
    }
    const view = json<{ jobs: { name: string; status: string; conclusion: string }[] }>(
      gh(["run", "view", String(run.databaseId), "--json", "jobs"]),
    );
    if (view === null) return null;
    runs.push({ createdAt: run.createdAt, url: run.url, review: reviewState(view.jobs), event: run.event });
  }
  return runs;
}

/** When the pull request was marked ready or made a draft again, or null when GitHub couldn't be read. */
export function draftChanges(pr: string): DraftChange[] | null {
  const out = gh([
    "api",
    `repos/{owner}/{repo}/issues/${pr}/timeline`,
    "--paginate",
    "--jq",
    '.[] | select(.event == "ready_for_review" or .event == "convert_to_draft") | {event, createdAt: .created_at}',
  ]);
  if (out === null) return null;
  try {
    return out
      .split("\n")
      .filter((line) => line.trim() !== "")
      .map((line) => JSON.parse(line) as DraftChange);
  } catch {
    return null;
  }
}

function liveDeps(pr: string): RequestDeps {
  // The pull request's branch, for runs its own events started (pull_request runs name no PR).
  let branch: string | undefined;
  return {
    configured: describesReview,
    pr: () => {
      const view = json<{ isDraft: boolean; headRefName: string; headRefOid: string }>(
        gh(["pr", "view", pr, "--json", "isDraft,headRefName,headRefOid"]),
      );
      branch = view?.headRefName;
      return view && { isDraft: view.isDraft, head: view.headRefOid };
    },
    pushed: () => {
      const ref = spawnSync("git", ["rev-parse", "--verify", "--quiet", `refs/remotes/origin/${branch}`], { encoding: "utf8" });
      return ref.status === 0 ? ref.stdout.trim() : undefined;
    },
    comments: () => {
      const out = gh([
        "api",
        "--paginate",
        `repos/{owner}/{repo}/issues/${pr}/comments`,
        "--jq",
        COMMENT_JQ,
      ]);
      if (out === null) return null;
      try {
        return out
          .split("\n")
          .filter((line) => line.trim() !== "")
          .map((line) => JSON.parse(line) as Comment);
      } catch {
        return null;
      }
    },
    runs: (sinceMs) => reviewRuns(pr, branch, sinceMs),
    draftChanges: () => draftChanges(pr),
    post: (body) => gh(["pr", "comment", pr, "--body", body]) !== null,
    now: () => Date.now(),
    sleep: (ms) => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms),
    log: (line) => process.stdout.write(`${line}\n`),
    warn: (line) => process.stderr.write(`${line}\n`),
  };
}

if (import.meta.main) {
  const pr = process.argv[2];
  if (!pr || !/^\d+$/.test(pr)) {
    process.stderr.write(
      "usage: sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh request-claude-review.ts <pr number>\n",
    );
    process.exitCode = 2;
  } else {
    process.exitCode = requestReview(liveDeps(pr));
  }
}
