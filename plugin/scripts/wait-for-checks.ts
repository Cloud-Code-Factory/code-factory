// Waits for a pull request's checks on its head commit, and refuses to wait on checks that will
// never come (a pull request that conflicts with its base gets no CI run at all):
//
//   sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh wait-for-checks.ts <pr number>
//
//   checks: green | failed | conflicting | not-started | pending
//   failed: <check name> <link>   (one per failed or cancelled check, after `checks: failed`)
//
// Repo-agnostic: it watches whatever checks GitHub reports for the head commit, so every check that
// ran must pass; a skipped one doesn't count against it. Exits:
//   0 green; 1 a check failed or was cancelled; 2 the pull request conflicts with its base (merge
//   it in, push, run this again); 3 no check started for the head commit, or GitHub never worked
//   out whether it merges; 4 checks still pending when it stopped waiting; 5 GitHub couldn't be
//   read; 64 a bad argument.
// WAIT_FOR_CHECKS_INTERVAL_MS (default 10 s) and WAIT_FOR_CHECKS_MAX_POLLS (default 360, an hour)
// set how often and how long it polls.
import { spawnSync } from "node:child_process";

export interface Check {
  name: string;
  /** gh's grouping of a check's state: pass, fail, pending, skipping or cancel. */
  bucket: string;
  link: string;
}

const env = process.env;
const intervalMs = Number(env.WAIT_FOR_CHECKS_INTERVAL_MS ?? 10_000);
const maxPolls = Number(env.WAIT_FOR_CHECKS_MAX_POLLS ?? 360);
/** How many polls GitHub gets to work out mergeability, and to start a check (5 and 2 minutes at 10 s). */
const MERGEABLE_POLLS = 30;
const START_POLLS = 12;
/** Consecutive failed reads of GitHub before giving up. */
const READ_TRIES = 3;

const sleep = (ms: number) => {
  if (ms > 0) Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
};

class ReadError extends Error {}

/** Runs gh, retrying a failed read; `accept` turns its result into a value, or undefined when it failed. */
function read<T>(args: string[], accept: (stdout: string, stderr: string, status: number) => T | undefined): T {
  for (let tries = 0; tries < READ_TRIES; tries++) {
    const result = spawnSync("gh", args, { encoding: "utf8" });
    const value = accept(result.stdout ?? "", result.stderr ?? "", result.status ?? 1);
    if (value !== undefined) return value;
    process.stderr.write(result.stderr ?? "");
    sleep(intervalMs);
  }
  throw new ReadError(`gh ${args.join(" ")} failed ${READ_TRIES} times`);
}

function parse<T>(stdout: string): T | undefined {
  try {
    return JSON.parse(stdout) as T;
  } catch {
    return undefined;
  }
}

function view(pr: string) {
  return read(["pr", "view", pr, "--json", "mergeable,headRefOid"], (stdout, _stderr, status) =>
    status === 0 ? parse<{ mergeable: string; headRefOid: string }>(stdout) : undefined,
  );
}

/** The checks on the head commit. gh exits 8 while some are pending and 1 when one failed, printing the list either way. */
function checks(pr: string): Check[] {
  return read(["pr", "checks", pr, "--json", "name,bucket,link"], (stdout, stderr) => {
    if (stdout.trim() === "" && /no checks reported/i.test(stderr)) return [];
    return parse<Check[]>(stdout);
  });
}

function wait(pr: string): number {
  let pull = view(pr);
  for (let poll = 1; pull.mergeable === "UNKNOWN" && poll < MERGEABLE_POLLS; poll++) {
    sleep(intervalMs);
    pull = view(pr);
  }
  if (pull.mergeable === "CONFLICTING") {
    console.log("checks: conflicting");
    process.stderr.write(`#${pr} conflicts with its base, so no checks will run. Merge the base in, push, and run this again.\n`);
    return 2;
  }
  if (pull.mergeable === "UNKNOWN") {
    console.log("checks: not-started");
    process.stderr.write(`GitHub hasn't worked out whether #${pr} merges cleanly; run this again.\n`);
    return 3;
  }

  const head = pull.headRefOid.slice(0, 8);
  let list = checks(pr);
  for (let poll = 1; list.length === 0; poll++) {
    if (poll >= START_POLLS) {
      console.log("checks: not-started");
      process.stderr.write(`No check started for #${pr}'s head ${head}. Push an empty commit to start one.\n`);
      return 3;
    }
    sleep(intervalMs);
    list = checks(pr);
  }

  for (let poll = 1; list.some((check) => check.bucket === "pending"); poll++) {
    if (poll >= maxPolls) {
      console.log("checks: pending");
      for (const check of list.filter((c) => c.bucket === "pending")) console.log(`pending: ${check.name} ${check.link}`);
      return 4;
    }
    sleep(intervalMs);
    list = checks(pr);
  }

  const failed = list.filter((check) => check.bucket === "fail" || check.bucket === "cancel");
  if (failed.length > 0) {
    console.log("checks: failed");
    for (const check of failed) console.log(`failed: ${check.name} ${check.link}`);
    return 1;
  }
  console.log("checks: green");
  return 0;
}

if (import.meta.main) {
  const pr = process.argv[2];
  if (!pr || !/^\d+$/.test(pr)) {
    process.stderr.write("usage: sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh wait-for-checks.ts <pr number>\n");
    process.exit(64);
  }
  try {
    process.exit(wait(pr));
  } catch (error) {
    if (!(error instanceof ReadError)) throw error;
    process.stderr.write(`wait-for-checks: ${error.message}\n`);
    process.exit(5);
  }
}
