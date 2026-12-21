import { ReposIcon, TerminalsIcon } from "./SidePanel";

// A phone's console (at 900px and below): a tab bar along the bottom, inside the safe area, with two tabs.
// Repos (first, and where the console opens) holds the side panel's Repos view: the queue and Start; Windows lists
// every window, badged with how many wait on you, and the finished jobs. The tabs are a phone's only navigation: the side panel has no
// rail, and the Windows tab takes in what the Terminals view shows. Hidden while a window is full screen.
export type PhoneTab = "windows" | "repos";

export function PhoneTabs({ tab, onTab, waiting }: { tab: PhoneTab; onTab: (t: PhoneTab) => void; waiting: number }) {
  return (
    <nav className="phone-tabs" aria-label="Console">
      <div role="tablist" aria-label="Console views">
        <button type="button" role="tab" aria-selected={tab === "repos"} onClick={() => onTab("repos")}>
          <span className="tab-icon">
            <ReposIcon />
          </span>
          <span>Repos</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === "windows"}
          aria-label={waiting > 0 ? `Windows, ${waiting} need${waiting === 1 ? "s" : ""} you` : "Windows"}
          onClick={() => onTab("windows")}
        >
          <span className="tab-icon">
            <TerminalsIcon />
            {waiting > 0 && (
              <span className="tab-badge" aria-hidden>
                {waiting}
              </span>
            )}
          </span>
          <span>Windows</span>
        </button>
      </div>
    </nav>
  );
}
