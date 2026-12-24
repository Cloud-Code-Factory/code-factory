import { closeBuilt, endJob, type Job } from "./api";
import { errorMessage, PendingButton } from "./Pending";

// NothingToBuildButtons end a job whose session says there is nothing to build: Close closes the issues it says are
// already built, which it names, and is there only when there are any; End job closes none. Both release the job's
// claims. When GitHub refuses part of it the job goes on waiting, and another click does the rest. Nothing for any
// other job.
export function NothingToBuildButtons({
  job,
  onProblem,
  onChange,
}: {
  job: Job;
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}) {
  if (!job.nothingToBuild) return null;
  const run = (call: () => Promise<Job>) => async () => {
    onProblem(null);
    try {
      await call();
    } catch (err: unknown) {
      onProblem(errorMessage(err));
    }
    await onChange();
  };
  const built = job.built ?? [];
  const issues = built.map((n) => `#${n}`).join(", ");
  return (
    <>
      {built.length > 0 && (
        <PendingButton
          className="primary"
          aria-label={`Close ${issues} and end ${job.name}`}
          title={`Closes ${issues} as completed, with a comment saying why, and ends the job`}
          busyLabel="Closing…"
          onClick={run(() => closeBuilt(job.id, built))}
        >
          Close {issues}
        </PendingButton>
      )}
      <PendingButton
        aria-label={`End job ${job.name}`}
        title="Ends the job and closes no issue. Auto leaves them alone until something on them changes"
        busyLabel="Ending…"
        onClick={run(() => endJob(job.id))}
      >
        End job
      </PendingButton>
    </>
  );
}
