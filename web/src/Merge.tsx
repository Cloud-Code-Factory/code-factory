import { type BlankTerminal, type Job, mergeFromTerminal, mergeJob } from "./api";
import { PendingButton } from "./Pending";
import { PullRequestIcon } from "./PullRequestIcon";

interface Reports {
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}

// MergeButton is the Merge click, the primary button wherever it shows: it types /code-factory:merge into the job's
// session. Nothing for a job the server says can't be merged (canMerge: its pull request isn't waiting for the click).
export function MergeButton({ job, ...reports }: { job: Job } & Reports) {
  return job.canMerge ? <MergeClick name={job.name} merge={() => mergeJob(job.id)} {...reports} /> : null;
}

// MergeTerminalButton is Merge in a review terminal's window, which types the same command into its session, with
// the pull request's number. Its tooltip says what the click does to the branch, which here can be anyone's. Nothing while
// the server says it can't be clicked (canMerge: its pull request is open, and its session idle).
export function MergeTerminalButton({ terminal, ...reports }: { terminal: BlankTerminal } & Reports) {
  if (!terminal.canMerge) return null;
  const title = `Squash-merges #${terminal.pullRequest} once it passes the merge gate, then deletes its branch on GitHub, even a long-lived one such as develop`;
  return <MergeClick name={terminal.name} title={title} merge={() => mergeFromTerminal(terminal.id)} {...reports} />;
}

type Click = { name: string; title?: string; merge: () => Promise<unknown> };

function MergeClick({ name, title, merge, onProblem, onChange }: Click & Reports) {
  const click = async () => {
    onProblem(null);
    try {
      await merge();
    } catch (err: unknown) {
      onProblem(err instanceof Error ? err.message : String(err));
    }
    await onChange();
  };
  return (
    <PendingButton className="primary" aria-label={`Merge ${name}`} title={title} busyLabel="Merging…" onClick={click}>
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
