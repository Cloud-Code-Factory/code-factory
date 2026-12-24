import { type Job, mergeJob } from "./api";
import { PendingButton } from "./Pending";
import { PullRequestIcon } from "./PullRequestIcon";

// MergeButton is the Merge click, the primary button wherever it shows: it types /code-factory:merge into the job's
// session. Nothing for a job the server says can't be merged (canMerge: its pull request isn't waiting for the click).
export function MergeButton({
  job,
  onProblem,
  onChange,
}: {
  job: Job;
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}) {
  if (!job.canMerge) return null;
  const merge = async () => {
    onProblem(null);
    try {
      await mergeJob(job.id);
    } catch (err: unknown) {
      onProblem(err instanceof Error ? err.message : String(err));
    }
    await onChange();
  };
  return (
    <PendingButton className="primary" aria-label={`Merge ${job.name}`} busyLabel="Merging…" onClick={merge}>
      Merge
    </PendingButton>
  );
}

// PullRequestAnchor links a pull request by its number, behind a pull request icon.
export function PullRequestAnchor({ href, number }: { href: string; number: number }) {
  return (
    <a className="pr-link" href={href} target="_blank" rel="noreferrer" aria-label={`Pull request #${number}`}>
      <PullRequestIcon />#{number}
    </a>
  );
}

// PullRequestLink links a job's pull request, once it has one, behind a pull request icon, and says what happened to
// its worktree after the merge. A job with none shows its note alone (it ended with nothing to build, and why).
export function PullRequestLink({ job }: { job: Job }) {
  if (!job.pr) return job.note ? <span> {job.note}</span> : null;
  return (
    <>
      {" "}
      {job.prUrl ? (
        <PullRequestAnchor href={job.prUrl} number={job.pr} />
      ) : (
        <span className="pr-link">
          <PullRequestIcon />
          <span className="visually-hidden">Pull request </span>#{job.pr}
        </span>
      )}
      {job.note && <span> {job.note}</span>}
    </>
  );
}
