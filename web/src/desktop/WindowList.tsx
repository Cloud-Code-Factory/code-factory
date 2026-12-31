import type { ReactNode } from "react";
import { MachineIcon } from "../MachineIcon";
import type { Closed, DeskItem } from "./Desktop";
import { byName, nameOf } from "./order";

// A job or terminal waiting on you with no window on the desktop (its terminal ended while the job runs on, or it isn't running):
// Needs you's list has it on a wide screen, and the Windows list among the needs-you rows on a phone. canShow says
// it has a job or terminal to show the window of, as Needs you's Show window does; one without isn't a button.
export interface Waiting {
  key: string;
  name: string;
  repo: string;
  status: string;
  statusKey?: string;
  worker?: string;
  why: string;
  note?: string;
  details?: ReactNode;
  canShow: boolean;
  attention?: boolean; // false: a running job whose window closed and that doesn't wait on you; listed among the rest
}

type Row = Pick<DeskItem, "key" | "name" | "label" | "repo" | "status" | "statusKey" | "worker" | "taskWorker" | "attention" | "flash" | "why" | "note" | "details">;

// A phone's Windows list, in two groups, each A to Z by name (order.ts): everything waiting on you, with a window
// or not, then everything else, the windows the desktop would show, the running jobs whose window closed and the
// tmux windows code-factory doesn't own that aren't open. A row shows the window's name, its repo, its status and
// the machine it runs on (an icon before the name, and a worker's name, which an unowned tmux window's row leaves out), with a chevron; the whole row opens it full screen. Needs you folds into it: a job waiting
// on you shows why, and one waiting with no window (waiting) has its row in the first group, a tap showing its
// window as Needs you's Show window does. A row also shows its details: a job's issue links, pull request, use
// figures and error, the links tappable on their own while the rest of the row stays the one tap target. After the
// rows, finished is the Finished section, jobs that aren't live. With nothing listed, it points to the Repos tab to
// start work.
export function WindowList({
  items,
  closed,
  waiting = [],
  finished,
  onPick,
  onRepos,
}: {
  items: DeskItem[];
  closed: Closed[];
  waiting?: Waiting[];
  finished?: ReactNode; // the Finished section; left out with no finished jobs
  onPick: (key: string, open: boolean) => void;
  onRepos?: () => void;
}) {
  const none = items.length === 0 && closed.length === 0 && waiting.length === 0;
  if (none && !finished) {
    return (
      <div className="win-list-empty">
        <p>No window is open.</p>
        <p>Start a job from a repo's queue, or open a terminal, in Repos.</p>
        {onRepos && (
          <button type="button" onClick={onRepos}>
            Go to Repos
          </button>
        )}
      </div>
    );
  }
  // opens is false for a row with no job or terminal to open: its machine isn't known either, so it has no icon.
  const body = (it: Row, opens: boolean) => (
    <>
      <span className="win-row-main">
        <span className="win-row-name">
          {opens && <MachineIcon worker={it.worker ?? it.taskWorker} spoken={!it.worker} />}
          {it.name ?? it.label}
        </span>
        <span className="win-row-meta">
          {it.repo && <span>{it.repo}</span>}
          {it.worker && <span className="job-machine">on {it.worker}</span>}
        </span>
        {it.why && (
          <span className="win-row-why">
            {it.why}
            {it.note && ` ${it.note}`}
          </span>
        )}
      </span>
      {it.status && (
        <span className="win-row-status" data-status={it.statusKey}>
          {it.status}
        </span>
      )}
      {it.attention && (
        <span className="badge" title="Needs you" aria-hidden>
          !
        </span>
      )}
      {opens && <Chevron />}
    </>
  );
  // A row's details sit under the button, outside it (links can't nest in a button); the button's tap area covers the
  // whole row (console.css), the links over it.
  const details = (it: Row) => it.details && <span className="win-row-details">{it.details}</span>;
  const rowOf = (it: Row) => (
    <li key={it.key} className="win-item">
      <button
        type="button"
        className="win-row"
        data-attention={it.attention || undefined}
        data-flash={it.flash || undefined}
        onClick={() => onPick(it.key, true)}
      >
        {body(it, true)}
      </button>
      {details(it)}
    </li>
  );
  const waitingRow = (w: Waiting) => {
    const attention = w.attention !== false;
    const it: Row = { ...w, label: w.name, attention };
    // One that waits on you with no job to show the window of isn't a button.
    if (w.canShow || !attention) return rowOf(it);
    return (
      <li key={w.key} className="win-item">
        <div className="win-row" data-attention>
          {body(it, false)}
        </div>
        {details(it)}
      </li>
    );
  };
  const closedRow = (c: Closed) => (
    <li key={c.key}>
      <button type="button" className="win-row" data-open="false" onClick={() => onPick(c.key, false)}>
        <span className="win-row-main">
          <span className="win-row-name">
            <MachineIcon worker={c.worker} spoken />
            {c.label}
          </span>
        </span>
        <span className="win-row-status">tmux window, not open</span>
        <Chevron />
      </button>
    </li>
  );
  // The rows of one group, waiting on you or not, by the name each shows.
  const rows = (attention: boolean) =>
    byName(
      [
        ...items.filter((i) => !!i.attention === attention).map((i) => ({ key: i.key, name: nameOf(i), row: rowOf(i) })),
        ...waiting
          .filter((w) => (w.attention !== false) === attention)
          .map((w) => ({ key: w.key, name: w.name, row: waitingRow(w) })),
        ...(attention ? [] : closed.map((c) => ({ key: c.key, name: c.label, row: closedRow(c) }))),
      ],
      (r) => r.name,
    ).map((r) => r.row);
  if (none) return <>{finished}</>;
  return (
    <>
      <ul aria-label="Windows" className="win-list">
        {rows(true)}
        {rows(false)}
      </ul>
      {finished}
    </>
  );
}

// Chevron ends a row that opens something.
export function Chevron() {
  return (
    <svg
      className="chevron"
      viewBox="0 0 24 24"
      width="18"
      height="18"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M9 6l6 6-6 6" />
    </svg>
  );
}
