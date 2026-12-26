import type { ReactNode } from "react";
import type { Job, Window } from "./api";
import type { DeskItem } from "./desktop/Desktop";
import { BaseNotice } from "./BaseNotice";
import { IssueLinks } from "./IssueLink";
import { JobMachine } from "./JobMachine";
import { MergeButton, PullRequestLink } from "./Merge";
import { OpenInClaude } from "./OpenInClaude";
import { statusWord } from "./statusWords";
import { NothingToBuildButtons } from "./NothingToBuild";
import { UseFigures } from "./Resources";
import { StopButton } from "./Stop";
import { JobTerminal } from "./Terminal";

// A job's window on the desktop: its title bar shows the job's name, a status badge, Merge when the job waits for
// your click, Open in Claude and Stop (Close and End job when there is nothing to build); it holds the job's terminal. Written fresh after the console's SessionWindow (SOURCE.md).
export function jobWindow(
  job: Job,
  p: {
    focusTick: number;
    fullScreen: boolean;
    onFocused: () => void;
    onEnded: () => void;
    onProblem: (msg: string | null) => void;
    onChange: () => Promise<void>;
  },
): DeskItem {
  return {
    key: job.id,
    label: job.name,
    repo: job.repo,
    status: statusWord(job.status),
    statusKey: job.status,
    worker: job.worker,
    details: <JobDetails job={job} />,
    heading: (
      <>
        <span className="win-name" title={`${job.name} (${job.repo})`}>
          {job.name}
        </span>
        <JobMachine job={job} />
        <span data-status={job.status}>{statusWord(job.status)}</span>
        <MergeButton job={job} onProblem={p.onProblem} onChange={p.onChange} />
        {job.live && <OpenInClaude name={job.name} of={{ job: job.id }} />}
        {job.nothingToBuild ? (
          <NothingToBuildButtons job={job} onProblem={p.onProblem} onChange={p.onChange} />
        ) : (
          <StopButton job={job} onProblem={p.onProblem} onChange={p.onChange} />
        )}
      </>
    ),
    content: <JobTerminal jobId={job.id} claude name={job.name} outcome={job} focusTick={p.focusTick} fullScreen={p.fullScreen} onFocused={p.onFocused} onEnded={p.onEnded} />,
  };
}

// The key of a tmux window code-factory doesn't own, on the desktop and in the layout: a worker's names its worker,
// since its id can be a Mac window's too.
export const unownedKey = (w: Window) => (w.worker ? `tmux:${w.worker}:${w.id}` : `tmux:${w.id}`);

// A tmux window code-factory doesn't own, opened from the taskbar: its terminal, viewed and typed into. It has no Stop
// or Merge, and its X only closes the view: code-factory never kills or moves it.
export function unownedWindow(w: Window, p: { focusTick: number; fullScreen: boolean; onFocused: () => void; onEnded: () => void }): DeskItem {
  return {
    key: unownedKey(w),
    label: w.name,
    taskWorker: w.worker,
    status: "tmux window",
    heading: (
      <span className="win-name" title={`${w.name}${w.worker ? ` on ${w.worker}` : ""}: a tmux window Code Factory doesn't own`}>
        {w.name}
      </span>
    ),
    content: <JobTerminal jobId={unownedKey(w)} tmuxWindow={w.id} tmuxWorker={w.worker} copyNotice name={w.name} focusTick={p.focusTick} fullScreen={p.fullScreen} onFocused={p.onFocused} onEnded={p.onEnded} />,
    closable: true,
  };
}

// JobDetails is what a phone's Windows row shows of a job beyond its name, repo, status and worker, as the
// Terminals view's row does: its issue links, its use figures while live, its pull request, its error and its base's notice.
export function JobDetails({ job }: { job: Job }): ReactNode {
  return (
    <>
      <IssueLinks repo={job.repo} numbers={job.numbers} />
      {job.live && <UseFigures use={job.resources} />}
      <PullRequestLink job={job} />
      {job.error && <span className="win-row-error"> {job.error}</span>}
      <BaseNotice of={job} />
    </>
  );
}
