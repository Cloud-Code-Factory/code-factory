import type { State } from "../api";
import { waitKey } from "../NeedsYou";
import { swallowSecondClick, useSettledClicks } from "../popover";
import { Overview, type OverviewActions } from "./Overview";

// PanelOverview is Overview as the desktop's side panel has it, where a mouse clicks it. A click just after the rows moved
// does nothing, as in the header's Needs you list, nor does a double-click's second: another row's Merge, or Start on the
// repo's card the first click turned the panel to, may have come under the pointer.
export function PanelOverview({ state, ...actions }: { state: State } & OverviewActions) {
  const rows = [state.needsYou.map(waitKey), state.jobs.map((j) => [j.id, j.live, j.failed]), state.upNext.map((n) => n.repo)];
  const settledClicks = useSettledClicks(JSON.stringify(rows));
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
