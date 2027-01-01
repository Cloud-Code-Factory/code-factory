import { type ReactNode, useId } from "react";
import { Chevron } from "../desktop/WindowList";
import { IssueLinks } from "../IssueLink";

// OverviewRow is one row of an Overview section, drawn as a row of the Windows list is but named by its title, which
// wraps. Under the title are its repo, on a line of its own, then its short facts, together on the next: the machine,
// the time, the issue links and the pull request's, those that apply, in that order. Then why it waits, and its details.
//
// With onOpen the whole row is one tap target. Links can't nest in its button, so all below the repo sits outside it, over
// its tap area: the links and buttons take their own taps, and the rest lets them through. The button is described by
// the machine, the time and why, so a screen reader has them with it. Without onOpen, only the links and buttons take taps.
export function OverviewRow({
  title,
  icon,
  repo,
  machine,
  time,
  issues,
  pullRequest,
  why,
  details,
  status,
  actions,
  attention,
  onOpen,
}: {
  title: string;
  icon?: ReactNode; // before the title: the icon of the machine it runs on, in Running now alone
  repo: string;
  machine?: string;
  time?: string;
  issues?: number[];
  pullRequest?: ReactNode; // its link; nothing when it has none, as an element that draws nothing still gets a separator
  why?: string;
  details?: ReactNode; // what else there is to say, below the rest
  status?: ReactNode;
  actions?: ReactNode;
  attention?: boolean; // it waits on you
  onOpen?: () => void;
}) {
  const id = useId();
  const facts = [
    { key: "machine", says: machine },
    { key: "time", says: time },
    { key: "issues", says: issues?.length ? <IssueLinks repo={repo} numbers={issues} /> : undefined },
    { key: "pull-request", says: pullRequest },
  ].filter((f) => f.says);
  const described = [machine && `${id}-machine`, time && `${id}-time`, why && `${id}-why`].filter(Boolean).join(" ");
  const body = (
    <>
      <span className="win-row-main">
        <span className="overview-title">
          {icon}
          {title}
        </span>
        <span className="win-row-meta">{repo}</span>
      </span>
      {status && <span className="win-row-status">{status}</span>}
      {onOpen && <Chevron />}
    </>
  );
  return (
    <li className="win-item">
      {onOpen ? (
        <button type="button" className="win-row" data-attention={attention || undefined} aria-describedby={described || undefined} onClick={onOpen}>
          {body}
        </button>
      ) : (
        <div className="win-row" data-attention={attention || undefined}>
          {body}
        </div>
      )}
      <div className="overview-below">
        {facts.length > 0 && (
          <div className="overview-facts">
            {facts.map((f, i) => (
              <span key={f.key}>
                <span id={`${id}-${f.key}`}>{f.says}</span>
                {/* it ends its fact, so a line that wraps never starts with one */}
                {i < facts.length - 1 && <span aria-hidden="true"> · </span>}
              </span>
            ))}
          </div>
        )}
        {why && (
          <div id={`${id}-why`} className="win-row-why">
            {why}
          </div>
        )}
        {details && <div className="overview-details">{details}</div>}
      </div>
      {actions && <span className="overview-actions">{actions}</span>}
    </li>
  );
}
