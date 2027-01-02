import { createContext, type ReactNode, useContext, useState } from "react";
import { type BlankTerminal, closeTerminal, type Job, type NeedsYou, pullUrl, setSkipCloseTerminalConfirm, type Window } from "./api";
import { useStartWords } from "./cloning";
import { useConsole } from "./consoleState";
import type { DeskItem } from "./desktop/Desktop";
import { useNarrow } from "./desktop/narrow";
import { BaseNotice } from "./BaseNotice";
import { IssueLinks } from "./IssueLink";
import { JobMachine, TerminalMachine } from "./JobMachine";
import { NotResponding } from "./NotResponding";
import { MergeButton, MergeTerminalButton, PullRequestAnchor, PullRequestLink } from "./Merge";
import { Modal } from "./Modal";
import { statusWord } from "./statusWords";
import { NothingToBuildButtons } from "./NothingToBuild";
import { OpenInClaude } from "./OpenInClaude";
import { errorMessage, iconLook, PendingButton, usePending } from "./Pending";
import { swallowSecondClick } from "./popover";
import { UseFigures } from "./Resources";
import { CloseIcon, WINDOW_CLOSE, WindowButton } from "./RowIcons";
import { ClearFinishedButton, DismissButton, ResumeButton, StopButton, UnknownWindows } from "./Stop";
import { JobTerminal, TerminalAllowed } from "./Terminal";
import { MachineIcon } from "./MachineIcon";

// Blank terminals: a shell (in a repo's checkout) or a Claude Code session (in a worktree of its own) opened by hand, in a tmux window of their own:
// the session has no prompt, but a triage terminal's (Start triage) starts with /triage <n>, an explain terminal's (Explain) by explaining its issue, and a review terminal's
// (Review) by reviewing its pull request. Not jobs: no claim, no slot. Each is on the desktop while it runs, and its Close kills its window.
// The side panel's Terminals view lists them with the jobs, by repo.

// The key of a blank terminal on the desktop and in the layout.
export const blankKey = (t: BlankTerminal) => `term:${t.id}`;

const KIND: Record<BlankTerminal["kind"], string> = { shell: "shell", claude: "Claude" };

// OpenTerminal is a repo panel's Open terminal control: a shell in the repo's checkout, or Claude with no prompt in a worktree of its own (a
// triage terminal, whose first prompt is /triage <n>, opens from the Triage section's Start triage instead, an explain terminal from a human or waiting issue's Explain, and a review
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
  const opening = useStartWords(repo, "Opening…");
  if (!useContext(TerminalAllowed)) return children ? <p>{children}</p> : null;
  return (
    <p>
      {children || <span>Open terminal:</span>}{" "}
      <span className="terminal-buttons">
        <PendingButton aria-label={`Open a shell in ${repo}`} busyLabel={opening} disabled={!!why} title={why} onClick={() => onOpen(repo, "shell")}>
          Shell
        </PendingButton>
        <PendingButton aria-label={`Open Claude in ${repo}`} busyLabel={opening} disabled={!!why} title={why} onClick={() => onOpen(repo, "claude")}>
          Claude
        </PendingButton>
      </span>
    </p>
  );
}

// SkipCloseConfirm is whether closing a terminal goes without its dialog: Don't show this again, kept in the config.
export const SkipCloseConfirm = createContext(false);

