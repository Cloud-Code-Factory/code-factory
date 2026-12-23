// Git checkouts for the tests of scripts that act on the checked-out branch.
import { execFileSync } from "node:child_process";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

/** A new, empty git repo with `branch` checked out. */
export function checkoutOf(branch: string): string {
  const dir = mkdtempSync(join(tmpdir(), "checkout-"));
  execFileSync("git", ["init", "-q", "-b", branch], { cwd: dir });
  return dir;
}

/** The same with one commit, and its HEAD detached from `branch`. */
export function detachedCheckout(branch: string): string {
  const dir = checkoutOf(branch);
  const git = (...args: string[]) => execFileSync("git", args, { cwd: dir });
  git("-c", "user.name=t", "-c", "user.email=t@t.test", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x");
  git("checkout", "-q", "--detach");
  return dir;
}
