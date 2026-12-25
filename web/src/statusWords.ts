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

export function statusWord(status: string): string {
  return statusWords[status] ?? status;
}
