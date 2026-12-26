import type { ReactNode } from "react";
import { ReposIcon, TerminalsIcon } from "./SidePanel";

// A phone's console (at 900px and below): a tab bar along the bottom, inside the safe area, with three tabs.
// Overview (first, and where the console opens) is the state of the work, badged with how many jobs and terminals wait
// on you; Repos holds the side panel's Repos view: the queue and Start; Windows lists every window, and the finished
// jobs. The tabs are a phone's only navigation: the side panel has no rail, and the Windows tab takes in what the
// Terminals view shows. Hidden while a window is full screen.
export type PhoneTab = "overview" | "repos" | "windows";

const TABS: { id: PhoneTab; name: string; icon: ReactNode }[] = [
  { id: "overview", name: "Overview", icon: <OverviewIcon /> },
  { id: "repos", name: "Repos", icon: <ReposIcon /> },
  { id: "windows", name: "Windows", icon: <TerminalsIcon /> },
];

export function PhoneTabs({ tab, onTab, waiting }: { tab: PhoneTab; onTab: (t: PhoneTab) => void; waiting: number }) {
  return (
    <nav className="phone-tabs" aria-label="Console">
      <div role="tablist" aria-label="Console views">
        {TABS.map(({ id, name, icon }) => {
          const badge = id === "overview" && waiting > 0;
          return (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={tab === id}
              aria-label={badge ? `${name}, ${waiting} need${waiting === 1 ? "s" : ""} you` : name}
              onClick={() => onTab(id)}
            >
              <span className="tab-icon">
                {icon}
                {badge && (
                  <span className="tab-badge" aria-hidden>
                    {waiting}
                  </span>
                )}
              </span>
              <span>{name}</span>
            </button>
          );
        })}
      </div>
    </nav>
  );
}

function OverviewIcon() {
  return (
    <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M4 6h16M4 12h16M4 18h10" />
    </svg>
  );
}
