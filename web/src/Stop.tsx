import { clearFinished, dismissJob, type Job, stopJob, type Window } from "./api";
import { useConsole } from "./consoleState";
import { PendingButton } from "./Pending";

// StopButton stops a job: its window goes, its claims are released, its worktree and branch stay.
export function StopButton({ job }: { job: Job }) {
  const { act } = useConsole();
  return (
    <PendingButton aria-label={`Stop ${job.name}`} busyLabel="Stopping…" onClick={() => act(() => stopJob(job.id))}>
      Stop
    </PendingButton>
  );
}

// DismissButton takes a finished job off the Jobs list. Its worktree and branch stay, and it still counts towards the
// failed-jobs pause.
export function DismissButton({ job }: { job: Job }) {
  const { act } = useConsole();
  return (
    <PendingButton aria-label={`Dismiss ${job.name}`} busyLabel="Dismissing…" onClick={() => act(() => dismissJob(job.id))}>
      Dismiss
    </PendingButton>
  );
}

// ClearFinished dismisses every finished job at once.
export function ClearFinishedButton() {
  const { act } = useConsole();
  return (
    <PendingButton busyLabel="Clearing…" onClick={() => act(clearFinished)}>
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
