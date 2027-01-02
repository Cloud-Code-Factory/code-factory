import type { State } from "../api";
import { waitKey } from "../NeedsYou";
import { swallowSecondClick, useSettledClicks } from "../popover";
import { Overview, type OverviewActions } from "./Overview";

// rowsOf is a string that changes as Overview's rows move: one comes, goes or changes place, or gets or loses a line, such
// as its buttons or why it waits. What changes at each poll, such as how long a job has run, is left out.
const rowsOf = (state: State): string =>
  JSON.stringify([
    state.needsYou.map((n) => [waitKey(n), n.since, n.why, n.note]),
    state.jobs
      .filter((j) => j.live || j.failed || state.needsYou.some((n) => n.job === j.id))
      .map((j) => [j.id, j.live, j.failed, j.canMerge, j.canResume, j.nothingToBuild, j.note, j.error, j.notice, !!j.notResponding]),
    state.terminals.filter((t) => t.waitKind).map((t) => [t.id, !!t.notResponding]),
    state.paused || state.autoHeld,
    state.upNext.map((n) => [n.repo, n.title]),
  ]);

// PanelOverview is Overview as the desktop's side panel has it, where a mouse clicks it. A click just after the rows moved
// does nothing, as in the header's Needs you list, nor does a double-click's second: another row's Merge, or Start on the
// repo's card the first click turned the panel to, may have come under the pointer. problem is the page's problem line,
// over the panel: the rows move as it comes and goes too.
export function PanelOverview({ state, problem, ...actions }: { state: State; problem: string | null } & OverviewActions) {
  const settledClicks = useSettledClicks(`${problem ?? ""}\n${rowsOf(state)}`);
  return (
    <div
      onClickCapture={(e) => {
        settledClicks(e);
        if (!e.defaultPrevented) swallowSecondClick(e);
      }}
    >
      <Overview state={state} {...actions} />
    </div>
  );
}
