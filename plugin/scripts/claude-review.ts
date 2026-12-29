// /merge's read of the CI Claude review: waits up to five minutes for the summary the Claude review
// workflow posts (.github/workflows/claude-review.yml, the pr-review-ci skill), then prints:
//
//   sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh claude-review.ts <pr number>
//
//   verdict: ready | changes-needed | none
//   url: <the summary comment>             (unless none)
//   stale: no | yes, <k> commits after it  (unless none)
//
// Exits 0 on any verdict, `none` included (merge-gate.ts, not this script, decides whether a missing
// review is still on its way or can't come, in which case the merge goes ahead without it; once
// request-claude-review.ts has printed `skipped`, the skills don't run this, as no summary will post), 2 on a bad argument, and 3 when GitHub couldn't be read, so nothing is known. It
// never posts `@claude review` (request-claude-review.ts asks for the first review; a re-run spends
// the token owner's plan, so that's a person's call).
// Its output is a contract the merge skill reads line by line. Docs: docs/agents/claude-review.md.
import { spawnSync } from "node:child_process";

/**
 * Who posts the summary, as REST names them: the Claude GitHub App, or GitHub Actions when the workflow gives the action
 * its own token. Any workflow in the repo that comments with its token posts as the second.
 */
export const REVIEWERS: readonly string[] = ["claude[bot]", "github-actions[bot]"];
/** The summary's first line, as the pr-review-ci skill writes it, keyed by what this prints. */
export const VERDICTS = {
  ready: "✅ Ready to approve",
  "changes-needed": "⚠️ Changes needed",
} as const;
export type Verdict = keyof typeof VERDICTS;

export interface Comment {
  author: string;
  /** The author's association with the repo (REST's author_association), for isTrusted(). */
  association: string;
  createdAt: string;
  body: string;
  url: string;
}
export interface Commit {
  oid: string;
  committedDate: string;
}

/** The --jq filter that prints each of REST's issue comments as a Comment, one per line. */
export const COMMENT_JQ =
  ".[] | {author: .user.login, association: .author_association, createdAt: .created_at, body, url: .html_url}";

/** What reading the review reaches outside itself, so a test can stand in for each. */
export interface ReviewDeps {
  /** The pull request's conversation comments, or null when they couldn't be read. */
  comments: () => Comment[] | null;
  /** The pull request's commits, oldest first, or null when they couldn't be read. */
  commits: () => Commit[] | null;
  sleep: (ms: number) => void;
  /** The contract lines /merge reads (stdout). */
  log: (line: string) => void;
  /** Diagnostics, kept off the contract (stderr). */
  warn: (line: string) => void;
}

/** How often, and how many times, to look for a summary still to come: five minutes in all. */
export const poll = { intervalMs: 15_000, attempts: 20 };

/** The summary's footer names the commit it reviewed: "Reviewed at `<sha>`". */
const REVIEWED_AT = /Reviewed at `([0-9a-f]{7,40})`/;

export interface Summary {
  verdict: Verdict;
  createdAt: string;
  url: string;
  /** The commit the review saw, when its footer names one. */
  reviewedSha?: string;
}

/** A line's words in lower case, with any emoji or markup at either end set aside. */
const words = (line: string): string =>
  line
    .replace(/^[^A-Za-z]+/, "")
    .replace(/[^A-Za-z]+$/, "")
    .toLowerCase();

function verdictOf(body: string): Verdict | undefined {
  const first = words(body.trimStart().split("\n")[0] ?? "");
  return (Object.keys(VERDICTS) as Verdict[]).find((v) => words(VERDICTS[v]) === first);
}

/** The comments from the review's logins whose first line is a verdict, newest first. */
function summaries(comments: Comment[]): Summary[] {
  return comments
    .filter((comment) => REVIEWERS.includes(comment.author))
    .flatMap((comment): Summary[] => {
      const verdict = verdictOf(comment.body);
      if (verdict === undefined) return [];
      const reviewedSha = REVIEWED_AT.exec(comment.body)?.[1];
      return [{ verdict, createdAt: comment.createdAt, url: comment.url, reviewedSha }];
    })
    .sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
}

/** The newest summary, whichever commit it reviewed. */
export function latestSummary(comments: Comment[]): Summary | undefined {
  return summaries(comments)[0];
}

