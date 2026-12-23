import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath, pathToFileURL } from "node:url";

import { describe, expect, it } from "vitest";

import {
  commitsAfter,
  currentSummary,
  latestSummary,
  poll,
  readReview,
  REVIEWERS,
  VERDICTS,
  type Comment,
  type Commit,
  type ReviewDeps,
} from "./claude-review.ts";
import { runWithFakeGh } from "./testdata/run-with-fake-gh.ts";

const summary = (over: Partial<Comment> = {}): Comment => ({
  author: "claude[bot]",
  association: "NONE",
  createdAt: "2026-12-10T12:00:00Z",
  body: `${VERDICTS["changes-needed"]}\n\n## Correctness\n\n- …\n\n<sub>Reviewed at \`aaa1111\`.</sub>`,
  url: "https://github.com/acme/widgets/pull/1#issuecomment-1",
  ...over,
});

/** Fakes for a PR whose comments are each of `looks` in turn, one per look. */
function fakes(looks: (Comment[] | null)[], commits: Commit[] | null = []) {
  const calls = { sleeps: 0, lines: [] as string[], errors: [] as string[] };
  let look = 0;
  const deps: ReviewDeps = {
    comments: () => looks[Math.min(look++, looks.length - 1)]!,
    commits: () => commits,
    sleep: () => {
      calls.sleeps++;
    },
    log: (line) => calls.lines.push(line),
    warn: (line) => calls.errors.push(line),
  };
  return { deps, calls };
}

describe("readReview", () => {
  it("polls for five minutes, then prints `verdict: none` and exits 0", () => {
    expect(poll.intervalMs * poll.attempts).toBe(5 * 60 * 1000);
    const { deps, calls } = fakes([[]]);
    expect(readReview(deps)).toBe(0);
    expect(calls.sleeps).toBe(poll.attempts);
    expect(calls.lines[0]).toBe("verdict: none");
  });

  it("reports a ⚠️ summary already posted without waiting", () => {
    const { deps, calls } = fakes(
      [[summary()]],
      [{ oid: "aaa1111", committedDate: "2026-12-10T11:00:00Z" }],
    );
    expect(readReview(deps)).toBe(0);
    expect(calls.sleeps).toBe(0);
    expect(calls.lines).toEqual(["verdict: changes-needed", `url: ${summary().url}`, "stale: no"]);
  });

  it("waits for a ✅ summary still to come", () => {
    const ready = summary({ body: `${VERDICTS.ready}\n\n<sub>Reviewed at \`aaa1111\`.</sub>` });
    const { deps, calls } = fakes(
      [[], [], [ready]],
      [{ oid: "aaa1111", committedDate: "2026-12-10T11:00:00Z" }],
    );
    expect(readReview(deps)).toBe(0);
    expect(calls.sleeps).toBe(2);
    expect(calls.lines[0]).toBe("verdict: ready");
  });

  it("takes the newest summary, whatever order the comments come in", () => {
    const older = summary({ body: `${VERDICTS.ready}\n…`, url: "older" });
    const newer = summary({ createdAt: "2026-12-10T13:00:00Z", url: "newer" });
    const { deps, calls } = fakes([[newer, older]]);
    readReview(deps);
    expect(calls.lines.slice(0, 2)).toEqual(["verdict: changes-needed", "url: newer"]);
  });

  it("reads a summary posted with the workflow's own token, or as the Claude GitHub App", () => {
    for (const author of ["github-actions[bot]", "claude[bot]"]) {
      // What GitHub says the bot is to the repo doesn't matter.
      for (const association of ["NONE", "CONTRIBUTOR"]) {
        expect(latestSummary([summary({ author, association })])?.verdict, author).toBe("changes-needed");
      }
    }
  });

  it("ignores a verdict from any other login, a trusted author's or a lookalike's", () => {
    for (const author of ["chanan", "github-actions", "claude", "dependabot[bot]", "my-github-actions[bot]", ""]) {
      expect(latestSummary([summary({ author, association: "OWNER" })]), author).toBeUndefined();
    }
  });

  it("ignores a person's verdict, and the bot's replies that aren't one", () => {
    const person = summary({ author: "chanan", createdAt: "2026-12-10T14:00:00Z" });
    const reply = summary({
      body: "The helper moved to app/lib.",
      createdAt: "2026-12-10T15:00:00Z",
    });
    const { deps, calls } = fakes([[person, reply]]);
    expect(readReview(deps)).toBe(0);
    expect(calls.lines[0]).toBe("verdict: none");
  });

  it("calls the summary stale when the PR's head moved past the commit its footer names", () => {
    const { deps, calls } = fakes(
      [[summary()]],
      [
        { oid: "aaa1111", committedDate: "2026-12-10T11:00:00Z" },
        { oid: "bbb2222", committedDate: "2026-12-10T11:30:00Z" },
      ],
    );
    expect(readReview(deps)).toBe(0);
    expect(calls.lines[2]).toMatch(/^stale: yes, 1 commit after it/);
    expect(calls.lines[2]).toContain("@claude review");
  });

  it("keeps waiting past a stale summary for the fresh one a re-ready starts", () => {
    const fresh = summary({
      body: `${VERDICTS.ready}\n\n<sub>Reviewed at \`bbb2222\`.</sub>`,
      createdAt: "2026-12-10T13:00:00Z",
      url: "fresh",
    });
    const { deps, calls } = fakes(
      [[summary()], [summary(), fresh]],
      [
        { oid: "aaa1111", committedDate: "2026-12-10T11:00:00Z" },
        { oid: "bbb2222", committedDate: "2026-12-10T11:30:00Z" },
      ],
    );
    expect(readReview(deps)).toBe(0);
    expect(calls.sleeps).toBe(1);
    expect(calls.lines).toEqual(["verdict: ready", "url: fresh", "stale: no"]);
  });

  it("exits 3 when GitHub can't be read, never passing that off as no review", () => {
    const noComments = fakes([null]);
    expect(readReview(noComments.deps)).toBe(3);
    expect(noComments.calls.lines).toEqual([]);
    expect(noComments.calls.errors[0]).toMatch(/couldn't read the pull request's comments/);
    expect(readReview(fakes([[summary()]], null).deps)).toBe(3);
  });
});

