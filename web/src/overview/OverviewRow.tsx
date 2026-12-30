import type { ReactNode } from "react";
import { WorkerIcon } from "../WorkerIcon";
import { Chevron } from "../desktop/WindowList";

// OverviewRow is one row of an Overview section, drawn as a row of the Windows list is but named by its title, which
// wraps. With onOpen the whole row is one tap target; its links and buttons sit outside it, over it, and take their own
// taps. Without, only they do.
export function OverviewRow({
  title,
  worker,
  where,
  why,
  time,
  status,
  links,
  actions,
  attention,
  onOpen,
}: {
  title: string;
  worker?: string; // the worker it runs on, which where names: an icon before the title
  where: ReactNode; // its repo, and what else says where it is
  why?: string;
  time?: string;
  status?: ReactNode;
  links?: ReactNode;
  actions?: ReactNode;
  attention?: boolean; // it waits on you
  onOpen?: () => void;
}) {
  const body = (
    <>
      <span className="win-row-main">
        <span className="overview-title">
          <WorkerIcon worker={worker} />
          {title}
        </span>
        <span className="win-row-meta">
          <span>{where}</span>
          {time && <span>{time}</span>}
        </span>
        {why && <span className="win-row-why">{why}</span>}
      </span>
      {status && <span className="win-row-status">{status}</span>}
      {onOpen && <Chevron />}
    </>
  );
  return (
    <li className="win-item">
      {onOpen ? (
        <button type="button" className="win-row" data-attention={attention || undefined} onClick={onOpen}>
          {body}
        </button>
      ) : (
        <div className="win-row" data-attention={attention || undefined}>
          {body}
        </div>
      )}
      {links && <span className="win-row-details">{links}</span>}
      {actions && <span className="overview-actions">{actions}</span>}
    </li>
  );
}
