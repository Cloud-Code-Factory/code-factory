import type { ListedIssue, RepoState } from "../api";
import { underMine, useMineRepos } from "../Mine";
import { setShown, useAllHuman } from "../QueueSections";
import type { OverviewActions } from "./Overview";
import { OverviewRow } from "./OverviewRow";

// The section shows its first HEAD issues until Show all.
const HEAD = 5;

export type RepoIssue = ListedIssue & { repo: string };

// opened is when is was opened, in milliseconds; after every other while that isn't known (its repo's queue isn't read).
const opened = (is: ListedIssue): number => Date.parse(is.createdAt ?? "") || Infinity;

// useHumanIssues is the human issues of every repo in one list, the oldest first, those opened at once in the repos' order;
// only yours of a repo whose card has its Human section on Mine.
export function useHumanIssues(repos: RepoState[]): RepoIssue[] {
  const mine = useMineRepos("human", repos.map((r) => r.name));
  return repos
    .flatMap((r) => (mine.includes(r.name) ? r.human.filter(underMine) : r.human).map((is) => ({ ...is, repo: r.name })))
    .sort((a, b) => (opened(a) === opened(b) ? 0 : opened(a) - opened(b)));
}

// HumanSection is those issues, the first HEAD until Show all. A tap goes to the repo's card in Repos with its Human
// section open. They wait for a person, but not on an answer, so none is marked as needing you.
export function HumanSection({ issues, onRepo }: { issues: RepoIssue[] } & Pick<OverviewActions, "onRepo">) {
  const [all, setAll] = useAllHuman();
  if (issues.length === 0) return null;
  return (
    <section aria-labelledby="overview-human">
      <h2 id="overview-human">Human</h2>
      <ul className="win-list">
        {(all ? issues : issues.slice(0, HEAD)).map((is) => (
          <OverviewRow
            key={`${is.repo}#${is.number}`}
            title={is.title || `Issue #${is.number}`}
            repo={is.repo}
            issues={[is.number]}
            onOpen={() => {
              setShown(is.repo, "human", true);
              onRepo(is.repo);
            }}
          />
        ))}
      </ul>
      {issues.length > HEAD && (
        <p className="section-more">
          <button type="button" onClick={() => setAll(!all)}>
            {all ? "Show fewer" : `Show all ${issues.length}`}
          </button>
        </p>
      )}
    </section>
  );
}