/**
 * The summary that speaks for the pull request at `commits`: the newest one that covers its head, or else the newest. A
 * request can name an older commit, and its review, though posted later, doesn't replace the head's.
 */
export function currentSummary(comments: Comment[], commits: Commit[]): Summary | undefined {
  const all = summaries(comments);
  return all.find((summary) => commitsAfter(summary, commits).length === 0) ?? all[0];
}

/**
 * The commits the review can't have seen: those after the commit its footer names (all of them when
 * that commit is gone, after a force push). A summary naming no head falls back to commit dates.
 */
export function commitsAfter(summary: Summary, commits: Commit[]): Commit[] {
  const { reviewedSha } = summary;
  if (reviewedSha === undefined) {
    return commits.filter((c) => Date.parse(c.committedDate) > Date.parse(summary.createdAt));
  }
  const reviewed = commits.findIndex((c) => c.oid.startsWith(reviewedSha));
  return reviewed === -1 ? commits : commits.slice(reviewed + 1);
}

/** Waits for the summary and prints what it says; answers the exit status. */
export function readReview(deps: ReviewDeps): number {
  let found: Summary | undefined;
  let after: Commit[] = [];
  // A stale summary keeps the wait going: an `@claude review` may have a fresh review on its way,
  // and the old one would pass for it.
  for (let attempt = 0; ; attempt++) {
    const comments = deps.comments();
    if (comments === null) {
      deps.warn("claude-review: couldn't read the pull request's comments; nothing is known.");
      return 3;
    }
    found = latestSummary(comments);
    if (found !== undefined) {
      const commits = deps.commits();
      if (commits === null) {
        deps.warn("claude-review: couldn't read the pull request's commits; nothing is known.");
        return 3;
      }
      found = currentSummary(comments, commits) ?? found;
      after = commitsAfter(found, commits);
      if (after.length === 0) break;
    }
    if (attempt === poll.attempts) break;
    deps.sleep(poll.intervalMs);
  }

  if (found === undefined) {
    deps.log("verdict: none");
    const minutes = (poll.intervalMs * poll.attempts) / 60_000;
    deps.log(
      `no Claude review posted after ${minutes} minutes (never requested, a failed run, an expired ` +
        "token, plan limits, a pull request the workflow skips, or the workflow disabled): request it with request-claude-review.ts " +
        "if it never was; otherwise the merge gate says whether it is still on its way or missing, " +
        "and a missing one doesn't block: tell the user it didn't run.",
    );
    return 0;
  }

  deps.log(`verdict: ${found.verdict}`);
  deps.log(`url: ${found.url}`);
  deps.log(
    after.length === 0
      ? "stale: no"
      : `stale: yes, ${after.length} commit${after.length === 1 ? "" : "s"} after it; ` +
          "suggest the user comment `@claude review` for a fresh one (never post it yourself).",
  );
  return 0;
}

/** Runs gh and parses each line of its output as JSON; null when gh failed. */
function ghLines<T>(args: string[]): T[] | null {
  const result = spawnSync("gh", args, {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "inherit"],
    maxBuffer: 256 * 1024 * 1024, // anyone's comments can pass the 1 MiB default
  });
  if (result.status !== 0) return null;
  try {
    return result.stdout
      .split("\n")
      .filter((line) => line.trim() !== "")
      .map((line) => JSON.parse(line) as T);
  } catch {
    return null;
  }
}

function liveDeps(pr: string): ReviewDeps {
  return {
    comments: () =>
      ghLines<Comment>([
        "api",
        "--paginate",
        `repos/{owner}/{repo}/issues/${pr}/comments`,
        "--jq",
        COMMENT_JQ,
      ]),
    commits: () =>
      ghLines<Commit>([
        "pr",
        "view",
        pr,
        "--json",
        "commits",
        "--jq",
        ".commits[] | {oid, committedDate}",
      ]),
    sleep: (ms) => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms),
    log: (line) => process.stdout.write(`${line}\n`),
    warn: (line) => process.stderr.write(`${line}\n`),
  };
}

if (import.meta.main) {
  const pr = process.argv[2];
  if (!pr || !/^\d+$/.test(pr)) {
    process.stderr.write("usage: sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh claude-review.ts <pr number>\n");
    process.exitCode = 2;
  } else {
    process.exitCode = readReview(liveDeps(pr));
  }
}
