// What the console, and the wall display, call each job status.
const statusWords: Record<string, string> = {
  working: "working",
  "needs-you": "needs you",
  "turn-ended": "turn ended",
  failed: "failed",
  stopped: "stopped",
  "pr-open": "PR open",
  "awaiting-merge": "awaiting merge",
  merging: "merging",
  merged: "merged",
  "merge-stuck": "merge stuck",
  stalled: "stalled",
  "nothing-to-build": "nothing to build",
};

// What is said in place of a job's status while its worker can't be reached.
export const WORKER_UNREACHABLE = "worker unreachable";

export function statusWord(status: string): string {
  return statusWords[status] ?? status;
}
