import { type ReactNode, useContext } from "react";
import { type BlankTerminal, closeTerminal, type Job, type NeedsYou, pullUrl, type Window } from "./api";
import { useConsole } from "./consoleState";
import type { DeskItem } from "./desktop/Desktop";
import { BaseNotice } from "./BaseNotice";
import { IssueLinks } from "./IssueLink";
import { JobMachine, TerminalMachine } from "./JobMachine";
import { MergeButton, MergeTerminalButton, PullRequestAnchor, PullRequestLink } from "./Merge";
import { statusWord } from "./statusWords";
import { NothingToBuildButtons } from "./NothingToBuild";
import { OpenInClaude } from "./OpenInClaude";
import { iconLook, PendingButton } from "./Pending";
import { UseFigures } from "./Resources";
import { CloseIcon, WindowButton } from "./RowIcons";
import { ClearFinishedButton, DismissButton, StopButton, UnknownWindows } from "./Stop";
import { JobTerminal, TerminalAllowed } from "./Terminal";

// Blank terminals: a shell (in a repo's checkout) or a Claude Code session (in a worktree of its own) opened by hand, in a tmux window of their own:
// the session has no prompt, but a triage terminal's (Start triage) starts with /triage <n>, and a review terminal's
// (Review) by reviewing its pull request. Not jobs: no claim, no slot. Each is on the desktop while it runs, and its Close kills its window.
// The side panel's Terminals view lists them with the jobs, by repo.

// The key of a blank terminal on the desktop and in the layout.
export const blankKey = (t: BlankTerminal) => `term:${t.id}`;

const KIND: Record<BlankTerminal["kind"], string> = { shell: "shell", claude: "Claude" };

// OpenTerminal is a repo panel's Open terminal control: a shell in the repo's checkout, or Claude with no prompt in a worktree of its own (a
// triage terminal, whose first prompt is /triage <n>, opens from the Triage section's Start triage instead, and a review
// terminal from an open pull request's Review).
// Both are disabled with why, when no terminal opens on the machine picked. Not on a device that may not open the live terminal.
// children is the menu that picks the machine, which leads the row, and shows on such a device too. The two buttons are one
// group, which wraps whole.
export function OpenTerminal({
  repo,
  why,
  onOpen,
  children,
}: {
  repo: string;
  why?: string;
  onOpen: (repo: string, kind: BlankTerminal["kind"]) => Promise<void>;
  children?: ReactNode;
}) {
  if (!useContext(TerminalAllowed)) return children ? <p>{children}</p> : null;
  return (
    <p>
      {children || <span>Open terminal:</span>}{" "}
      <span className="terminal-buttons">
        <PendingButton aria-label={`Open a shell in ${repo}`} busyLabel="Opening…" disabled={!!why} title={why} onClick={() => onOpen(repo, "shell")}>
          Shell
        </PendingButton>
        <PendingButton aria-label={`Open Claude in ${repo}`} busyLabel="Opening…" disabled={!!why} title={why} onClick={() => onOpen(repo, "claude")}>
          Claude
        </PendingButton>
      </span>
    </p>
  );
}

// CloseTerminalButton kills a blank terminal's window. icon draws it as an icon, for the Terminals view's rows; elsewhere
// it says Close.
export function CloseTerminalButton({ terminal, icon = false }: { terminal: BlankTerminal; icon?: boolean }) {
  const { act } = useConsole();
  return (
    <PendingButton aria-label={`Close ${terminal.name}`} busyLabel="Closing…" onClick={() => act(() => closeTerminal(terminal.id))} {...(icon && iconLook("Close"))}>
      {icon ? <CloseIcon /> : "Close"}
    </PendingButton>
  );
}

