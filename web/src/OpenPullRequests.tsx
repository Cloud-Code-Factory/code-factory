import { useContext } from "react";
import { type OpenPullRequest, pullUrl } from "./api";
import { useStartWords } from "./cloning";
import { MineSwitch, noneShown } from "./Mine";
import { statusWord } from "./statusWords";
import { PendingButton } from "./Pending";
import { SectionHeading } from "./QueueSections";
import { WindowButton } from "./RowIcons";
import { TerminalAllowed } from "./Terminal";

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
  terminalWhy,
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
  terminalWhy?: string; // why no terminal opens on the machine picked: Review waits for another pick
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
      {prs.length > 0 && open && <MineSwitch label="Which pull requests" mine={mine} onMine={onMine} />}
      {prs.length > 0 &&
        open &&
        (shown.length === 0 ? (
          <p id={`${id}-pulls`}>{noneShown(mine, prs)}</p>
        ) : (
          <ul aria-label="Open pull requests" id={`${id}-pulls`} className="section-scroll">
            {shown.map((pr) => (
              <PullRequestRow key={pr.number} repo={repo} pr={pr} terminalWhy={terminalWhy} onReview={onReview} onShowTerminal={onShowTerminal} onShowJob={onShowJob} />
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
  terminalWhy,
  onReview,
  onShowTerminal,
  onShowJob,
}: {
  repo: string;
  pr: OpenPullRequest;
  terminalWhy?: string;
  onReview: (repo: string, pullRequest: number, fix: boolean) => Promise<void>;
  onShowTerminal: (id: string) => void;
  onShowJob: (id: string) => void;
}) {
  const terminals = useContext(TerminalAllowed);
  const opening = useStartWords(repo, "Opening…");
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
        <WindowButton does="Open its job" of={`#${pr.number}`} onClick={() => onShowJob(job)} />
      )}
      {(pr.needsYou || (terminals && terminal)) && (
        <span className="pr-review">
          {pr.needsYou && <span data-status="needs-you">{statusWord("needs-you")}</span>}
          {terminals && terminal && <WindowButton does="Open its terminal" of={`#${pr.number}`} onClick={() => onShowTerminal(terminal)} />}
        </span>
      )}
      {terminals && !terminal && !job && (
        <span className="pr-review">
          <PendingButton
            aria-label={`Review #${pr.number}`}
            busyLabel={opening}
            disabled={!!terminalWhy}
            title={terminalWhy ?? "Claude reviews it and reports in a terminal. It changes and pushes nothing"}
            onClick={() => onReview(repo, pr.number, false)}
          >
            Review
          </PendingButton>
          {!pr.fork && (
            <PendingButton
              aria-label={`Review & fix #${pr.number}`}
              busyLabel={opening}
              disabled={!!terminalWhy}
              title={terminalWhy ?? "Claude reviews it, fixes what it finds, and pushes the fixes to its branch"}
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
