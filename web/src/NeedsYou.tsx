import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { type BlankTerminal, type Job, type NeedsYou, pullUrl } from "./api";
import { ConsoleProvider, reportingTo, useConsole } from "./consoleState";
import { IssueLinks } from "./IssueLink";
import { MergeButton, PullRequestAnchor } from "./Merge";
import { NothingToBuildButtons } from "./NothingToBuild";
import { DOUBLE_CLICK_MS, swallowSecondClick, useChipPopover, useKeptOnScreen } from "./popover";

// waitKey is the key of the window of what waits on you: a job's id, or a blank terminal's key (Terminals.tsx's blankKey).
export const waitKey = (n: NeedsYou): string => (n.terminal ? `term:${n.terminal}` : (n.job ?? ""));

// NeedsYouChip is the desktop's Needs you, in the header: how many jobs and Claude terminals wait on you, opening to the
// list of them, over the page. It is always drawn, hidden while nothing waits, and as wide whatever the count
// (console.css), so nothing on the page moves as waits come and go.
//
// Each row says why, and has Show window (but for the window in front, front), which brings its window forward, and the
// buttons that settle a job's wait. The list closes when the last entry goes, and stays closed for the next. Closed, it
// stays in the page, hidden, so a button whose call still runs says so when it opens again.
export function NeedsYouChip({
  items,
  jobs,
  terminals,
  front,
  flash,
  onOpen,
}: {
  items: NeedsYou[];
  jobs: Job[];
  terminals: BlankTerminal[];
  front: string | null; // the key of the window in front
  flash: number; // while something just started waiting, how many times that has happened; else 0
  onOpen: (key: string) => void;
}) {
  const page = useConsole();
  const { setProblem } = page;
  const { open, wrap, popoverId, close, button } = useChipPopover();
  const popover = useRef<HTMLDivElement>(null);
  useKeptOnScreen(popover, open);
  const none = items.length === 0;
  if (none && open) close();

  // A refusal shows in the list while that's open, as it lies over the page's own problem line; else on the page, where
  // it goes too when the list closes.
  const [refused, setRefused] = useState<string | null>(null);
  useEffect(() => {
    if (open || refused === null) return;
    setRefused(null);
    setProblem(refused);
  }, [open, refused, setProblem]);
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
    setProblem(msg);
  };

  // When the rows last moved: an entry came or went, or a refusal did above them.
  const rows = [refused ?? "", ...items.map(waitKey)].join("\n");
  const lastRows = useRef(rows);
  const movedAt = useRef(-Infinity);
  useLayoutEffect(() => {
    if (lastRows.current === rows) return;
    lastRows.current = rows;
    movedAt.current = performance.now();
  }, [rows]);

  return (
    <div className="needs-wrap" ref={wrap} style={none ? { visibility: "hidden" } : undefined}>
      <button {...button} className="needs-chip" data-flash={flash > 0 && !none ? (flash % 2 ? "odd" : "even") : undefined}>
        <span className="needs-count">
          <span className="badge" aria-hidden>
            !
          </span>
          {items.length === 1 ? "1 needs you" : `${items.length} need you`}
        </span>
      </button>
      {!none && (
        <div
          ref={popover}
          id={popoverId}
          className="needs-popover"
          role="region"
          aria-label="Needs you"
          style={open ? undefined : { display: "none" }}
          // A click just after the rows moved does nothing, nor does a double-click's second: another row's Merge or End
          // job may have come under the pointer. The keyboard's clicks (detail 0) go to what has focus.
          onClickCapture={(e) => {
            const moved = performance.now() - movedAt.current < DOUBLE_CLICK_MS;
            if (e.detail === 0 || (e.detail === 1 && !moved)) return;
            e.preventDefault();
            e.stopPropagation();
          }}
        >
          {refused && <p role="alert">{refused}</p>}
          <ConsoleProvider value={reportingTo(page, report)}>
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
                          onClick={(e) => {
                            swallowSecondClick(e);
                            close();
                            onOpen(key);
                          }}
                        >
                          Show window
                        </button>
                      )}
                      {j && (
                        <>
                          <MergeButton job={j} />
                          <NothingToBuildButtons job={j} />
                        </>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          </ConsoleProvider>
        </div>
      )}
    </div>
  );
}
