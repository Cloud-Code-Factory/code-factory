import { type BlankTerminal, type Job, mergeFromTerminal, mergeJob } from "./api";
import { useConsole } from "./consoleState";
import { PendingButton } from "./Pending";
import { PullRequestIcon } from "./PullRequestIcon";

// MergeButton is the Merge click, the primary button wherever it shows: it types /code-factory:merge into the job's
// session. Nothing for a job the server says can't be merged (canMerge: its pull request isn't waiting for the click).
export function MergeButton({ job }: { job: Job }) {
  return job.canMerge ? <MergeClick name={job.name} merge={() => mergeJob(job.id)} /> : null;
}

// MergeTerminalButton is Merge in a review terminal's window, which types the same command into its session, with
// the pull request's number. Its tooltip says what the click does to the branch, which here can be anyone's. Nothing while
// the server says it can't be clicked (canMerge: its pull request is open, and its session idle).
export function MergeTerminalButton({ terminal }: { terminal: BlankTerminal }) {
  if (!terminal.canMerge) return null;
  const title = `Squash-merges #${terminal.pullRequest} once it passes the merge gate, then deletes its branch on GitHub, even a long-lived one such as develop`;
  return <MergeClick name={terminal.name} title={title} merge={() => mergeFromTerminal(terminal.id)} />;
}

type Click = { name: string; title?: string; merge: () => Promise<unknown> };

function MergeClick({ name, title, merge }: Click) {
  const { act } = useConsole();
  return (
    <PendingButton className="primary" aria-label={`Merge ${name}`} title={title} busyLabel="Merging…" onClick={() => act(merge)}>
      Merge
    </PendingButton>
  );
}

// PullRequestAnchor links a pull request by its number, behind a pull request icon: grey for a draft, which its name
// says too.
export function PullRequestAnchor({ href, number, draft }: { href: string; number: number; draft?: boolean }) {
  return (
    <a className="pr-link" data-draft={draft || undefined} href={href} target="_blank" rel="noreferrer" aria-label={`Pull request #${number}${draft ? " (draft)" : ""}`}>
      <PullRequestIcon />#{number}
    </a>
  );
}

// PullRequestNumber is a job's pull request by its number, linked where its address is known, behind a pull request icon;
// nothing before it has one.
export function PullRequestNumber({ job }: { job: Job }) {
  if (!job.pr) return null;
  if (job.prUrl) return <PullRequestAnchor href={job.prUrl} number={job.pr} draft={job.prDraft} />;
  return (
    <span className="pr-link" data-draft={job.prDraft || undefined}>
      <PullRequestIcon />
      <span className="visually-hidden">Pull request </span>#{job.pr}
      {job.prDraft && <span className="visually-hidden"> (draft)</span>}
    </span>
  );
}

// JobNote is what happened to a merged job's worktree, or why one ended with nothing to build.
export function JobNote({ job }: { job: Job }) {
  return job.note ? <span> {job.note}</span> : null;
}

// PullRequestLink is a job's pull request, once it has one, and its note.
export function PullRequestLink({ job }: { job: Job }) {
  return (
    <>
      {job.pr ? " " : null}
      <PullRequestNumber job={job} />
      <JobNote job={job} />
    </>
  );
}
