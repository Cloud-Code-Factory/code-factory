import { type ReactNode, useEffect, useId } from "react";

// The side panel beside the desktop: an icon rail at its outer edge with three buttons, Overview, Repos and Terminals,
// and the view the active one shows. Clicking the active button hides the panel, leaving only the rail, and the desktop
// takes the rest of the width; clicking any while hidden opens the panel on that view. Which view shows, or that
// the panel is hidden, is this browser's choice, kept in localStorage like the desktop's arrangement; a browser that
// keeps nothing starts on Overview, open. The console holds it, as Overview's links to Repos turn the panel too. A view
// not showing is hidden rather than dropped, so a form half filled in is still there when it shows again; Overview,
// which has no form, is drawn only while it shows.
//
// The Overview button carries the needs-you dot while a job or a Claude terminal waits on you, and the Terminals button
// a count of what's running (live jobs and open blank terminals, left out at zero), so the panel can sit on another
// view, or be hidden, without anyone missing them.
//
// On a phone the bottom tabs are the only navigation: no rail, and the panel is the Repos view whatever this
// browser kept, Overview being a tab of its own and the Windows tab taking in what the Terminals view shows. The kept
// choice stays for a wide screen.

export type SideView = "overview" | "repos" | "terminals";
export type SideState = SideView | "hidden";

const KEY = "code-factory.side.v1";

// loadState reads the kept choice. Before the rail the key held "open" or "closed": those are Repos and hidden.
// Nothing kept, or nothing it can read, is Overview.
export function loadState(): SideState {
  try {
    const v = window.localStorage.getItem(KEY);
    if (v === "overview" || v === "terminals") return v;
    if (v === "hidden" || v === "closed") return "hidden";
    return v === "repos" || v === "open" ? "repos" : "overview";
  } catch {
    return "overview";
  }
}

const VIEWS: { view: SideView; label: string; icon: ReactNode }[] = [
  { view: "overview", label: "Overview", icon: <OverviewIcon /> },
  { view: "repos", label: "Repos", icon: <ReposIcon /> },
  { view: "terminals", label: "Terminals", icon: <TerminalsIcon /> },
];

export function SidePanel({
  state,
  onState,
  overview,
  repos,
  terminals,
  running = 0,
  needsYou = { jobs: false, terminals: false },
  hidden = false,
  phone = false,
}: {
  state: SideState; // the view picked, or that the panel is hidden; loadState() to start with
  onState: (state: SideState) => void;
  overview: ReactNode; // the Overview view
  repos: ReactNode; // the Repos view
  terminals: ReactNode; // the Terminals view
  running?: number; // live jobs plus open blank terminals, for the Terminals button's count
  needsYou?: { jobs: boolean; terminals: boolean }; // whether any waits on you: the Overview button's dot
  hidden?: boolean; // a phone's Overview or Windows tab shows instead: hidden, not dropped, so its forms keep what's typed
  phone?: boolean; // a narrow screen: no rail, only the Repos view
}) {
  useEffect(() => {
    try {
      window.localStorage.setItem(KEY, state);
    } catch {
      /* not kept: this visit's choice still holds */
    }
  }, [state]);
  const shown: SideState = phone ? "repos" : state;
  const open = shown !== "hidden";
  // What a button's dot or count says, for a screen reader: its description, as its name stays the view's.
  const id = useId();
  const badges: Partial<Record<SideView, string>> = {
    overview: [needsYou.jobs && "a job needs you", needsYou.terminals && "a terminal needs you"].filter(Boolean).join(", "),
    terminals: running > 0 ? `${running} running` : "",
  };
  const pick = (view: SideView) => onState(state === view ? "hidden" : view);
  return (
    <aside className="side" aria-label="Side panel" data-open={open} data-view={shown} hidden={hidden}>
      {!phone && (
        <nav className="side-rail" aria-label="Side panel views">
          {VIEWS.map(({ view, label, icon }) => (
            <button
              key={view}
              type="button"
              className="rail-button"
              aria-label={label}
              title={state === view ? `Hide ${label}` : label}
              aria-pressed={state === view}
              aria-controls={`side-${view}`}
              aria-describedby={badges[view] ? `${id}-${view}` : undefined}
              onClick={() => pick(view)}
            >
              {icon}
              {view === "terminals" && running > 0 && <span className="rail-count">{running}</span>}
              {view === "overview" && (needsYou.jobs || needsYou.terminals) && <span className="needs-dot rail-dot" role="img" aria-label="Needs you" title="Needs you" />}
            </button>
          ))}
          {VIEWS.map(({ view }) => (
            <span key={view} id={`${id}-${view}`} hidden>
              {badges[view]}
            </span>
          ))}
        </nav>
      )}
      {!phone && (
        <div id="side-overview" className="side-body" role="region" aria-label="Overview" hidden={shown !== "overview"}>
          {shown === "overview" && overview}
        </div>
      )}
      <div id="side-repos" className="side-body" role="region" aria-label="Repos" hidden={shown !== "repos"}>
        {repos}
      </div>
      {!phone && (
        <div id="side-terminals" className="side-body" role="region" aria-label="Terminals" hidden={shown !== "terminals"}>
          {terminals}
        </div>
      )}
    </aside>
  );
}

// The rail's icons: line drawings in the text's colour, as the header's gear. A phone's tabs have them too.
export function OverviewIcon() {
  return (
    <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M4 6h16M4 12h16M4 18h10" />
    </svg>
  );
}

export function ReposIcon() {
  return (
    <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
    </svg>
  );
}

export function TerminalsIcon() {
  return (
    <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M7 9l3 3-3 3M13 15h4" />
    </svg>
  );
}
