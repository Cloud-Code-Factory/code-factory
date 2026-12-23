// The one check merge-gate.ts and merge-pr.ts share: is this pull request the checked-out branch's
// own, in the repo itself? A session judges and merges only its own work, so both refuse any other
// before they read or change anything else (docs/agents/trust.md).
import { spawnSync } from "node:child_process";

/** The `gh pr view --json` fields the check needs. */
export const OWN_FIELDS = "isCrossRepository,headRefName";

export interface PullRequestHead {
  isCrossRepository: boolean;
  headRefName: string;
}

/** What both scripts exit with when they refuse a pull request. */
export const NOT_OWN_EXIT = 5;

/** The checked-out branch, or undefined with a detached HEAD or outside a git checkout. */
function checkedOutBranch(): string | undefined {
  const branch = spawnSync("git", ["branch", "--show-current"], { encoding: "utf8" });
  return (branch.status === 0 && branch.stdout.trim()) || undefined;
}

/** Why pull request `pr` isn't the checked-out branch's own, or undefined when it is. */
export function notOwn(pr: string, head: PullRequestHead): string | undefined {
  const refusal = `#${pr} isn't this branch's pull request`;
  const branch = checkedOutBranch();
  if (branch === undefined) return `${refusal}: no branch is checked out here (a detached HEAD, or no git checkout).`;
  // A fork's branch name is a stranger's text, so it is never printed.
  if (head.isCrossRepository !== false) return `${refusal}: it comes from a fork, not from ${branch} in this repo.`;
  if (head.headRefName !== branch) return `${refusal}: it is from ${head.headRefName}, and ${branch} is checked out.`;
  return undefined;
}
