import type { Job } from "../api";
import { BaseNotice } from "../BaseNotice";
import { JobNote, PullRequestNumber } from "../Merge";
import { NotResponding } from "../NotResponding";
import { DismissButton, ResumeButton } from "../Stop";
import type { OverviewActions } from "./Overview";
import { OverviewRow } from "./OverviewRow";

// FailedSection is each failed job that doesn't wait on you, with its error, Resume where it applies and Dismiss. It has no window to open.
export function FailedSection({ jobs, onResumed }: { jobs: Job[] } & Pick<OverviewActions, "onResumed">) {
  if (jobs.length === 0) return null;
  return (
    <section aria-labelledby="overview-failed">
      <h2 id="overview-failed">Failed</h2>
      <ul className="win-list">
        {jobs.map((j) => (
          <OverviewRow
            key={j.id}
            title={j.title}
            repo={j.repo}
            issues={j.numbers}
            pullRequest={j.pr && <PullRequestNumber job={j} />}
            details={
              <>
                <NotResponding of={j} />
                <JobNote job={j} />
                {j.error && <span className="win-row-error">{j.error}</span>}
                <BaseNotice of={j} />
              </>
            }
            actions={
              <>
                <ResumeButton job={j} onResumed={onResumed} />
                <DismissButton job={j} />
              </>
            }
          />
        ))}
      </ul>
    </section>
  );
}
