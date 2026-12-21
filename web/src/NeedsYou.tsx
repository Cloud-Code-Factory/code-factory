import type { ReactNode } from "react";
import type { Job, NeedsYou } from "./api";
import { IssueLinks } from "./IssueLink";

// What the page calls each job status.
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
};

export function statusWord(status: string): string {
  return statusWords[status] ?? status;
}

// NeedsYouPanel is every job waiting on you, with why; Show window brings its window forward, and actions adds the job's other
// buttons (Merge).
export function NeedsYouPanel({
  items,
  jobs,
  onOpen,
  actions,
}: {
  items: NeedsYou[];
  jobs: Job[];
  onOpen: (j: Job) => void;
  actions?: (j: Job) => ReactNode;
}) {
  if (items.length === 0) return null;
  return (
    <section aria-labelledby="needs-you">
      <h2 id="needs-you">Needs you</h2>
      <ul>
        {items.map((n) => {
          const j = jobs.find((x) => x.id === n.job);
          return (
            <li key={n.job}>
              <span>{n.name}</span>{" "}
              {j && (
                <>
                  <span>
                    <IssueLinks repo={n.repo} numbers={j.numbers} />
                  </span>{" "}
                </>
              )}
              <span>{n.repo}</span> <span>{n.why}</span>
              {n.note && <span> {n.note}</span>}
              {j && (
                <button type="button" aria-label={`Show window ${n.name}`} onClick={() => onOpen(j)}>
                  Show window
                </button>
              )}
              {j && actions?.(j)}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
