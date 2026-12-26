import type { State } from "../api";
import { IssueLinks } from "../IssueLink";
import { AUTO_WORDS } from "../sharedWords";
import type { OverviewActions } from "./Overview";
import { OverviewRow } from "./OverviewRow";

// UpNextSection is the next queue item of each repo that has one, as the server picks and orders them, with whether the
// repo's Auto is on; and that Auto is paused, when it is in every repo. A tap goes to the repo's card in Repos, where
// Start is.
export function UpNextSection({ state, onRepo }: { state: State } & Pick<OverviewActions, "onRepo">) {
  const paused = state.paused || state.memoryPaused;
  if (state.upNext.length === 0 && !paused) return null;
  return (
    <section aria-labelledby="overview-up-next">
      <h2 id="overview-up-next">Up next</h2>
      {paused && <p className="overview-paused">Auto is paused in every repo.</p>}
      {state.upNext.length > 0 && (
        <ul className="win-list">
          {state.upNext.map((n) => (
            <OverviewRow
              key={n.repo}
              title={n.title}
              where={n.repo}
              status={AUTO_WORDS[n.auto]}
              links={<IssueLinks repo={n.repo} numbers={n.numbers} />}
              onOpen={() => onRepo(n.repo)}
            />
          ))}
        </ul>
      )}
    </section>
  );
}