describe("latestSummary", () => {
  it("reads the verdict in bold, after a blank line, in any case, or without its emoji", () => {
    const verdictOf = (body: string) => latestSummary([summary({ body })])?.verdict;
    expect(verdictOf("**⚠️ Changes needed**\n…")).toBe("changes-needed");
    expect(verdictOf("\n✅ Ready to approve\n…")).toBe("ready");
    expect(verdictOf("✅ Ready To Approve\r\n…")).toBe("ready");
    expect(verdictOf("Changes needed\n…")).toBe("changes-needed");
    expect(verdictOf("Changes needed on the helper\n…")).toBeUndefined();
  });
});

describe("currentSummary", () => {
  const commits: Commit[] = [
    { oid: "aaa1111", committedDate: "2026-12-10T10:00:00Z" },
    { oid: "bbb2222", committedDate: "2026-12-10T11:00:00Z" },
  ];
  const at = (sha: string, createdAt: string) =>
    summary({ url: sha, createdAt, body: `${VERDICTS.ready}\n\nReviewed at \`${sha}\`` });

  it("is the newest that covers the head, or else the newest", () => {
    const head = at("bbb2222", "2026-12-10T12:00:00Z");
    const older = at("aaa1111", "2026-12-10T13:00:00Z");
    expect(currentSummary([head, older], commits)?.url).toBe("bbb2222");
    expect(currentSummary([older], commits)?.url).toBe("aaa1111");
    expect(currentSummary([], commits)).toBeUndefined();
  });
});

describe("commitsAfter", () => {
  const commits: Commit[] = [
    { oid: "aaa11110000", committedDate: "2026-12-10T11:00:00Z" },
    { oid: "bbb22220000", committedDate: "2026-12-10T11:30:00Z" },
    { oid: "ccc33330000", committedDate: "2026-12-10T12:30:00Z" },
  ];
  const at = { verdict: "ready", createdAt: "2026-12-10T12:00:00Z", url: "" } as const;

  it("counts the commits after the reviewed head, a short sha included", () => {
    expect(commitsAfter({ ...at, reviewedSha: "aaa1111" }, commits)).toEqual(commits.slice(1));
    expect(commitsAfter({ ...at, reviewedSha: "ccc3333" }, commits)).toEqual([]);
    expect(commitsAfter({ ...at, reviewedSha: "bbb2222" }, commits)).toEqual(commits.slice(2));
  });

  it("counts every commit when the reviewed head is gone (a force push)", () => {
    expect(commitsAfter({ ...at, reviewedSha: "fff0000" }, commits)).toEqual(commits);
  });

  it("falls back to commit dates for a summary that names no head", () => {
    expect(commitsAfter(at, commits)).toEqual([commits[2]]);
  });
});

describe("the command", () => {
  const script = fileURLToPath(new URL("./claude-review.ts", import.meta.url));

  it("loads in plain Node, whose type stripping refuses what vitest's transform accepts", () => {
    const loaded = spawnSync(
      process.execPath,
      ["--input-type=module", "-e", `await import(${JSON.stringify(pathToFileURL(script).href)})`],
      { encoding: "utf8" },
    );
    expect(loaded.stderr).toBe("");
    expect(loaded.status).toBe(0);
  });

  it("reads the summary past more than 1 MiB of comments", () => {
    const long = summary({ author: "mallory", body: "x".repeat(2 * 1024 * 1024) });
    const ran = runWithFakeGh(
      script,
      {
        "api --paginate": [{ stdout: [long, summary()].map((c) => JSON.stringify(c)).join("\n") }],
        "pr view": [{ stdout: JSON.stringify({ oid: "aaa11110000", committedDate: "2026-12-10T11:00:00Z" }) }],
      },
      { args: ["7"] },
    );
    expect(ran.stdout).toContain("verdict: changes-needed");
    expect(ran.status).toBe(0);
  });

  it("exits 2 with its usage on a missing or non-numeric argument", () => {
    for (const args of [[], ["not-a-number"]]) {
      const run = spawnSync(process.execPath, [script, ...args], { encoding: "utf8" });
      expect(run.status).toBe(2);
      expect(run.stderr).toContain("usage:");
    }
  });
});

it("matches the summary the pr-review-ci skill posts: its verdict lines and its footer", () => {
  const skill = readFileSync(new URL("./testdata/pr-review-ci.SKILL.md", import.meta.url), "utf8");
  for (const verdict of Object.values(VERDICTS)) expect(skill).toContain(verdict);
  expect(skill).toContain("Reviewed at `<head sha>`");
  expect(skill).toContain(REVIEWERS[0]);
});

it("matches this repo's own pr-review-ci skill too, which testdata's copy no longer is", () => {
  const skill = readFileSync(new URL("../../.claude/skills/pr-review-ci/SKILL.md", import.meta.url), "utf8");
  for (const verdict of Object.values(VERDICTS)) expect(skill).toContain(`\`${verdict}\``);
  expect(skill).toContain("Reviewed at `<COMMIT>`");
  expect(skill).toContain(REVIEWERS[1]);
});
