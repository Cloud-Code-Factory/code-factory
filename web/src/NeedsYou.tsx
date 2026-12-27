import { useEffect, useRef, useState } from "react";
import { type BlankTerminal, type Job, type NeedsYou, pullUrl } from "./api";
import { IssueLinks } from "./IssueLink";
import { MergeButton, PullRequestAnchor } from "./Merge";
import { NothingToBuildButtons } from "./NothingToBuild";
import { useChipPopover, useKeptOnScreen } from "./popover";

// waitKey is the key of the window of what waits on you: a job's id, or a blank terminal's key (Terminals.tsx's blankKey).
export const waitKey = (n: NeedsYou): string => (n.terminal ? `term:${n.terminal}` : (n.job ?? ""));

// NeedsYouChip is the desktop's Needs you, in the header: how many jobs and Claude terminals wait on you, opening to the
// list of them, over the page. It is always drawn, hidden while nothing waits, and as wide whatever the count
// (console.css), so nothing on the page moves as waits come and go.
//
// Each row says why, and has Show window (but for the window in front, front), which brings its window forward, and the
// buttons that settle a job's wait. The list closes when the last entry goes, and stays closed for the next.
export function NeedsYouChip({
  items,
  jobs,
  terminals,
  front,
  flash,
  onOpen,
  onProblem,
  onChange,
}: {
  items: NeedsYou[];
  jobs: Job[];
  terminals: BlankTerminal[];
  front: string | null; // the key of the window in front
  flash: boolean; // something just started waiting
  onOpen: (key: string) => void;
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}) {
  const { open, wrap, popoverId, close, button } = useChipPopover();
  const popover = useRef<HTMLDivElement>(null);
  useKeptOnScreen(popover, open);
  const none = items.length === 0;
  if (none && open) close();

  // A refusal shows in the list while that's open, as it lies over the page's own problem line; else on the page, where
  // it goes too when the list closes because its last entry went (the read after the refusal can find the wait over).
  const [refused, setRefused] = useState<string | null>(null);
  if (!open && !none && refused !== null) setRefused(null);
  useEffect(() => {
    if (!none || refused === null) return;
    setRefused(null);
    onProblem(refused);
  }, [none, refused, onProblem]);
  const isOpen = useRef(open);
  useEffect(() => {
    isOpen.current = open;
    return () => {
      isOpen.current = false;
    };
  }, [open]);
  const report = (msg: string | null) => {
    if (msg !== null && isOpen.current) {
      setRefused(msg);
      return;
    }
    setRefused(null);
    onProblem(msg);
  };

  return (
    <div className="needs-wrap" ref={wrap} style={none ? { visibility: "hidden" } : undefined}>
      <button {...button} className="needs-chip" data-flash={(flash && !none) || undefined}>
        <span className="needs-count">
          <span className="badge" aria-hidden>
            !
          </span>
          {items.length === 1 ? "1 needs you" : `${items.length} need you`}
        </span>
      </button>
      {open && !none && (
        <div
          ref={popover}
          id={popoverId}
          className="needs-popover"
          role="region"
          aria-label="Needs you"
          // A double-click's second click does nothing: the first may have settled its row, and the next row's Merge or
          // End job moved up under the pointer.
          onClickCapture={(e) => {
            if (e.detail < 2) return;
            e.preventDefault();
            e.stopPropagation();
          }}
        >
          {refused && <p role="alert">{refused}</p>}
          <ul>
            {items.map((n) => {
              const key = waitKey(n);
              const j = jobs.find((x) => x.id === n.job);
              const t = terminals.find((x) => x.id === n.terminal);
              const numbers = j?.numbers ?? (t?.issue ? [t.issue] : []);
              return (
                <li key={key}>
                  <div className="needs-text">
                    <strong>{n.name}</strong>{" "}
                    {numbers.length > 0 && (
                      <>
                        <IssueLinks repo={n.repo} numbers={numbers} />{" "}
                      </>
                    )}
                    {t?.pullRequest && (
                      <>
                        <PullRequestAnchor href={pullUrl(n.repo, t.pullRequest)} number={t.pullRequest} />{" "}
                      </>
                    )}
                    <span className="needs-repo">{n.repo}</span>
                    <p>{n.note ? `${n.why} ${n.note}` : n.why}</p>
                  </div>
                  <div className="needs-buttons">
                    {(j || t) && key !== front && (
                      <button
                        type="button"
                        aria-label={`Show window ${n.name}`}
                        onClick={() => {
                          close();
                          onOpen(key);
                        }}
                      >
                        Show window
                      </button>
                    )}
                    {j && (
                      <>
                        <MergeButton job={j} onProblem={report} onChange={onChange} />
                        <NothingToBuildButtons job={j} onProblem={report} onChange={onChange} />
                      </>
                    )}
                  </div>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </div>
  );
}