// TerminalsView is the side panel's Terminals view: everything running in code-factory's tmux, grouped by repo.
// Each repo that has any gets a heading, then its jobs (with their issue links, status, resources, pull request, Show
// window, Merge and Stop or Dismiss), then its blank terminals (Show window brings the window in front, Close kills
// it), every row laid out alike (Row). Repos come in the state's order, alphabetical by owner/name; a job or terminal of a repo no longer
// in the config comes after them. Clear finished sits on top while a job has finished, and Other windows (no job or
// blank terminal owns them) at the bottom.
export function TerminalsView({
  repos,
  jobs,
  terminals,
  windows,
  onShowJob,
  onShowTerminal,
}: {
  repos: string[]; // the config's repos, sorted alphabetically by the server (State.repos)
  jobs: Job[];
  terminals: BlankTerminal[];
  windows: Window[]; // the tmux windows no job or blank terminal owns
  onShowJob: (j: Job) => void;
  onShowTerminal: (t: BlankTerminal) => void;
}) {
  const names = [...repos];
  for (const r of [...jobs.map((j) => j.repo), ...terminals.map((t) => t.repo)]) if (!names.includes(r)) names.push(r);
  const groups = names
    .map((repo) => ({ repo, jobs: jobs.filter((j) => j.repo === repo), terminals: terminals.filter((t) => t.repo === repo) }))
    .filter((g) => g.jobs.length > 0 || g.terminals.length > 0);
  if (groups.length === 0 && windows.length === 0) return <p>Nothing is running.</p>;
  return (
    <>
      {jobs.some((j) => !j.live) && (
        <p>
          <ClearFinishedButton />
        </p>
      )}
      {groups.map((g) => (
        <RepoGroup key={g.repo} {...g} onShowJob={onShowJob} onShowTerminal={onShowTerminal} />
      ))}
      <UnknownWindows windows={windows} />
    </>
  );
}

function RepoGroup({
  repo,
  jobs,
  terminals,
  onShowJob,
  onShowTerminal,
}: {
  repo: string;
  jobs: Job[];
  terminals: BlankTerminal[];
  onShowJob: (j: Job) => void;
  onShowTerminal: (t: BlankTerminal) => void;
}) {
  return (
    <section aria-label={`Running in ${repo}`}>
      <h2>{repo}</h2>
      {jobs.length > 0 && (
        <ul aria-label="Jobs">
          {jobs.map((j) => (
            <Row
              key={j.id}
              name={j.name}
              buttons={
                <>
                  {j.live && <WindowButton does="Show window" of={j.name} onClick={() => onShowJob(j)} />}
                  <MergeButton job={j} />
                  {j.nothingToBuild ? <NothingToBuildButtons job={j} /> : j.live ? <StopButton job={j} icon /> : <DismissButton job={j} icon />}
                </>
              }
            >
              <JobMachine job={j} />
              <span>
                <IssueLinks repo={j.repo} numbers={j.numbers} />
              </span>{" "}
              <span data-status={j.status}>{statusWord(j.status)}</span>
              {j.live && <UseFigures use={j.resources} />}
              <PullRequestLink job={j} />
              {j.error && <span> {j.error}</span>}
              <BaseNotice of={j} />
            </Row>
          ))}
        </ul>
      )}
      {terminals.length > 0 && (
        <ul aria-label="Terminals">
          {terminals.map((t) => (
            <Row
              key={t.id}
              name={t.name}
              buttons={
                <>
                  <WindowButton does="Show window" of={t.name} onClick={() => onShowTerminal(t)} />
                  <CloseTerminalButton terminal={t} icon />
                </>
              }
            >
              <TerminalMachine terminal={t} />
              <span>{KIND[t.kind]}</span> <MergedMark terminal={t} /> <NeedsYouMark terminal={t} />
              <UseFigures use={t.resources} /> <BaseNotice of={t} />
            </Row>
          ))}
        </ul>
      )}
    </section>
  );
}

// Row is a job's or blank terminal's row: its name with its buttons at the right edge, then the rest of it below, so
// that however long the text is it never moves them. A name too long for the line is cut short, and its tooltip has it
// in full.
function Row({ name, buttons, children }: { name: string; buttons: ReactNode; children: ReactNode }) {
  return (
    <li>
      <div className="run-head">
        <span className="run-name" title={name}>
          {name}
        </span>
        <span className="run-buttons">{buttons}</span>
      </div>
      <div className="run-facts">{children}</div>
    </li>
  );
}

// NeedsYouMark is a Claude terminal's "needs you", as a job's status shows it, while it waits on you.
function NeedsYouMark({ terminal }: { terminal: BlankTerminal }) {
  if (!terminal.waitKind) return null;
  return <span data-status="needs-you">{statusWord("needs-you")}</span>;
}

// MergedMark says a review terminal's pull request has merged. The terminal stays open until you close it.
function MergedMark({ terminal }: { terminal: BlankTerminal }) {
  if (!terminal.merged) return null;
  return <span data-status="merged">{statusWord("merged")}</span>;
}

