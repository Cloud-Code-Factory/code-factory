import type { ReactNode } from "react";
import { type BlankTerminal, type Job, type NeedsYou, pullUrl } from "./api";
import { IssueLinks } from "./IssueLink";
import { PullRequestAnchor } from "./Merge";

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
  "nothing-to-build": "nothing to build",
};

export function statusWord(status: string): string {
  return statusWords[status] ?? status;
}

// waitKey is the key of the window of what waits on you: a job's id, or a blank terminal's key (Terminals.tsx's blankKey).
export const waitKey = (n: NeedsYou): string => (n.terminal ? `term:${n.terminal}` : (n.job ?? ""));

// NeedsYouPanel is every job and Claude terminal waiting on you, with why; Show window brings its window forward, and
// actions adds a job's other buttons (Merge, or Close and End job).
export function NeedsYouPanel({
  items,
  jobs,
  terminals,
  onOpen,
  actions,
}: {
  items: NeedsYou[];
  jobs: Job[];
  terminals: BlankTerminal[];
  onOpen: (key: string) => void;
  actions?: (j: Job) => ReactNode;
}) {
  if (items.length === 0) return null;
  return (
    <section aria-labelledby="needs-you">
      <h2 id="needs-you">Needs you</h2>
      <ul>
        {items.map((n) => {
          const key = waitKey(n);
          const j = jobs.find((x) => x.id === n.job);
          const t = terminals.find((x) => x.id === n.terminal);
          const numbers = j?.numbers ?? (t?.issue ? [t.issue] : []);
          return (
            <li key={key}>
              <span>{n.name}</span>{" "}
              {numbers.length > 0 && (
                <>
                  <span>
                    <IssueLinks repo={n.repo} numbers={numbers} />
                  </span>{" "}
                </>
              )}
              {t?.pullRequest && (
                <>
                  <PullRequestAnchor href={pullUrl(n.repo, t.pullRequest)} number={t.pullRequest} />{" "}
                </>
              )}
              <span>{n.repo}</span> <span>{n.why}</span>
              {n.note && <span> {n.note}</span>}
              {(j || t) && (
                <button type="button" aria-label={`Show window ${n.name}`} onClick={() => onOpen(key)}>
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
