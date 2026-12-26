import type { State } from "../api";
import { NeedsYouSection } from "./NeedsYouSection";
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
  const now = Date.now(); // the page renders again at each poll, so times waited keep up
  const nothingListed = state.needsYou.length === 0;
  if (state.repos.length === 0 && nothingListed) return <NoRepos onRepos={actions.onRepos} />;
  return (
    <div className="overview">
      <NeedsYouSection state={state} now={now} {...actions} />
      <UpNextSection state={state} onRepo={actions.onRepo} />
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
