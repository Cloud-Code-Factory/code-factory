import { useContext } from "react";
import { type OpenPullRequest, pullUrl } from "./api";
import { statusWord } from "./NeedsYou";
import { PendingButton } from "./Pending";
import { SectionHeading } from "./QueueSections";
import { TerminalAllowed } from "./Terminal";

// OpenPullRequestsSection is a repo's open pull requests under their collapsible heading, shown (the filter's matches)
// of prs, and why they couldn't be read, if they couldn't; nothing when there are none.
export function OpenPullRequestsSection({
  repo,
  id,
  prs,
  error,
  shown,
  open,
  onToggle,
  filtering,
  onReview,
  onShowTerminal,
  onShowJob,
}: {
  repo: string;
  id: string;
  prs: OpenPullRequest[];
  error?: string;
  shown: OpenPullRequest[];
  open: boolean;
  onToggle: () => void;
  filtering: boolean;
  onReview: (repo: string, pullRequest: number) => Promise<void>;
  onShowTerminal: (id: string) => void;
  onShowJob: (id: string) => void;
}) {
  return (
    <>
      {error && <p role="status">Couldn't read the open pull requests: {error}</p>}
      {prs.length > 0 && (
        <SectionHeading id={`${id}-pulls`} name="Open pull requests" open={open} onToggle={onToggle} shown={shown.length} total={prs.length} filtering={filtering} />
      )}
      {prs.length > 0 &&
        open &&
        (shown.length === 0 ? (
          <p id={`${id}-pulls`}>No match.</p>
        ) : (
          <ul aria-label="Open pull requests" id={`${id}-pulls`} className="section-scroll">
            {shown.map((pr) => (
              <PullRequestRow key={pr.number} repo={repo} pr={pr} onReview={onReview} onShowTerminal={onShowTerminal} onShowJob={onShowJob} />
            ))}
          </ul>
        ))}
    </>
  );
}

const REVIEW: Record<NonNullable<OpenPullRequest["review"]>, string> = {
  approved: "approved",
  "changes-requested": "changes requested",
};

// PullRequestRow is one open pull request: its link and title, who opened it and its marks (a draft, a fork's, its
// checks, its review; none for what it hasn't got), then its buttons: Open its job while a running job has it, and
// otherwise Review, or Open its terminal while its review terminal is open, with "needs you" beside it while that waits on
// you. A fork's has no Review, and a device that may not open terminals neither of those two.
function PullRequestRow({
  repo,
  pr,
  onReview,
  onShowTerminal,
  onShowJob,
}: {
  repo: string;
  pr: OpenPullRequest;
  onReview: (repo: string, pullRequest: number) => Promise<void>;
  onShowTerminal: (id: string) => void;
  onShowJob: (id: string) => void;
}) {
  const terminals = useContext(TerminalAllowed);
  const { job, terminal } = pr;
  return (
    <li>
      <div>
        <span>
          <a href={pullUrl(repo, pr.number)} target="_blank" rel="noreferrer">
            #{pr.number}
          </a>
        </span>
        <span>{pr.title}</span>
        <p className="pr-facts">
          {pr.author && <span>{pr.author}</span>}
          {pr.draft && <Mark is="draft">draft</Mark>}
          {pr.fork && <Mark is="fork">fork</Mark>}
          {pr.checks && <Mark is={pr.checks}>checks {pr.checks}</Mark>}
          {pr.review && <Mark is={pr.review}>{REVIEW[pr.review]}</Mark>}
        </p>
      </div>
      {job && (
        <button type="button" aria-label={`Open its job #${pr.number}`} onClick={() => onShowJob(job)}>
          Open its job
        </button>
      )}
      {pr.needsYou && <span data-status="needs-you">{statusWord("needs-you")}</span>}
      {terminals && terminal && (
        <button type="button" aria-label={`Open its terminal #${pr.number}`} onClick={() => onShowTerminal(terminal)}>
          Open its terminal
        </button>
      )}
      {terminals && !terminal && !job && !pr.fork && (
        <PendingButton aria-label={`Review #${pr.number}`} busyLabel="Opening…" onClick={() => onReview(repo, pr.number)}>
          Review
        </PendingButton>
      )}
    </li>
  );
}

function Mark({ is, children }: { is: string; children: React.ReactNode }) {
  return (
    <span className="pr-mark" data-mark={is}>
      {children}
    </span>
  );
}
