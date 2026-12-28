// Squash-merges a pull request at the head the merge gate checked, then deletes its branch:
//
//   sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh merge-pr.ts <pr number> <head sha from merge-gate.ts>
//
//   merged: <url> | no
//   branch: deleted | already-gone | kept
//
// It acts only on the checked-out branch's own pull request, in the repo itself. Any other (a
// fork's, another branch's, or any at all with no branch checked out), merged already or not, it
// refuses first, with the reason on stderr: nothing is merged or deleted (own-pull-request.ts).
//
// `--match-head-commit` makes GitHub refuse the merge if a push landed after the gate read the head.
// It never passes `gh pr merge --delete-branch`: in a worktree that tries to check out the base,
// which another worktree holds, and fails after the merge. It deletes the branch on GitHub instead
// (a repo that deletes merged branches itself leaves nothing to delete). An already merged pull
// request is not merged again; only its branch is deleted.
//
// Exits 0 merged (with the branch deleted or already gone), 1 GitHub refused or didn't finish the
// merge (its reason on stderr), 2 merged but the branch couldn't be deleted, 3 GitHub couldn't be
// read, 5 it isn't this branch's pull request, 64 a bad argument.
import { spawnSync } from "node:child_process";

import { NOT_OWN_EXIT, notOwn, OWN_FIELDS, type PullRequestHead } from "./own-pull-request.ts";

interface View extends PullRequestHead {
  state: string;
  url: string;
}

function gh(args: string[]) {
  return spawnSync("gh", args, { encoding: "utf8" });
}

function view(pr: string): View | null {
  const result = gh(["pr", "view", pr, "--json", `state,url,${OWN_FIELDS}`]);
  if (result.status !== 0) return null;
  try {
    return JSON.parse(result.stdout) as View;
  } catch {
    return null;
  }
}

function main(pr: string | undefined, head: string | undefined): number {
  if (!pr || !/^\d+$/.test(pr) || !head || !/^[0-9a-f]{7,40}$/.test(head)) {
    process.stderr.write("usage: sh ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh merge-pr.ts <pr number> <head sha>\n");
    return 64;
  }
  let pull = view(pr);
  if (pull === null) {
    process.stderr.write(`merge-pr: couldn't read #${pr}.\n`);
    return 3;
  }
  const refusal = notOwn(pr, pull);
  if (refusal !== undefined) {
    process.stderr.write(`merge-pr: ${refusal}\n`);
    return NOT_OWN_EXIT;
  }
  const branch = pull.headRefName; // the one just checked, so the only one ever deleted
  if (pull.state !== "MERGED") {
    const merged = gh(["pr", "merge", pr, "--squash", "--match-head-commit", head]);
    pull = merged.status === 0 ? view(pr) : pull;
    if (merged.status !== 0 || pull?.state !== "MERGED") {
      console.log("merged: no");
      console.log("branch: kept");
      process.stderr.write(merged.stderr || `merge-pr: #${pr} isn't merged yet.\n`);
      return 1;
    }
  }
  console.log(`merged: ${pull.url}`);

  const deleted = gh(["api", `repos/{owner}/{repo}/git/refs/heads/${branch}`, "-X", "DELETE"]);
  if (deleted.status === 0) {
    console.log("branch: deleted");
    return 0;
  }
  if (/Reference does not exist|HTTP 404|HTTP 422/.test(deleted.stderr)) {
    console.log("branch: already-gone");
    return 0;
  }
  console.log("branch: kept");
  process.stderr.write(deleted.stderr);
  return 2;
}

if (import.meta.main) process.exit(main(process.argv[2], process.argv[3]));