// CloseTerminalButton is an X that kills a blank terminal's window, once its dialog is confirmed. titleBar is for the
// far right of the window's title bar: it looks like the window controls beside it, and why the close failed goes before
// it, as a full window covers the page's problem line.
export function CloseTerminalButton({ terminal, titleBar = false }: { terminal: BlankTerminal; titleBar?: boolean }) {
  const { act } = useConsole();
  const skip = useContext(SkipCloseConfirm);
  const [asking, setAsking] = useState(false);
  const [failed, setFailed] = useState<string | null>(null);
  const [closing, run] = usePending();
  // dontAsk saves the choice first. The terminal closes even when that is refused; the problem line says why, since the
  // window goes.
  const close = (dontAsk: boolean) =>
    run(() =>
      act(async () => {
        setFailed(null);
        const problems: string[] = [];
        if (dontAsk) await setSkipCloseTerminalConfirm(true).catch((err: unknown) => problems.push(`Couldn't save "Don't show this again": ${errorMessage(err)}`));
        await closeTerminal(terminal.id).catch((err: unknown) => {
          if (titleBar) setFailed(errorMessage(err));
          else problems.push(errorMessage(err));
        });
        if (problems.length > 0) throw new Error(problems.join(". "));
      }),
    );
  return (
    <>
      {failed && (
        <span role="alert" title={failed}>
          {failed}
        </span>
      )}
      <PendingButton
        aria-label={`Close ${terminal.name}`}
        busyLabel="Closing…"
        pending={closing}
        // Without the dialog, a double-click's second click would close the terminal whose X takes this one's place.
        onClickCapture={skip ? swallowSecondClick : undefined}
        onClick={() => (skip ? close(false) : setAsking(true))}
        {...iconLook("Close")}
        {...(titleBar && { className: WINDOW_CLOSE })}
      >
        <CloseIcon />
      </PendingButton>
      <Modal open={asking} onClose={() => setAsking(false)} title={`Close ${terminal.name}?`}>
        <ConfirmClose
          terminal={terminal}
          onCancel={() => setAsking(false)}
          onConfirm={(dontAsk) => {
            setAsking(false);
            void close(dontAsk);
          }}
        />
      </Modal>
    </>
  );
}

// ConfirmClose is what the dialog says before a terminal closes. A shell has no worktree to lose (it works in the
// repo's checkout), and a phone no Minimize.
function ConfirmClose({ terminal, onCancel, onConfirm }: { terminal: BlankTerminal; onCancel: () => void; onConfirm: (dontAsk: boolean) => void }) {
  const [dontAsk, setDontAsk] = useState(false);
  const narrow = useNarrow();
  return (
    <>
      <p>
        Closing this terminal ends it and whatever is running in it.
        {terminal.kind === "claude" && " Its worktree and local branch are removed, unless they hold changes or commits that aren't pushed."}
        {terminal.pullRequest && " A local branch you had before stays."}
      </p>
      {!narrow && <p>To put the window away without ending it, use Minimize.</p>}
      <label>
        <input type="checkbox" checked={dontAsk} onChange={(e) => setDontAsk(e.target.checked)} /> Don't show this again
      </label>
      <div className="actions modal-actions">
        <button type="button" onClick={onCancel}>
          Cancel
        </button>
        <button type="button" className="danger" onClick={() => onConfirm(dontAsk)}>
          Close terminal
        </button>
      </div>
    </>
  );
}

