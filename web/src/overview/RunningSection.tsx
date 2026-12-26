import type { Job } from "../api";
import { IssueLinks } from "../IssueLink";
import { PullRequestLink } from "../Merge";
import { duration } from "../sharedWords";
import { statusWord, WORKER_UNREACHABLE } from "../statusWords";
import type { OverviewActions } from "./Overview";
import { OverviewRow } from "./OverviewRow";

// RunningSection is each running job that doesn't wait on you, in the order they started: where it runs, for how long
// and its status, or that its worker can't be reached. A tap opens its window, one that closed included.
export function RunningSection({ jobs, now, onOpen }: { jobs: Job[]; now: number } & Pick<OverviewActions, "onOpen">) {
  if (jobs.length === 0) return null;
  return (
    <section aria-labelledby="overview-running">
      <h2 id="overview-running">Running now</h2>
      <ul className="win-list">
        {jobs.map((j) => (
          <OverviewRow
            key={j.id}
            title={j.title}
            where={
              <>
                {j.repo} <span className="job-machine">on {j.worker || "the Mac"}</span>
              </>
            }
            time={`for ${duration((now - Date.parse(j.started)) / 1000)}`}
            status={
              j.unreachable ? (
                <span className="job-unreachable">{WORKER_UNREACHABLE}</span>
              ) : (
                <span data-status={j.status}>{statusWord(j.status)}</span>
              )
            }
            links={
              <>
                <IssueLinks repo={j.repo} numbers={j.numbers} />
                <PullRequestLink job={j} />
              </>
            }
            onOpen={() => onOpen(j.id)}
          />
        ))}
      </ul>
    </section>
  );
}
