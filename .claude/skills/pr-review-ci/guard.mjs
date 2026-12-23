// The Claude review's guard: a PreToolUse hook the Review job of .github/workflows/claude-review.yml sets for every
// tool call, a subagent's included. Exit 0 leaves the call to the job's --allowedTools; exit 2 refuses it and tells
// Claude why. The action restores .claude/ from the default branch before Claude starts, so a pull request can't
// change this file or rules.mjs. Keep both free of imports from anywhere else in the repo, which it can change.
//
// It fails closed: anything it can't read is refused, and the hook's `onFailure: "block"` covers a crash, a timeout, a
// missing file or a missing node. This file always runs its check (rules.mjs is the part to import), so no way of
// starting it skips the check.
//
// Usage: node guard.mjs <checkout> <pull request number>, with the hook's JSON on standard input.
import { readFileSync, realpathSync } from "node:fs";
import { refusal } from "./rules.mjs";

let why;
try {
  const [checkout, pr] = process.argv.slice(2);
  if (!checkout || !/^[1-9]\d*$/.test(pr ?? "")) throw new Error("it wasn't given a checkout and a pull request number");
  why = refusal(JSON.parse(readFileSync(0, "utf8")), { root: realpathSync(checkout), pr });
} catch (error) {
  why = `the guard couldn't check this call: ${error?.message}`;
}
if (why !== null) {
  process.stderr.write(`Refused by the review's guard (docs/agents/claude-review.md): ${why}\n`);
  process.exitCode = 2;
}
