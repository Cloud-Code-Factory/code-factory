import { spawnSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { describe, expect, it } from "vitest";

import { REVIEWERS, VERDICTS, type Comment } from "./claude-review.ts";
import {
  REQUEST,
  requestReview,
  reviewState,
  LOOKBACK_MS,
  runName,
  startedByUntrusted,
  watch,
  type DraftChange,
  type RequestDeps,
  type ReviewRun,
} from "./request-claude-review.ts";
import { runWithFakeGh } from "./testdata/run-with-fake-gh.ts";
import { tempDir } from "./testdata/temp-dir.ts";

const NOW = Date.parse("2026-12-17T12:00:00Z");
const HEAD = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678";
const OLD_HEAD = "0f1e2d3c4b5a69788796a5b4c3d2e1f001234567";
const run = (review: ReviewRun["review"], url = "https://run/1"): ReviewRun => ({
  createdAt: "2026-12-17T12:00:01Z",
  url,
  review,
});

/** The session's own request, posted at NOW. */
const ours = (body: string = REQUEST, createdAt = "2026-12-17T12:00:00Z"): Comment => ({
  author: "octo",
  association: "MEMBER",
  createdAt,
  body,
  url: "https://ours",
});

/**
 * Fakes for a ready PR with `comments`; `before` is what the runs read finds before any comment,
 * and `after` what each look after a comment finds, one per look (the last repeats).
 */
function fakes(
  opts: {
    isDraft?: boolean;
    comments?: Comment[] | null;
    before?: ReviewRun[] | null;
    after?: (ReviewRun[] | null)[];
    post?: boolean;
    configured?: boolean;
    /** The head GitHub gives at each read of the pull request (the last repeats). */
    heads?: string[];
    pushed?: string;
    /** Its comments once the request is posted: by default `comments` and the request, at NOW. */
    commentsAfter?: Comment[] | null;
    draftChanges?: DraftChange[] | null;
  } = {},
) {
  const calls = {
    posts: 0,
    posted: [] as string[],
    sleeps: 0,
    draftReads: 0,
    since: [] as number[],
    lines: [] as string[],
    errors: [] as string[],
  };
  let look = 0;
  let reads = 0;
  const heads = opts.heads ?? [HEAD];
  const after = opts.after ?? [[]];
  const deps: RequestDeps = {
    configured: () => opts.configured ?? true,
    pr: () => ({ isDraft: opts.isDraft ?? false, head: heads[Math.min(reads++, heads.length - 1)]! }),
    pushed: () => opts.pushed,
    comments: () => {
      if (calls.posts > 0 && opts.commentsAfter !== undefined) return opts.commentsAfter;
      if (opts.comments === null) return null;
      return [...(opts.comments ?? []), ...calls.posted.map((body) => ours(body))];
    },
    draftChanges: () => {
      calls.draftReads++;
      return opts.draftChanges === undefined ? [] : opts.draftChanges;
    },
    runs: (since) => {
      calls.since.push(since);
      if (calls.posts === 0) return opts.before === undefined ? [] : opts.before;
      return after[Math.min(look++, after.length - 1)]!;
    },
    post: (body) => {
      calls.posts++;
      calls.posted.push(body);
      return opts.post ?? true;
    },
    now: () => NOW,
    sleep: () => {
      calls.sleeps++;
    },
    log: (line) => calls.lines.push(line),
    warn: (line) => calls.errors.push(line),
  };
  return { deps, calls };
}

describe("requestReview", () => {
  it("posts once and reports the run it started", () => {
    const { deps, calls } = fakes({ after: [[], [run("active")]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posted).toEqual([`@claude review ${HEAD}`]);
    expect(calls.lines).toEqual(["review: requested", "url: https://run/1"]);
    // Read from a little before the comment, for the runs of comments just before it.
    expect(calls.since.at(-1)).toBeLessThanOrEqual(NOW - 60_000);
    expect(calls.since.at(-1)).toBeGreaterThan(NOW - 120_000);
  });

  it.each(["active", "done", "cancelled", "unknown"] as const)("never takes a run (%s) from before its post for the request's", (review) => {
    const { deps, calls } = fakes({ after: [[{ ...run(review), createdAt: "2026-12-17T11:59:20Z" }]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines[0]).toBe("review: not-started");
  });

  it("waits for GitHub to have the head that was just pushed, and names that one", () => {
    const { deps, calls } = fakes({ heads: [OLD_HEAD, OLD_HEAD, HEAD], pushed: HEAD, after: [[run("active")]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posted).toEqual([`@claude review ${HEAD}`]);
    expect(calls.errors).toEqual([]);
  });

  it("names the head GitHub has when it stays another than the one pushed from here, and says so", () => {
    const { deps, calls } = fakes({ heads: [HEAD], pushed: OLD_HEAD, after: [[run("active")]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posted).toEqual([`@claude review ${HEAD}`]);
    expect(calls.lines).toEqual(["review: requested", "url: https://run/1"]);
    expect(calls.errors.join("\n")).toContain(OLD_HEAD);
  });

  it("never posts a second comment when GitHub starts no run for the first (code-factory: once per PR)", () => {
    const { deps, calls } = fakes({
      // A skipped run from before the request is another comment's.
      after: [...Array<ReviewRun[]>(watch.attempts).fill([{ ...run("skipped"), createdAt: "2026-12-17T11:59:50Z" }]), [run("done")]],
    });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(1);
    expect(calls.lines[0]).toBe("review: not-started");
  });

  it("reports `skipped` as soon as the request's own run skips the review, having posted once", () => {
    const { deps, calls } = fakes({ after: [[], [run("unknown", "mine")], [run("skipped", "mine")]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(1);
    expect(calls.sleeps).toBe(3);
    expect(calls.lines.slice(0, 2)).toEqual(["review: skipped", "url: mine"]);
    expect(calls.lines[2]).toContain("The merge goes ahead without a review.");
  });

  it("asks for the review when an earlier ask has a line break after it, which the workflow doesn't answer", () => {
    const { deps, calls } = fakes({ comments: [ours(`${REQUEST}\n`, "2026-12-17T11:50:00Z")], after: [[run("active")]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(1);
    expect(calls.lines[0]).toBe("review: requested");
  });

  it("reports `skipped` again when run again, posting nothing more", () => {
    const { deps, calls } = fakes({ comments: [ours()], before: [run("skipped", "mine")] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines.slice(0, 2)).toEqual(["review: skipped", "url: mine"]);
  });

  it("doesn't take a comment's run just before the request for the request's while its own may still start", () => {
    const earlier = ours("One moment", "2026-12-17T11:59:59Z");
    const { deps, calls } = fakes({
      comments: [earlier],
      after: [[run("skipped", "theirs")], [run("skipped", "theirs"), { ...run("active", "mine"), createdAt: "2026-12-17T12:00:02Z" }]],
    });
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines).toEqual(["review: requested", "url: mine"]);
  });

  it("reports `skipped` though another comment, whose run came before the post, is under a minute older", () => {
    const theirs = { ...run("skipped", "theirs"), createdAt: "2026-12-17T11:59:22Z" };
    const { deps, calls } = fakes({ comments: [ours("One moment", "2026-12-17T11:59:20Z")] });
    // As GitHub answers: only the runs created since the time asked for.
    deps.runs = (since) =>
      [theirs, ...(calls.posts > 0 ? [run("skipped", "mine")] : [])].filter((one) => Date.parse(one.createdAt) >= since);
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines.slice(0, 2)).toEqual(["review: skipped", "url: mine"]);
  });

  it.each(["2026-12-17T11:59:55Z", "2026-12-17T12:00:01Z"])("reports `skipped` though a workflow's own comment, which starts no run, is at %s", (createdAt) => {
    const bot: Comment = { ...ours("Coverage: 90%", createdAt), author: "github-actions[bot]", association: "NONE" };
    const { deps, calls } = fakes({ comments: [bot], after: [[run("skipped", "mine")]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines.slice(0, 2)).toEqual(["review: skipped", "url: mine"]);
  });

  it("never takes the skipped run of a comment posted while it reads for an earlier request's", () => {
    const { deps, calls } = fakes({ before: [{ ...run("skipped", "theirs"), createdAt: "2026-12-17T12:00:12Z" }] });
    const reads = [[ours()], [ours(), ours("Looks good", "2026-12-17T12:00:10Z")]];
    deps.comments = () => (reads.length > 1 ? reads.shift()! : reads[0]!);
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines).toEqual(["review: already-requested", "url: https://ours"]);
  });

  it("doesn't call a review that ran and failed skipped, though another comment's skipped run is beside it", () => {
    const { deps, calls } = fakes({
      comments: [ours("One moment", "2026-12-17T11:59:58Z"), ours()],
      before: [run("skipped", "theirs"), { ...run("done", "mine"), createdAt: "2026-12-17T12:00:02Z" }],
    });
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines[0]).toBe("review: already-requested");
  });

  it("says `skipped` for a request older than a week, reading its runs from then", () => {
    const at = "2026-12-05T12:00:00Z";
    const { deps, calls } = fakes({ comments: [ours(REQUEST, at)], before: [{ ...run("skipped", "mine"), createdAt: "2026-12-05T12:00:03Z" }] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines.slice(0, 2)).toEqual(["review: skipped", "url: mine"]);
    expect(calls.since[0]).toBeLessThanOrEqual(Date.parse(at));
  });

  it("doesn't say `skipped` when the pull request was made a draft again just before the post", () => {
    const { deps, calls } = fakes({
      after: [[run("skipped", "mine")]],
      draftChanges: [{ event: "convert_to_draft", createdAt: "2026-12-17T11:59:58Z" }],
    });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(1);
    expect(calls.lines).toEqual(["review: already-requested", "url: https://ours"]);
  });

  it("keeps `already-requested` for a request skipped because it was posted on a draft", () => {
    const { deps, calls } = fakes({
      comments: [ours()],
      before: [run("skipped", "mine")],
      draftChanges: [{ event: "ready_for_review", createdAt: "2026-12-17T12:05:00Z" }],
    });
    expect(requestReview(deps)).toBe(0);
    expect(calls.lines).toEqual(["review: already-requested", "url: https://ours"]);
  });

  it("keeps `already-requested` when a later request's run is under way, or none skipped, without the draft history", () => {
    const again = ours(REQUEST, "2026-12-17T12:03:00Z");
    const active = { ...run("active", "again"), createdAt: "2026-12-17T12:03:02Z" };
    for (const before of [[run("skipped"), active], [run("done")], []]) {
      const { deps, calls } = fakes({ comments: [ours(), again], before });
      expect(requestReview(deps)).toBe(0);
      expect(calls.lines[0]).toBe("review: already-requested");
      expect(calls.draftReads).toBe(0);
    }
  });

  it("posts nothing when the repo doesn't describe a Claude review, and reads nothing", () => {
    const { deps, calls } = fakes({ configured: false });
    deps.pr = () => {
      throw new Error("read the pull request");
    };
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines[0]).toBe("review: not-configured");
  });

  it.each([
    ["with no commit", REQUEST],
    ["with a commit", `${REQUEST} ${OLD_HEAD}`],
    ["with a short commit and more words", `${REQUEST} 0f1e2d3 please`],
  ])("posts nothing when a review was already asked for on the pull request, %s", (_what, body) => {
    const asked: Comment = {
      author: "someone",
      association: "COLLABORATOR",
      createdAt: "2026-12-17T11:00:00Z",
      body,
      url: "https://earlier-request",
    };
    const { deps, calls } = fakes({ comments: [asked] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines).toEqual(["review: already-requested", "url: https://earlier-request"]);
  });

  it("posts the session's own request when only an untrusted author asked, whose run it doesn't wait for", () => {
    const theirs: Comment = {
      author: "mallory",
      association: "CONTRIBUTOR",
      createdAt: "2026-12-17T12:00:00Z",
      body: REQUEST,
      url: "https://strangers-request",
    };
    // GitHub starts a run for any comment; a stranger's skips its Review job once its jobs are listed.
    for (const review of ["skipped", "unknown"] as const) {
      const { deps, calls } = fakes({
        comments: [theirs],
        before: [run(review, "theirs")],
        after: [[run("active", "mine")]],
      });
      expect(requestReview(deps)).toBe(0);
      expect(calls.posts).toBe(1);
      expect(calls.lines).toEqual(["review: requested", "url: mine"]);
    }
  });

  describe("startedByUntrusted", () => {
    const at = (second: number) => `2026-12-17T12:00:${String(second).padStart(2, "0")}Z`;
    const said = (association: string, body: string, second: number): Comment => ({
      author: "someone",
      association,
      createdAt: at(second),
      body,
      url: "u",
    });
    const started = (over: Partial<ReviewRun> = {}): ReviewRun => ({ ...run("unknown"), createdAt: at(10), ...over });

    const theirs = (runs: ReviewRun[], comments: Comment[]) => {
      const found = startedByUntrusted(runs, comments);
      return runs.map((one) => found.has(one));
    };

    it("has the run a stranger's comment started", () => {
      expect(theirs([started()], [said("NONE", REQUEST, 5)])).toEqual([true]);
      expect(theirs([started()], [said("MEMBER", REQUEST, 1), said("NONE", "hi", 5)])).toEqual([true]);
    });
    it("leaves a trusted author's request a run when a stranger comments before that run is created", () => {
      const both = [started({ createdAt: at(3) }), started({ createdAt: at(4) })];
      expect(theirs(both, [said("MEMBER", REQUEST, 1), said("NONE", "hi", 2)]).filter((one) => !one)).toHaveLength(1);
    });
    it("never has a run the pull request's own events started", () => {
      expect(theirs([started({ event: "pull_request" })], [said("NONE", REQUEST, 5)])).toEqual([false]);
    });
  });

  it("finds a trusted author's earlier request behind an untrusted author's", () => {
    const ask = (association: string, url: string): Comment => ({
      author: "someone",
      association,
      createdAt: "2026-12-17T11:00:00Z",
      body: REQUEST,
      url,
    });
    const { deps, calls } = fakes({ comments: [ask("NONE", "theirs"), ask("OWNER", "ours")] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines).toEqual(["review: already-requested", "url: ours"]);
  });

  it("doesn't post again while its run's jobs aren't listed yet", () => {
    const { deps, calls } = fakes({ after: [[run("unknown", "pending")]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(1);
    expect(calls.lines).toEqual(["review: requested", "url: pending"]);
  });

  it("posts nothing over an earlier review run that finished without a summary", () => {
    const { deps, calls } = fakes({ before: [run("skipped", "draft"), run("done", "failed")] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines.slice(0, 2)).toEqual(["review: failed", "url: failed"]);
    expect(calls.lines[2]).toContain("The merge goes ahead without it.");
    expect(calls.since[0]).toBe(NOW - LOOKBACK_MS);
  });

  it("takes an earlier cancelled run as no failure, and a cancelled run after its post as started", () => {
    const { deps, calls } = fakes({
      before: [run("cancelled", "replaced")],
      after: [[run("cancelled", "mine")]],
    });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(1);
    expect(calls.lines).toEqual(["review: requested", "url: mine"]);
  });

  it("posts over earlier runs that never reviewed: skipped, or long stuck with no jobs", () => {
    const stuck: ReviewRun = { ...run("unknown", "stuck"), createdAt: "2026-12-17T10:00:00Z" };
    const { deps, calls } = fakes({
      before: [run("skipped", "draft"), stuck],
      after: [[run("active", "fresh")]],
    });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(1);
    expect(calls.lines).toEqual(["review: requested", "url: fresh"]);
  });

  it("reports `not-started` after its posts all go unanswered, and posts no more", () => {
    const { deps, calls } = fakes({ after: [[]] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(watch.posts);
    expect(calls.sleeps).toBe(watch.posts * watch.attempts);
    expect(calls.lines[0]).toBe("review: not-started");
    expect(calls.lines[1]).toContain("The merge goes ahead without it.");
  });

  it("posts nothing when a summary is already there, stale or not", () => {
    const summary: Comment = {
      author: REVIEWERS[0],
      association: "NONE",
      createdAt: "2026-12-17T11:00:00Z",
      body: `${VERDICTS.ready}\n…`,
      url: "https://summary",
    };
    const { deps, calls } = fakes({ comments: [summary] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines).toEqual(["review: exists", "url: https://summary"]);
  });

  it("posts nothing while a review run is under way", () => {
    const { deps, calls } = fakes({ before: [run("skipped", "other"), run("active", "live")] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines).toEqual(["review: running", "url: live"]);
  });

  it("posts nothing over a recent run whose jobs aren't listed yet", () => {
    const { deps, calls } = fakes({ before: [run("unknown", "pending")] });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines).toEqual(["review: running", "url: pending"]);
  });

  it("posts nothing on a draft, which the review skips", () => {
    const { deps, calls } = fakes({ isDraft: true });
    expect(requestReview(deps)).toBe(0);
    expect(calls.posts).toBe(0);
    expect(calls.lines[0]).toBe("review: draft");
  });

  it("exits 3 when GitHub can't be read or written", () => {
    const unread = fakes();
    unread.deps.pr = () => null;
    expect(requestReview(unread.deps)).toBe(3);
    expect(requestReview(fakes({ comments: null }).deps)).toBe(3);
    expect(requestReview(fakes({ before: null }).deps)).toBe(3);
    expect(requestReview(fakes({ after: [null] }).deps)).toBe(3);
    expect(requestReview(fakes({ comments: [ours()], before: null }).deps)).toBe(3);
    expect(requestReview(fakes({ comments: [ours()], before: [run("skipped")], draftChanges: null }).deps)).toBe(3);
    expect(requestReview(fakes({ after: [[run("skipped")]], commentsAfter: null }).deps)).toBe(3);
    const unposted = fakes({ post: false });
    expect(requestReview(unposted.deps)).toBe(3);
    expect(unposted.calls.lines).toEqual([]);
  });
});

describe("reviewState", () => {
  const reply = { name: "Reply", status: "completed", conclusion: "skipped" };
  it("reads the Review job, not the Reply job beside it", () => {
    expect(reviewState([reply])).toBe("unknown");
    expect(reviewState([{ name: "Review", status: "queued", conclusion: "" }, reply])).toBe(
      "active",
    );
    expect(reviewState([{ name: "Review", status: "in_progress", conclusion: "" }])).toBe("active");
    expect(reviewState([{ name: "Review", status: "completed", conclusion: "skipped" }])).toBe(
      "skipped",
    );
    expect(reviewState([{ name: "Review", status: "completed", conclusion: "failure" }])).toBe(
      "done",
    );
    expect(reviewState([{ name: "Review", status: "completed", conclusion: "cancelled" }])).toBe(
      "cancelled",
    );
  });
});

describe("the command", () => {
  const script = fileURLToPath(new URL("./request-claude-review.ts", import.meta.url));

  it("loads in plain Node, whose type stripping refuses what vitest's transform accepts", () => {
    const loaded = spawnSync(
      process.execPath,
      ["--input-type=module", "-e", `await import(${JSON.stringify(pathToFileURL(script).href)})`],
      { encoding: "utf8" },
    );
    expect(loaded.stderr).toBe("");
    expect(loaded.status).toBe(0);
  });

  it("exits 2 with its usage on a missing or non-numeric argument", () => {
    for (const args of [[], ["not-a-number"]]) {
      const ran = spawnSync(process.execPath, [script, ...args], { encoding: "utf8" });
      expect(ran.status).toBe(2);
      expect(ran.stderr).toContain("usage:");
    }
  });

  /** A git checkout to run the command in, with or without docs/agents/claude-review.md. */
  function checkout(withReviewDoc: boolean): string {
    const dir = tempDir("repo-");
    spawnSync("git", ["init", "-q", dir]);
    if (withReviewDoc) {
      mkdirSync(join(dir, "docs/agents"), { recursive: true });
      writeFileSync(join(dir, "docs/agents/claude-review.md"), "# The Claude review\n");
    }
    mkdirSync(join(dir, "sub"));
    return join(dir, "sub");
  }

  it("asks GitHub nothing and posts nothing in a repo without docs/agents/claude-review.md", () => {
    const ran = runWithFakeGh(script, {}, { args: ["7"], cwd: checkout(false) });
    expect(ran.stdout).toContain("review: not-configured");
    expect(ran.status).toBe(0);
    expect(ran.calls).toEqual([]);
  });

  it("reads past more than 1 MiB of comments, so a stranger's can't stop the request", () => {
    const long = { author: "mallory", association: "NONE", createdAt: "2026-12-17T11:00:00Z", body: "x".repeat(2 * 1024 * 1024), url: "u" };
    const asked = { ...long, author: "octo", association: "MEMBER", body: REQUEST, url: "https://ours" };
    const ran = runWithFakeGh(
      script,
      {
        "pr view": [{ stdout: JSON.stringify({ isDraft: false, headRefName: "feat/x" }) }],
        "api --paginate": [{ stdout: [long, asked].map((c) => JSON.stringify(c)).join("\n") }],
        "run list": [{ stdout: "[]" }],
      },
      { args: ["7"], cwd: checkout(true) },
    );
    expect(ran.stdout).toBe("review: already-requested\nurl: https://ours\n");
    expect(ran.status).toBe(0);
  });

  it("reads the pull request's timeline for a request its workflow skipped", () => {
    const asked = new Date(Date.now() - 10 * 60_000).toISOString();
    const skipped = { databaseId: 1, displayTitle: runName("7"), event: "issue_comment", headBranch: "main", createdAt: asked, url: "https://run/1" };
    const ran = runWithFakeGh(
      script,
      {
        "pr view": [{ stdout: JSON.stringify({ isDraft: false, headRefName: "feat/x", headRefOid: HEAD }) }],
        "api --paginate": [{ stdout: JSON.stringify({ ...ours(), createdAt: asked }) }],
        "run list": [{ stdout: JSON.stringify([skipped]) }],
        "run view": [{ stdout: JSON.stringify({ jobs: [{ name: "Review", status: "completed", conclusion: "skipped" }] }) }],
        "api repos/{owner}/{repo}/issues/7/timeline": [{ stdout: "" }],
      },
      { args: ["7"], cwd: checkout(true) },
    );
    expect(ran.stdout).toMatch(/^review: skipped\nurl: https:\/\/run\/1\n/);
    // The names REST's timeline gives them, not a webhook's `converted_to_draft`.
    const filter = ran.calls.find((call) => call[1]?.endsWith("/timeline"))?.join(" ");
    expect(filter).toContain('.event == "ready_for_review" or .event == "convert_to_draft"');
    expect(ran.status).toBe(0);
  });

  it("posts the request with the pull request's head commit as GitHub has it", () => {
    const now = new Date().toISOString();
    const started = { databaseId: 1, displayTitle: runName("7"), event: "issue_comment", headBranch: "main", createdAt: now, url: "https://run/1" };
    const ran = runWithFakeGh(
      script,
      {
        "pr view": [{ stdout: JSON.stringify({ isDraft: false, headRefName: "feat/x", headRefOid: HEAD }) }],
        "api --paginate": [{ stdout: "" }],
        "pr comment": [{ stderr: "stop before the wait for a run", status: 1 }],
        "run list": [{ stdout: JSON.stringify([started]) }],
        "run view": [{ stdout: JSON.stringify({ jobs: [{ name: "Review", status: "completed", conclusion: "skipped" }] }) }],
      },
      { args: ["7"], cwd: checkout(true) },
    );
    expect(ran.status).toBe(3);
    expect(ran.calls.find((call) => call[1] === "comment")).toEqual(["pr", "comment", "7", "--body", `@claude review ${HEAD}`]);
  });

  it("takes a run the pull request's own events started (a workflow that also runs on ready_for_review) as running", () => {
    const now = new Date().toISOString();
    const ran = runWithFakeGh(
      script,
      {
        "pr view": [{ stdout: JSON.stringify({ isDraft: false, headRefName: "feat/x" }) }],
        "api --paginate": [{ stdout: "" }],
        "run list": [
          {
            stdout: JSON.stringify([
              // Another pull request's run, one from a fork's branch of the same name, and this one's, which names it
              // only by its branch.
              { databaseId: 1, displayTitle: "Other", event: "pull_request", headBranch: "feat/y", createdAt: now, url: "https://run/1" },
              { databaseId: 3, displayTitle: "A fork's", event: "pull_request", headBranch: "feat/x", createdAt: now, url: "https://run/3" },
              { databaseId: 2, displayTitle: "Add x", event: "pull_request", headBranch: "feat/x", createdAt: now, url: "https://run/2" },
            ]),
          },
        ],
        "api repos/{owner}/{repo}/actions/runs/3": [{ stdout: "false\n" }],
        "api repos/{owner}/{repo}/actions/runs/2": [{ stdout: "true\n" }],
        "run view": [{ stdout: JSON.stringify({ jobs: [{ name: "Review", status: "in_progress", conclusion: "" }] }) }],
      },
      { args: ["7"], cwd: checkout(true) },
    );
    expect(ran.stderr).toBe("");
    expect(ran.stdout).toBe("review: running\nurl: https://run/2\n");
    expect(ran.calls.find((call) => call[0] === "api")?.join(" ")).toContain("association: .author_association");
    expect(ran.calls.some((call) => call[0] === "pr" && call[1] === "comment")).toBe(false);
    // --all: a disabled workflow is found by name only with it, so turning the review off reads
    // as runs that never start rather than an error.
    const list = ran.calls.find((call) => call[0] === "run" && call[1] === "list");
    expect(list).toContain("--all");
    expect(ran.calls.filter((call) => call[1] === "view" && call[0] === "run")).toEqual([
      ["run", "view", "2", "--json", "jobs"],
    ]);
  });
});

it("posts the comment the workflow's Review job answers, as its job name", () => {
  const workflow = readFileSync(
    new URL("./testdata/claude-review.yml", import.meta.url),
    "utf8",
  );
  expect(workflow).toContain(`github.event.comment.body == '${REQUEST}'`);
  expect(workflow).toContain(`startsWith(github.event.comment.body, '${REQUEST} ')`);
  expect(workflow).toMatch(/^ {4}name: Review$/m);
  expect(workflow).not.toMatch(/^ {2}pull_request:/m);
  // The run name is how a comment's run is matched to its pull request.
  expect(workflow).toContain(
    `run-name: ${runName("${{ github.event.issue.number || github.event.pull_request.number }}")}`,
  );
});