// TerminalDetails is what a phone's Windows row shows of a blank terminal beyond its name, repo, status and worker: a
// triage terminal's issue link, a review terminal's pull request link, its use figures, and its base's notice.
export function TerminalDetails({ terminal: t }: { terminal: BlankTerminal }) {
  return (
    <>
      {t.issue && <IssueLinks repo={t.repo} numbers={[t.issue]} />}
      {t.pullRequest && <PullRequestAnchor href={pullUrl(t.repo, t.pullRequest)} number={t.pullRequest} />}
      <UseFigures use={t.resources} />
      <BaseNotice of={t} />
    </>
  );
}

// blankWindow is a blank terminal's window on the desktop: its name, its kind, merged once a review terminal's pull request is, needs you while
// it waits, Merge while a review terminal's can be clicked, Open in Claude for a Claude, and Close in the title bar.
export function blankWindow(
  t: BlankTerminal,
  p: { focusTick: number; fullScreen: boolean; onFocused: () => void; onEnded: () => void },
): DeskItem {
  return {
    key: blankKey(t),
    // The window's accessible name has the worker; its taskbar button takes name and worker apart.
    label: t.worker ? `${t.name} on ${t.worker}` : t.name,
    name: t.name,
    repo: t.repo,
    status: t.waitKind ? statusWord("needs-you") : t.merged ? statusWord("merged") : KIND[t.kind],
    statusKey: t.waitKind ? "needs-you" : t.merged ? "merged" : undefined,
    worker: t.worker,
    details: (t.resources || t.issue || t.pullRequest || t.notice) && <TerminalDetails terminal={t} />,
    heading: (
      <>
        <span className="win-name" title={`${t.name}: a blank ${KIND[t.kind]} in ${t.repo}${t.worker ? ` on ${t.worker}` : ""}`}>
          {t.name}
        </span>
        <TerminalMachine terminal={t} />
        <span>{KIND[t.kind]}</span>
        <MergedMark terminal={t} />
        <NeedsYouMark terminal={t} />
        <MergeTerminalButton terminal={t} />
        {t.kind === "claude" && <OpenInClaude name={t.name} of={{ terminal: t.id }} />}
        <CloseTerminalButton terminal={t} />
      </>
    ),
    content: <JobTerminal target={{ kind: "blank", id: t.id }} copyNotice={t.kind === "shell"} claude={t.kind === "claude"} name={t.name} focusTick={p.focusTick} fullScreen={p.fullScreen} onFocused={p.onFocused} onEnded={p.onEnded} />,
  };
}

// WaitsWhy says why a job waits on you, and what to know before answering, as a Windows list row says it.
function WaitsWhy({ waits }: { waits?: NeedsYou }) {
  if (!waits?.why) return null;
  return (
    <span className="win-row-why">
      {waits.why}
      {waits.note && ` ${waits.note}`}
    </span>
  );
}

// FinishedJobs is a phone's Finished section, after the Windows list's rows: every job that isn't live (merged,
// failed, stopped, ...), each with its status, issue links, pull request, error, Merge where it applies and Dismiss,
// and Clear finished on top. What the Terminals view shows of them on a wide screen. A job that waits on you says why,
// as a Windows list row does (it has no row there). Nothing with none.
export function FinishedJobs({
  jobs,
  waiting = [],
}: {
  jobs: Job[]; // the jobs that aren't live
  waiting?: NeedsYou[]; // what waits on you, as Needs you lists them
}) {
  if (jobs.length === 0) return null;
  return (
    <section className="win-finished" aria-label="Finished">
      <div className="win-finished-head">
        <h2>Finished</h2>
        <ClearFinishedButton />
      </div>
      <ul className="win-list">
        {jobs.map((j) => (
          <li key={j.id} className="win-finished-row">
            <span className="win-row-main">
              <span className="win-row-name">{j.name}</span>
              <span className="win-row-meta">
                <span>{j.repo}</span>
                <JobMachine job={j} />
              </span>
              <WaitsWhy waits={waiting.find((n) => n.job === j.id)} />
              <span className="win-row-details">
                <IssueLinks repo={j.repo} numbers={j.numbers} />
                <PullRequestLink job={j} />
                {j.error && <span className="win-row-error"> {j.error}</span>}
                <BaseNotice of={j} />
              </span>
            </span>
            <span className="win-row-status" data-status={j.status}>
              {statusWord(j.status)}
            </span>
            <span className="win-finished-actions">
              <MergeButton job={j} />
              <DismissButton job={j} />
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
