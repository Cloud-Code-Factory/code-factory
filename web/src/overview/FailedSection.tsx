import type { Job } from "../api";
import { JobDetails } from "../JobWindow";
import { DismissButton, ResumeButton } from "../Stop";
import { OverviewRow } from "./OverviewRow";

// FailedSection is each failed job that doesn't wait on you, with its error, Resume where it applies and Dismiss. It has no window to open.
export function FailedSection({ jobs }: { jobs: Job[] }) {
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
            actions={
              <>
                <ResumeButton job={j} />
                <DismissButton job={j} />
              </>
            }
          />
        ))}
      </ul>
    </section>
  );
}
