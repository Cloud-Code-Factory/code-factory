import { useContext, useState } from "react";
import { type OpenPullRequest, pullUrl } from "./api";
import { statusWord } from "./statusWords";
import { PendingButton } from "./Pending";
import { SectionHeading } from "./QueueSections";
import { TerminalAllowed } from "./Terminal";

// The repos whose list shows only Mine, kept in this browser under one versioned key, as the repos toggled by hand are
// (RepoPanel); a repo left out shows All. A browser that keeps nothing switches for the visit only.
const KEY = "code-factory.pulls-mine.v1";

function loadMine(): Record<string, boolean> {
  try {
    const v: unknown = JSON.parse(window.localStorage.getItem(KEY) ?? "{}");
    return v && typeof v === "object" ? (v as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

// useMine is whether a repo's list shows only Mine, with its setter.
export function useMine(repo: string): [boolean, (v: boolean) => void] {
  const [mine, setMine] = useState(() => loadMine()[repo] === true);
  const set = (next: boolean) => {
    setMine(next);
    try {
      window.localStorage.setItem(KEY, JSON.stringify({ ...loadMine(), [repo]: next }));
    } catch {
      /* not kept: this visit's choice still holds */
    }
  };
  return [mine, set];
}

// underMine is whether Mine lists pr: it is yours, or it is listed only for its open review terminal while the list isn't
// read (it has no title then), so that whose it is isn't known and its terminal must stay in reach.
export const underMine = (pr: OpenPullRequest): boolean => pr.mine === true || !pr.title;

// OpenPullRequestsSection is a repo's open pull requests under their collapsible heading, with the All / Mine switch,
// shown (those the switch and the filter leave) of prs, and why they couldn't be read, if they couldn't; nothing when
// there are none.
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
  mine,
  onMine,
  onShowJob,
}: {
  repo: string;
  id: string;
  prs: OpenPullRequest[];
  error?: string;
  shown: OpenPullRequest[];
  open: boolean;
  onToggle: () => void;
  onReview: (repo: string, pullRequest: number, fix: boolean) => Promise<void>;
  onShowTerminal: (id: string) => void;
  filtering: boolean; // by the panel's filter
  mine: boolean; // only Mine
  onMine: (mine: boolean) => void;
  onShowJob: (id: string) => void;
}) {
  return (
    <>
      {error && <p role="status">Couldn't read the open pull requests: {error}</p>}
      {prs.length > 0 && (
        <SectionHeading id={`${id}-pulls`} name="Open pull requests" open={open} onToggle={onToggle} shown={shown.length} total={prs.length} filtering={filtering || mine} />
      )}
      {prs.length > 0 && open && (
        <div role="group" aria-label="Which pull requests" className="pr-switch">
          <button type="button" aria-pressed={!mine} onClick={() => onMine(false)}>
            All
          </button>
          <button type="button" aria-pressed={mine} onClick={() => onMine(true)}>
            Mine
          </button>
        </div>
      )}
      {prs.length > 0 &&
        open &&
        (shown.length === 0 ? (
          <p id={`${id}-pulls`}>{mine && !prs.some(underMine) ? "None of these are yours." : "No match."}</p>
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
// otherwise Review and Review & fix, or Open its terminal while its review terminal is open, with "needs you" beside it while that waits on
// you. A fork's has no Review & fix, and a device that may not open terminals none of those three.
function PullRequestRow({
  repo,
  pr,
  onReview,
  onShowTerminal,
  onShowJob,
}: {
  repo: string;
  pr: OpenPullRequest;
  onReview: (repo: string, pullRequest: number, fix: boolean) => Promise<void>;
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
      {terminals && !terminal && !job && (
        <span className="pr-review">
          <PendingButton
            aria-label={`Review #${pr.number}`}
            busyLabel="Opening…"
            title="Claude reviews it and reports in a terminal. It changes and pushes nothing"
            onClick={() => onReview(repo, pr.number, false)}
          >
            Review
          </PendingButton>
          {!pr.fork && (
            <PendingButton
              aria-label={`Review & fix #${pr.number}`}
              busyLabel="Opening…"
              title="Claude reviews it, fixes what it finds, and pushes the fixes to its branch"
              onClick={() => onReview(repo, pr.number, true)}
            >
              Review &amp; fix
            </PendingButton>
          )}
        </span>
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
