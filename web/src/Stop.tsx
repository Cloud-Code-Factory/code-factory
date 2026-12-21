import { clearFinished, dismissJob, type Job, stopJob, type Window } from "./api";
import { PendingButton } from "./Pending";

// StopButton stops a job: its window goes, its claims are released, its worktree and branch stay.
export function StopButton({
  job,
  onProblem,
  onChange,
}: {
  job: Job;
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}) {
  const stop = async () => {
    onProblem(null);
    try {
      await stopJob(job.id);
    } catch (err: unknown) {
      onProblem(err instanceof Error ? err.message : String(err));
    }
    await onChange();
  };
  return (
    <PendingButton aria-label={`Stop ${job.name}`} busyLabel="Stopping…" onClick={stop}>
      Stop
    </PendingButton>
  );
}

// DismissButton takes a finished job off the Jobs list. Its worktree and branch stay, and it still counts towards the
// failed-jobs pause.
export function DismissButton({
  job,
  onProblem,
  onChange,
}: {
  job: Job;
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}) {
  const dismiss = async () => {
    onProblem(null);
    try {
      await dismissJob(job.id);
    } catch (err: unknown) {
      onProblem(err instanceof Error ? err.message : String(err));
    }
    await onChange();
  };
  return (
    <PendingButton aria-label={`Dismiss ${job.name}`} busyLabel="Dismissing…" onClick={dismiss}>
      Dismiss
    </PendingButton>
  );
}

// ClearFinished dismisses every finished job at once.
export function ClearFinishedButton({
  onProblem,
  onChange,
}: {
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}) {
  const clear = async () => {
    onProblem(null);
    try {
      await clearFinished();
    } catch (err: unknown) {
      onProblem(err instanceof Error ? err.message : String(err));
    }
    await onChange();
  };
  return (
    <PendingButton busyLabel="Clearing…" onClick={clear}>
      Clear finished
    </PendingButton>
  );
}

// UnknownWindows lists the windows in code-factory's tmux session, on the Mac or a worker, that no job owns, each
// with the worker it is on. code-factory never touches them.
export function UnknownWindows({ windows }: { windows: Window[] }) {
  if (windows.length === 0) return null;
  return (
    <section aria-labelledby="other-windows">
      <h2 id="other-windows">Other windows</h2>
      <p>Windows in Code Factory's tmux session that no job owns. Code Factory leaves them alone.</p>
      <ul>
        {windows.map((w) => (
          <li key={`${w.worker ?? ""}:${w.id}`}>
            <span>{w.name}</span> <span>{w.id}</span>
            {w.worker && <span> on {w.worker}</span>}
            {w.dead && <span> exited</span>}
          </li>
        ))}
      </ul>
    </section>
  );
}
