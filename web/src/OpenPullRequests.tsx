import { type OpenPullRequest, pullUrl } from "./api";
import { SectionHeading } from "./QueueSections";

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
              <PullRequestRow key={pr.number} repo={repo} pr={pr} onShowJob={onShowJob} />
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
// checks, its review; none for what it hasn't got), then its buttons: Open its job while a running job has it.
function PullRequestRow({ repo, pr, onShowJob }: { repo: string; pr: OpenPullRequest; onShowJob: (id: string) => void }) {
  const job = pr.job;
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
          <span>{pr.author}</span>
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
