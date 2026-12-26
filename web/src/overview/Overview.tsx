import type { State } from "../api";
import { ALL_QUIET } from "../sharedWords";
import { AccountsSection } from "./AccountsSection";
import { FailedSection } from "./FailedSection";
import { MachinesSection } from "./MachinesSection";
import { NeedsYouSection } from "./NeedsYouSection";
import { RunningSection } from "./RunningSection";
import { UpNextSection } from "./UpNextSection";

// A phone's Overview tab: the state of the work, from the state the page already polls, laid out to scroll, with every
// row shown. Each section is a component of its own, in a file of its own, that shows nothing when it has nothing to
// list. The wall display (display/WallDisplay.tsx) says much the same to a screen across the room: the two share words
// (sharedWords.ts, statusWords.ts), not components or styles.
export interface OverviewActions {
  onOpen: (key: string) => void; // opens the window of that key full screen, with Overview behind it
  onRepos: () => void; // goes to the Repos tab
  onRepo: (repo: string) => void; // goes to that repo's card in the Repos tab, open
  onProblem: (msg: string | null) => void;
  onChange: () => Promise<void>;
}

export function Overview({ state, ...actions }: { state: State } & OverviewActions) {
  const now = Date.parse(state.answeredAt); // the Mac's clock, not the phone's; each poll moves it on
  // A job that waits on you is in Needs you alone, so none shows twice.
  const others = state.jobs.filter((j) => !state.needsYou.some((n) => n.job === j.id));
  const running = others.filter((j) => j.live);
  const failed = others.filter((j) => j.failed && !j.live).reverse(); // the state has the oldest first
  const nothingListed = state.needsYou.length === 0 && running.length === 0 && failed.length === 0;
  if (state.repos.length === 0 && nothingListed) return <NoRepos onRepos={actions.onRepos} />;
  return (
    <div className="overview">
      {nothingListed && <p className="overview-quiet">{ALL_QUIET}</p>}
      <NeedsYouSection state={state} now={now} {...actions} />
      <RunningSection jobs={running} now={now} {...actions} />
      <FailedSection jobs={failed} {...actions} />
      <UpNextSection state={state} onRepo={actions.onRepo} />
      <AccountsSection accounts={state.accounts} />
      <MachinesSection state={state} />
    </div>
  );
}

// NoRepos is Overview before there is any work to show: where to begin.
function NoRepos({ onRepos }: { onRepos: () => void }) {
  return (
    <div className="win-list-empty">
      <p>No repos yet.</p>
      <p>Add one in Repos, and what its jobs are doing shows here.</p>
      <button type="button" onClick={onRepos}>
        Go to Repos
      </button>
    </div>
  );
}
