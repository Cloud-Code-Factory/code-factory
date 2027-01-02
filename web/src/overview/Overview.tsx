import { useRef } from "react";
import type { Job, State } from "../api";
import { waitKey } from "../NeedsYou";
import { swallowSecondClick, useSettledClicks } from "../popover";
import { ALL_QUIET } from "../sharedWords";
import { AccountsSection } from "./AccountsSection";
import { FailedSection } from "./FailedSection";
import { HumanSection, type RepoIssue, useHumanIssues } from "./HumanSection";
import { MachinesSection } from "./MachinesSection";
import { NeedsYouSection } from "./NeedsYouSection";
import { RunningSection } from "./RunningSection";
import { UpNextSection } from "./UpNextSection";

// Overview, a phone's first tab and the first view of the desktop's side panel: the state of the work, from the state the
// page already polls, laid out to scroll, with every row shown but for a long Human section. The two differ in what their actions do. Each section is a
// component of its own, in a file of its own, that shows nothing when it has nothing to list. The wall display
// (display/WallDisplay.tsx) says much the same to a screen across the room: the two share words (sharedWords.ts,
// statusWords.ts), not components or styles.
export interface OverviewActions {
  onOpen: (key: string) => void; // opens the window of that key: full screen with Overview behind it on a phone, in front on the desktop
  onRepos: () => void; // goes to Repos, the tab or the view
  onRepo: (repo: string) => void; // goes to that repo's card in Repos, open
  onResumed?: (job: Job) => void; // Resume was clicked on the job here, and it is working again; a phone opens nothing
}

// A click or tap just after the rows moved does nothing, as in the header's Needs you list, nor does a double-click's or
// double tap's second: another row's Merge, or Start on the repo's card the first one turned to, may have come under it.
export function Overview({ state, ...actions }: { state: State } & OverviewActions) {
  const list = useRef<HTMLDivElement>(null);
  const human = useHumanIssues(state.repos);
  // Which rows there are, in order; where they are on the screen says the rest.
  const rows = [state.needsYou.map(waitKey), state.jobs.map((j) => [j.id, j.live, j.failed]), state.upNext.map((n) => [n.repo, n.title]), human.map((is) => [is.repo, is.number])];
  const settledClicks = useSettledClicks(JSON.stringify(rows), list);
  return (
    <div
      ref={list}
      onClickCapture={(e) => {
        settledClicks(e);
        if (!e.defaultPrevented) swallowSecondClick(e);
      }}
    >
      <Sections state={state} human={human} {...actions} />
    </div>
  );
}

function Sections({ state, human, ...actions }: { state: State; human: RepoIssue[] } & OverviewActions) {
  const now = Date.parse(state.answeredAt); // the Mac's clock, not this device's; each poll moves it on
  // A job that waits on you is in Needs you alone, so none shows twice.
  const others = state.jobs.filter((j) => !state.needsYou.some((n) => n.job === j.id));
  const running = others.filter((j) => j.live);
  const failed = others.filter((j) => j.failed && !j.live).reverse(); // the state has the oldest first
  // A human issue isn't something going on, so it doesn't count here.
  const nothingListed = state.needsYou.length === 0 && running.length === 0 && failed.length === 0;
  if (state.repos.length === 0 && nothingListed) return <NoRepos onRepos={actions.onRepos} />;
  return (
    <div className="overview">
      {nothingListed && <p className="overview-quiet">{ALL_QUIET}</p>}
      <NeedsYouSection state={state} now={now} {...actions} />
      <RunningSection jobs={running} now={now} {...actions} />
      <FailedSection jobs={failed} onResumed={actions.onResumed} />
      <UpNextSection state={state} onRepo={actions.onRepo} />
      <HumanSection issues={human} onRepo={actions.onRepo} />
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
