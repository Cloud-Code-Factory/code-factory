import { type NeedsYou, pullUrl, type State } from "../api";
import { IssueLinks } from "../IssueLink";
import { MergeButton, PullRequestAnchor, PullRequestLink } from "../Merge";
import { waitKey } from "../NeedsYou";
import { NothingToBuildButtons } from "../NothingToBuild";
import { NotResponding } from "../NotResponding";
import { duration } from "../sharedWords";
import type { OverviewActions } from "./Overview";
import { OverviewRow } from "./OverviewRow";

// since is when n started waiting, in milliseconds; after every other while that isn't known.
const since = (n: NeedsYou): number => Date.parse(n.since ?? "") || Infinity;

// NeedsYouSection is every job and Claude terminal waiting on you, the longest waiting first and those with no known
// time last, each by its title with why it waits, what to know before answering and for how long. A tap opens its
// window, one that closed included; a job that isn't live has none. The buttons that settle a job's wait are on its row.
export function NeedsYouSection({ state, now, onOpen }: { state: State; now: number } & Pick<OverviewActions, "onOpen">) {
  if (state.needsYou.length === 0) return null;
  const waits = [...state.needsYou].sort((a, b) => (since(a) === since(b) ? 0 : since(a) - since(b)));
  return (
    <section aria-labelledby="overview-needs-you">
      <h2 id="overview-needs-you">Needs you</h2>
      <ul className="win-list">
        {waits.map((n) => {
          const key = waitKey(n);
          const j = state.jobs.find((x) => x.id === n.job);
          const t = state.terminals.find((x) => x.id === n.terminal);
          const at = since(n);
          return (
            <OverviewRow
              key={key}
              attention
              title={(j ?? t)?.title ?? n.name}
              where={n.repo}
              why={n.note ? `${n.why} ${n.note}` : n.why}
              time={at === Infinity ? undefined : `for ${duration((now - at) / 1000)}`}
              links={
                j ? (
                  <>
                    <NotResponding of={j} />
                    <IssueLinks repo={j.repo} numbers={j.numbers} />
                    <PullRequestLink job={j} />
                  </>
                ) : t && (t.notResponding || t.issue || t.pullRequest) ? (
                  <>
                    <NotResponding of={t} />
                    {t.issue && <IssueLinks repo={t.repo} numbers={[t.issue]} />}
                    {t.pullRequest && <PullRequestAnchor href={pullUrl(t.repo, t.pullRequest)} number={t.pullRequest} />}
                  </>
                ) : undefined
              }
              actions={
                j && (j.canMerge || j.nothingToBuild) ? (
                  <>
                    <MergeButton job={j} />
                    <NothingToBuildButtons job={j} />
                  </>
                ) : undefined
              }
              onOpen={j?.live || t ? () => onOpen(key) : undefined}
            />
          );
        })}
      </ul>
    </section>
  );
}
