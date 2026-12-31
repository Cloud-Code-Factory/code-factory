import { clearFinished, dismissJob, type Job, resumeJob, stopJob, type Window } from "./api";
import { useStartWords } from "./cloning";
import { useConsole } from "./consoleState";
import { iconLook, PendingButton } from "./Pending";
import { CloseIcon, ResumeIcon, StopIcon } from "./RowIcons";
import { MachineIcon } from "./MachineIcon";

// StopButton stops a job: its window goes, its claims are released, its worktree and branch stay.
// It is a hand, in the job's window's title bar and on its row in the Terminals view.
export function StopButton({ job }: { job: Job }) {
  const { act } = useConsole();
  return (
    <PendingButton aria-label={`Stop ${job.name}`} busyLabel="Stopping…" onClick={() => act(() => stopJob(job.id))} {...iconLook("Stop")}>
      <StopIcon />
    </PendingButton>
  );
}

// ResumeButton has a failed or stopped job go on in its own session, when it had one (canResume); nothing otherwise.
// icon draws it as an icon, as DismissButton's does, which it sits beside. onResumed runs once the job is working again.
export function ResumeButton({ job, icon = false, onResumed }: { job: Job; icon?: boolean; onResumed?: (job: Job) => void }) {
  const { act } = useConsole();
  const onMac = useStartWords(job.repo, "Resuming…");
  if (!job.canResume) return null;
  return (
    <PendingButton aria-label={`Resume ${job.name}`} busyLabel={job.worker ? "Resuming…" : onMac} onClick={() => act(() => resumeJob(job.id), onResumed)} {...(icon && iconLook("Resume"))}>
      {icon ? <ResumeIcon /> : "Resume"}
    </PendingButton>
  );
}

// DismissButton takes a finished job off the Jobs list. Its worktree and branch stay, and it still counts towards the
// failed-jobs pause. icon draws it as an icon, for the Terminals view's rows; elsewhere it says Dismiss.
export function DismissButton({ job, icon = false }: { job: Job; icon?: boolean }) {
  const { act } = useConsole();
  return (
    <PendingButton aria-label={`Dismiss ${job.name}`} busyLabel="Dismissing…" onClick={() => act(() => dismissJob(job.id))} {...(icon && iconLook("Dismiss"))}>
      {icon ? <CloseIcon /> : "Dismiss"}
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
// with its machine's icon, and its worker's name. code-factory never touches them.
export function UnknownWindows({ windows }: { windows: Window[] }) {
  if (windows.length === 0) return null;
  return (
    <section aria-labelledby="other-windows">
      <h2 id="other-windows">Other windows</h2>
      <p>Windows in Code Factory's tmux session that no job owns. Code Factory leaves them alone.</p>
      <ul>
        {windows.map((w) => (
          <li key={`${w.worker ?? ""}:${w.id}`}>
            <span className="other-name" title={w.name}>
              <MachineIcon worker={w.worker} />
              {w.name}
            </span>{" "}
            <span>{w.id}</span>
            {w.worker && <span> on {w.worker}</span>}
            {w.dead && <span> exited</span>}
          </li>
        ))}
      </ul>
    </section>
  );
}
