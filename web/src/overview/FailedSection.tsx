import type { Job } from "../api";
import { JobDetails } from "../JobWindow";
import { DismissButton } from "../Stop";
import type { OverviewActions } from "./Overview";
import { OverviewRow } from "./OverviewRow";

// FailedSection is each failed job that doesn't wait on you, with its error and Dismiss. It has no window to open.
export function FailedSection({ jobs, onProblem, onChange }: { jobs: Job[] } & Pick<OverviewActions, "onProblem" | "onChange">) {
  if (jobs.length === 0) return null;
  return (
    <section aria-labelledby="overview-failed">
      <h2 id="overview-failed">Failed</h2>
      <ul className="win-list">
        {jobs.map((j) => (
          <OverviewRow
            key={j.id}
            title={j.title}
            where={j.repo}
            links={<JobDetails job={j} />}
            actions={<DismissButton job={j} onProblem={onProblem} onChange={onChange} />}
          />
        ))}
      </ul>
    </section>
  );
}