// TerminalsView is the side panel's Terminals view: everything running in code-factory's tmux, grouped by repo.
// Each repo that has any gets a heading, then its jobs (with their issue links, status, resources, pull request, Show
// window, Merge, and Stop, or Resume and Dismiss), then its blank terminals (Show window brings the window in front, Close kills
// it), every row laid out alike (Row). Repos come in the state's order, alphabetical by owner/name; a job or terminal of a repo no longer
// in the config comes after them. Clear finished sits on top while a job has finished, and Other windows (no job or
// blank terminal owns them) at the bottom.
export function TerminalsView({
  repos,
  jobs,
  terminals,
  windows,
  onShowJob,
  onResumed,
  onShowTerminal,
}: {
  repos: string[]; // the config's repos, sorted alphabetically by the server (State.repos)
  jobs: Job[];
  terminals: BlankTerminal[];
  windows: Window[]; // the tmux windows no job or blank terminal owns
  onShowJob: (j: Job) => void;
  onResumed: (j: Job) => void; // Resume was clicked on the job here, and it is working again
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
        <RepoGroup key={g.repo} {...g} onShowJob={onShowJob} onResumed={onResumed} onShowTerminal={onShowTerminal} />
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
  onResumed,
  onShowTerminal,
}: {
  repo: string;
  jobs: Job[];
  terminals: BlankTerminal[];
  onShowJob: (j: Job) => void;
  onResumed: (j: Job) => void;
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
              worker={j.worker}
              buttons={
                <>
                  {j.live && <WindowButton does="Show window" of={j.name} onClick={() => onShowJob(j)} />}
                  <MergeButton job={j} />
                  <ResumeButton job={j} icon onResumed={onResumed} />
                  {j.nothingToBuild ? <NothingToBuildButtons job={j} /> : j.live ? <StopButton job={j} /> : <DismissButton job={j} icon />}
                </>
              }
            >
              <JobMachine job={j} />
              <span>
                <IssueLinks repo={j.repo} numbers={j.numbers} />
              </span>{" "}
              <span data-status={j.status}>{statusWord(j.status)}</span>
              <NotResponding of={j} />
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
              worker={t.worker}
              buttons={
                <>
                  <WindowButton does="Show window" of={t.name} onClick={() => onShowTerminal(t)} />
                  <CloseTerminalButton terminal={t} />
                </>
              }
            >
              <TerminalMachine terminal={t} />
              <span>{KIND[t.kind]}</span> <MergedMark terminal={t} /> <NeedsYouMark terminal={t} /> <NotResponding of={t} />
              <UseFigures use={t.resources} /> <BaseNotice of={t} />
            </Row>
          ))}
        </ul>
      )}
    </section>
  );
}

// Row is a job's or blank terminal's row: its machine's icon and its name, with its buttons at the right edge, then the rest of it below, so
// that however long the text is it never moves them. A name too long for the line is cut short, and its tooltip has it
// in full.
function Row({ name, worker, buttons, children }: { name: string; worker?: string; buttons: ReactNode; children: ReactNode }) {
  return (
    <li>
      <div className="run-head">
        <span className="run-name" title={name}>
          <MachineIcon worker={worker} />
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

// TerminalDetails is what a phone's Windows row shows of a blank terminal beyond its name, repo, status and worker: that
// it isn't responding, a triage or explain terminal's issue link, a review terminal's pull request link, its use figures, and its notice.
export function TerminalDetails({ terminal: t }: { terminal: BlankTerminal }) {
  return (
    <>
      <NotResponding of={t} />
      {t.issue && <IssueLinks repo={t.repo} numbers={[t.issue]} />}
      {t.pullRequest && <PullRequestAnchor href={pullUrl(t.repo, t.pullRequest)} number={t.pullRequest} />}
      <UseFigures use={t.resources} />
      <BaseNotice of={t} />
    </>
  );
}

// blankWindow is a blank terminal's window on the desktop: its name, its kind, merged once a review terminal's pull request is, needs you while
// it waits, Merge while a review terminal's can be clicked, Open in Claude for a Claude, and Close, the X that ends it, last in the title bar.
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
    details: (t.notResponding || t.resources || t.issue || t.pullRequest || t.notice) && <TerminalDetails terminal={t} />,
    heading: (
      <>
        <span className="win-name" title={`${t.name}: a blank ${KIND[t.kind]} in ${t.repo}${t.worker ? ` on ${t.worker}` : ""}`}>
          {t.name}
        </span>
        <TerminalMachine terminal={t} />
        <span>{KIND[t.kind]}</span>
        <MergedMark terminal={t} />
        <NeedsYouMark terminal={t} />
        <NotResponding of={t} />
        <MergeTerminalButton terminal={t} />
        {t.kind === "claude" && <OpenInClaude name={t.name} of={{ terminal: t.id }} />}
      </>
    ),
    closeButton: <CloseTerminalButton terminal={t} titleBar />,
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
// failed, stopped, ...), each with its status, issue links, pull request, error, Merge and Resume where they apply, Dismiss,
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
              <ResumeButton job={j} />
              <DismissButton job={j} />
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
