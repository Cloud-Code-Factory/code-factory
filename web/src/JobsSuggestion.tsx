import type { JobSuggestion } from "./api";
import { PendingButton } from "./Pending";

// JobsSuggestion is the change of a worker's implementers at once that the jobs run there suggest, to accept or dismiss.
// Both resolve whether it was done; it then goes, and onGone takes the focus its buttons had.
export function JobsSuggestion({
  machine,
  suggestion,
  onAccept,
  onDismiss,
  onGone,
}: {
  machine: string;
  suggestion: JobSuggestion;
  onAccept: (implementers: number) => Promise<boolean>;
  onDismiss: (implementers: number) => Promise<boolean>;
  onGone: () => void;
}) {
  const { implementers, peak, memoryPaused } = suggestion;
  const number = `${implementers} ${implementers === 1 ? "implementer" : "implementers"}`;
  const then = (what: (implementers: number) => Promise<boolean>) => async () => {
    if (await what(implementers)) onGone();
  };
  return (
    <div role="group" aria-label={`Suggested for ${machine}`} className="jobs-suggestion">
      <span className="machine-text">
        {memoryPaused ? "It was memory-paused while jobs ran" : `Memory peaked at ${peak}%`}: try {number}.
      </span>
      <PendingButton busyLabel="Saving…" onClick={then(onAccept)}>
        Use {number}
      </PendingButton>
      <PendingButton busyLabel="Dismissing…" onClick={then(onDismiss)}>
        Dismiss
      </PendingButton>
    </div>
  );
}
