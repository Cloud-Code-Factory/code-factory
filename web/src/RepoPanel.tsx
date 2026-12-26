import { useContext, useEffect, useLayoutEffect, useRef, useState } from "react";
import { AccountSelect } from "./Accounts";
import { AutoControls } from "./Auto";
import { type Account, type BlankTerminal, type Job, type Machine, type MissingLabel, type Model, numbers, type QueueItem, type RepoEdit, type RepoState, type TriageIssue } from "./api";
import { IssueLink, IssueLinks } from "./IssueLink";
import { statusWord } from "./statusWords";
import { MineSwitch, noneShown, underMine, useMine } from "./Mine";
import { OpenPullRequestsSection } from "./OpenPullRequests";
import { PendingButton } from "./Pending";
import { PopoverIcon } from "./PopoverIcon";
import { FILTER_FROM, Filter, HEAD, itemMatches, key, matcher, SectionHeading, useShown } from "./QueueSections";
import { RepoSettings } from "./Repos";
import { TerminalAllowed } from "./Terminal";
import { OpenTerminal } from "./Terminals";

type Act = (repo: string, it: QueueItem) => Promise<void>;
// StartAct is Start by hand: worker is the machine picked ("" this machine), left out when there is no choice; anyway
// is Start anyway, of a spec with no tickets yet that is held out.
type StartAct = (repo: string, it: QueueItem, worker?: string, anyway?: boolean) => Promise<void>;

// A repo's panel: its queue (specs, then issue groups) with Start and Skip, the issues held out and why, and what
// the operator skipped, with Unskip, its triage queue, with Start triage, and its open pull requests, each a collapsible
// section (see Sections). With more than one account, its Start
// on shows the repo's account, and picking another saves it as the repo's (as its settings' Account does), so Auto and
// Start by hand both start jobs on it; jobs already running keep theirs. With workers, its Machine picks where Start by
// hand starts a job: Auto's pick until you pick another (a worker, when Auto has none for a repo on workers only), each machine that can't take it now marked with why, and a ?
// icon whose popover says that Start on picks the account and Machine where it runs, and that Auto follows Where jobs run. Its Open terminal control opens a blank terminal in its
// checkout, Start triage a triage terminal, and Review a review terminal, on the machine the picker shows: only a worker that is unreachable or being set up, or
// a worker of a repo that may not run on workers, is disabled, so one kept from jobs (at its sessions at once, say) still opens terminals, and Start waits for a machine
// that can take the job. The side panel's Terminals view lists the open ones.
//
// Its header toggles it between open and collapsed. Until the operator toggles it by hand it follows defaultOpen (App
// opens the repo of the latest started job); a hand toggle is kept in this browser (see loadOpen). Collapsed, the
// header sums the repo up, and the body is hidden but stays mounted, so a choice made in it is still there.
export function RepoPanel({
  repo,
  defaultOpen = true,
  onReveal,
  jobs = [],
  accounts = [],
  defaultModel,
  onStart,
  onSkip,
  onUnskip,
  onAuto,
  onSave = async () => {},
  onCreateLabel = async () => {},
  onOpenTerminal = async () => {},
  onTriage = async () => {},
  onReview = async () => {},
  onShowTerminal = () => {},
  onShowJob = () => {},
  onProblem = () => {},
  onRemove,
}: {
  repo: RepoState;
  defaultOpen?: boolean; // open unless toggled by hand
  // Given while the card is asked for from elsewhere (a phone's Overview): the card opens if it is collapsed, as its
  // header does it, then this is called with it, once.
  onReveal?: (card: HTMLElement) => void;
  jobs?: Job[]; // its jobs, for the collapsed summary
  accounts?: Account[];
  defaultModel: Model; // what its Settings' Default model is now
  onStart: StartAct;
  onSkip: Act;
  onUnskip: Act;
  onAuto: (repo: string, on: boolean) => Promise<void>;
  onSave?: (repo: string, edit: RepoEdit) => Promise<void>;
  onCreateLabel?: (repo: string, name: string) => Promise<void>;
  // Shell and Claude, Start triage (the issue's triage terminal) and Review (the pull request's review terminal), on the machine the Machine picker shows (worker
  // "" this machine; left out when there is no picker).
  onOpenTerminal?: (repo: string, kind: BlankTerminal["kind"], worker?: string) => Promise<void>;
  onTriage?: (repo: string, issue: number, worker?: string) => Promise<void>;
  onReview?: (repo: string, pullRequest: number, fix: boolean, worker?: string) => Promise<void>;
  onShowTerminal?: (id: string) => void; // Open its terminal: an open triage or review terminal, in front
  onShowJob?: (id: string) => void; // Open its job: the window of the running job that has an open pull request, in front
  onProblem?: (msg: string | null) => void;
  onRemove?: (repo: string) => Promise<void>; // with it, its Settings modal has Remove repo
}) {
  const id = `repo-${repo.name.replace(/[^A-Za-z0-9_-]/g, "-")}`;
  const switches = accounts.length > 1;
  const [saving, setSaving] = useState<string | null>(null); // the Start on account being saved; Start on and Start wait for it
  const [chosen, setChosen] = useState(() => loadOpen(repo.name));
  const machines = repo.machines;
  const [picked, setPicked] = useState<string | null>(null); // the Machine picked by hand; null follows Auto's pick
  const onWorkers = repo.whereJobsRun !== "mac";
  const workersOnly = repo.whereJobsRun === "workers-only";
  // A pick of a machine no longer listed (a worker taken out of the config), or of a worker once the repo may not run
  // on workers, falls back to Auto's pick.
  const kept = picked !== null && machines.some((m) => m.worker === picked) && (picked === "" || onWorkers) ? picked : null;
  // A repo on workers only shows the menu with no workers too: the Mac then takes a job only once it is picked.
  const menu = machines.length > 1 || (workersOnly && machines.length > 0);
  const worker = menu ? (kept ?? machines.find((m) => m.pick)?.worker ?? (workersOnly ? aWorker(machines) : "")) : undefined;
  // Why the machine picked can't take a job started by hand now: Start waits for another pick. That is the
  // server's rule for a start by hand (scheduler.CanTake), not Auto's: only its slots all held, a worker unreachable,
  // or a worker of a repo that may not run on workers. A memory pause or a failed readiness check doesn't stop it.
  const startWhy =
    worker !== undefined
      ? byHandWhy(machines.find((m) => m.worker === worker), onWorkers)
      : menu
        ? "there are no workers: pick the Mac under Machine to start it there"
        : undefined;
  const open = chosen ?? defaultOpen;
  // Terminals open where the Machine picker shows, as Start by hand does.
  const triage = (name: string, issue: number) => onTriage(name, issue, worker);
  const toggle = () => {
    const next = !open;
    setChosen(next);
    saveOpen(repo.name, next);
  };
  const card = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    if (!onReveal || !card.current) return;
    if (open) onReveal(card.current);
    else toggle(); // and once it is open, this runs again
  });
  return (
    <section ref={card} aria-labelledby={id} data-open={open}>
      <div className="repo-head">
        <h2 id={id}>
          <button type="button" className="repo-toggle" aria-expanded={open} aria-controls={`${id}-body`} onClick={toggle}>
            <span aria-hidden="true">{open ? "\u25BE" : "\u25B8"}</span>
            {repo.name}
          </button>
        </h2>
        {!open && <Summary repo={repo} jobs={jobs} />}
        <RepoSettings repo={repo} accounts={accounts} defaultModel={defaultModel} onSave={onSave} onRemove={onRemove} gear />
      </div>
      <div id={`${id}-body`} className="repo-body" hidden={!open}>
        {switches && (
          <p>
            <AccountSelect
              label="Start on"
              accounts={accounts}
              value={saving ?? repo.account}
              disabled={saving !== null}
              onChange={(account) => {
                onProblem(null);
                setSaving(account);
                onSave(repo.name, { account })
                  .catch((err: unknown) => onProblem(err instanceof Error ? err.message : String(err)))
                  .finally(() => setSaving(null));
              }}
            />
          </p>
        )}
        {menu && (
          <MachineSelect machines={machines} mayRunOnWorkers={onWorkers} value={worker} switches={switches} onChange={setPicked} />
        )}
        <AutoControls repo={repo} onAuto={onAuto} />
        {repo.waitingForWorker && (
          <p role="status" className="worker-wait">
            {repo.waitingForWorker}
          </p>
        )}
        <p>
          <span>Merge: {repo.merge === "auto" ? "Auto" : "Ask"}</span>
        </p>
        <OpenTerminal repo={repo.name} onOpen={(name, kind) => onOpenTerminal(name, kind, worker)} />
        {repo.missingLabels.length > 0 && (
          <MissingLabels labels={repo.missingLabels} onCreate={(name) => onCreateLabel(repo.name, name)} />
        )}
        <Sections
          repo={repo}
          id={id}
          starting={saving !== null}
          startWhy={startWhy}
          onStart={(name, it) => onStart(name, it, worker)}
          onStartAnyway={(name, it) => onStart(name, it, worker, true)}
          onSkip={onSkip}
          onUnskip={onUnskip}
          onTriage={triage}
          onReview={(name, pullRequest, fix) => onReview(name, pullRequest, fix, worker)}
          onShowTerminal={onShowTerminal}
          onShowJob={onShowJob}
        />
      </div>
    </section>
  );
}

// aWorker is the worker the Machine menu shows for a repo on workers only while Auto has no pick: the first that can take
// a start by hand, else the first a terminal can open on, else the first; undefined with no workers.
function aWorker(machines: Machine[]): string | undefined {
  const ws = machines.filter((m) => m.worker !== "");
  return (ws.find((m) => !byHandWhy(m, true)) ?? ws.find((m) => !m.unreachable) ?? ws[0])?.worker;
}

// byHandWhy is why Start by hand can't start a job on m now (scheduler.CanTake), or undefined when it can: its slots
// all held, a machine running a capacity test, an unreachable worker, or a worker of a repo that may not run on workers.
function byHandWhy(m: Machine | undefined, mayRunOnWorkers: boolean): string | undefined {
  if (!m) return undefined;
  // m.why is Auto's reason, which can name a readiness check or a memory pause ahead of full slots: name the one that
  // stops a start by hand.
  if (m.unreachable || m.testing || (m.worker !== "" && !mayRunOnWorkers)) return m.why;
  if (m.sessionsAtOnce > 0 && m.slotsHeld >= m.sessionsAtOnce) return m.sessionsAtOnce === 1 ? "its 1 session at once is in use" : `its ${m.sessionsAtOnce} sessions at once are in use`;
  return undefined;
}

// NO_WORKER is the Machine menu's value while it has none: no alias is a "?".
const NO_WORKER = "?";

// MachineSelect is where Start by hand starts a job, and Shell, Claude, Start triage and Review open: this machine first, then
// the workers. One that can't take a job now says why; only a worker that is unreachable or being set up, a machine running a capacity test, or any worker of a repo that may
// not run on workers, is disabled, as no terminal opens there either. With no value (a repo on workers only, and no workers)
// it shows No worker, and that terminals open on the Mac, until the Mac is picked. Its ? icon says what it picks, that Auto doesn't follow it, and whose
// sign-in the job uses, and with switches (a Start on beside it) what Start on picks.
function MachineSelect({
  machines,
  mayRunOnWorkers,
  value,
  switches,
  onChange,
}: {
  machines: Machine[];
  mayRunOnWorkers: boolean;
  value: string | undefined;
  switches: boolean;
  onChange: (worker: string) => void;
}) {
  return (
    <p className="machine-row">
      <label>
        Machine{" "}
        <select value={value ?? NO_WORKER} onChange={(e) => onChange(e.target.value)}>
          {value === undefined && (
            <option value={NO_WORKER} disabled>
              No worker: terminals open on the Mac
            </option>
          )}
          {machines.map((m) => {
            const name = m.worker === "" ? "The Mac" : m.worker;
            return (
              <option key={m.worker} value={m.worker} disabled={!!m.unreachable || !!m.settingUp || !!m.testing || (m.worker !== "" && !mayRunOnWorkers)}>
                {m.why ? `${name}: ${m.why}` : name}
              </option>
            );
          })}
        </select>
      </label>
      <PopoverIcon
        look="help"
        label="About Machine"
        popover={
          <>
            {switches && "Start on picks the account. "}
            Machine is for Start by hand and terminals: it picks where a job you start runs, and where Shell, Claude, Start triage and Review open.
            Auto doesn't follow it: it follows Where jobs run, in the repo's settings.{" "}
            The job uses the account's own sign-in on that machine: its config folder there, signed in on its own.
          </>
        }
      >
        <span aria-hidden="true">?</span>
      </PopoverIcon>
    </p>
  );
}

// Summary is a collapsed repo's header line: its queue (the items Auto waits on counted apart) and live
// jobs (each left out at zero), the needs-you dot while one of its jobs waits on you, and Auto on or off.
function Summary({ repo, jobs }: { repo: RepoState; jobs: Job[] }) {
  const waiting = repo.queue.filter((it) => it.waitsForChange).length;
  const settling = repo.queue.filter((it) => it.settling && !it.waitsForChange).length;
  const ready = repo.queue.length - waiting - settling;
  const live = jobs.filter((j) => j.live).length;
  const needsYou = jobs.some((j) => j.waitsOnYou);
  return (
    <span className="repo-summary" aria-label="Summary">
      {needsYou && <span className="needs-dot" role="img" aria-label="Needs you" title="Needs you" />}
      {ready > 0 && <span>{ready} ready</span>}
      {waiting > 0 && <span>{waiting} waiting for a change</span>}
      {settling > 0 && <span>{settling} waiting for tickets to settle</span>}
      {live > 0 && <span>{live} live</span>}
      <span>Auto {repo.auto ? "on" : "off"}</span>
    </span>
  );
}

// A repo toggled by hand keeps its state in this browser, all repos under one versioned key, in the style of the side
// panel's. A browser that keeps nothing toggles for the visit only.
const KEY = "code-factory.repos.v1";

function loadAll(): Record<string, boolean> {
  try {
    const v: unknown = JSON.parse(window.localStorage.getItem(KEY) ?? "{}");
    return v && typeof v === "object" ? (v as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

function loadOpen(repo: string): boolean | undefined {
  const v = loadAll()[repo];
  return typeof v === "boolean" ? v : undefined;
}

function saveOpen(repo: string, open: boolean) {
  try {
    window.localStorage.setItem(KEY, JSON.stringify({ ...loadAll(), [repo]: open }));
  } catch {
    /* not kept: this visit's choice still holds */
  }
}

// AutoWaits marks an item Auto leaves alone for now, and says why and how to get it going: its title is the tooltip, and
// its label what a screen reader (or a touch) gets.
function AutoWaits({ badge, why }: { badge: string; why: string }) {
  return (
    <span className="auto-waits" role="img" aria-label={why} title={why} tabIndex={0}>
      {badge}
    </span>
  );
}

// WaitsForChange marks an item Auto won't start again until something on it changes.
function WaitsForChange({ job }: { job: string }) {
  const why =
    `Auto won't start this again until something on it changes: its last job, ${job}, ended with no pull request. ` +
    "Click Start to run it now, or change the issue (a label, a comment) and Auto will try again.";
  return <AutoWaits badge="waiting for a change" why={why} />;
}

// SETTLING is why Auto leaves a spec alone while its tickets settle (its settling).
const SETTLING =
  "Auto won't start this spec until 5 minutes after its newest ticket was created, as more tickets may be on the way. " +
  "Click Start to run it now.";

function Item({ repo, item }: { repo: string; item: QueueItem }) {
  const waits = (
    <>
      {item.waitsForChange && <WaitsForChange job={item.waitsForChange} />}
      {item.settling && <AutoWaits badge="waiting for its tickets to settle" why={SETTLING} />}
    </>
  );
  if (item.kind === "spec") {
    return (
      <div>
        <span>
          {item.number !== undefined && <IssueLink repo={repo} number={item.number} />}
          {waits}
        </span>
        <span>{item.title}</span>
      </div>
    );
  }
  return (
    <div>
      <span>
        Issues <IssueLinks repo={repo} numbers={numbers(item)} />
        {waits}
      </span>
      <ul>
        {(item.issues ?? []).map((is) => (
          <li key={is.number}>
            <IssueLink repo={repo} number={is.number} /> {is.title}
          </li>
        ))}
      </ul>
    </div>
  );
}

const ROLE: Record<MissingLabel["role"], string> = {
  ready: "marks work ready",
  inProgress: "claims work for a job: Start is refused until it exists",
  triage: "marks issues waiting for triage",
};

// MissingLabels lists the repo's labels GitHub hasn't got, each with a Create button: code-factory creates a label
// only on this click.
export function MissingLabels({ labels, onCreate }: { labels: MissingLabel[]; onCreate: (name: string) => Promise<void> }) {
  const create = (l: MissingLabel) => (
    <PendingButton aria-label={`Create ${l.name}`} busyLabel="Creating…" onClick={() => onCreate(l.name)}>
      Create
    </PendingButton>
  );
  return (
    <>
      {labels.length > 0 && (
        <>
          <h3>Missing labels</h3>
          <ul aria-label="Missing labels">
            {labels.map((l) => (
              <li key={l.name}>
                The label {l.name} isn't on GitHub. It {ROLE[l.role]}. {create(l)}
              </li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}

// Sections is a repo's queue, held out, skipped, triage and open pull requests, each a collapsible section whose heading
// counts it. While the queue isn't read (being read, or its read failed) a line says so in place of the first three; the
// server then lists only the issues whose triage terminal is open, so Open its terminal stays offered, and the open pull
// requests, which are read on their own. The
// queue shows its first HEAD items until Show all; past FILTER_FROM items in all, a filter narrows them all at once (and
// lifts the queue's head, so every match shows). An open section taller than the panel allows scrolls inside itself.
function Sections({
  repo,
  id,
  starting,
  startWhy,
  onStart,
  onStartAnyway,
  onSkip,
  onUnskip,
  onTriage,
  onReview,
  onShowTerminal,
  onShowJob,
}: {
  repo: RepoState;
  id: string;
  starting: boolean; // a Start on account is being saved: Start waits for it
  startWhy?: string; // why the Machine picked can't take a job now: Start waits for another pick
  onStart: Act;
  onStartAnyway: Act; // a spec with no tickets yet, held out, as an issue job of its own
  onSkip: Act;
  onUnskip: Act;
  onTriage: (repo: string, issue: number) => Promise<void>;
  onReview: (repo: string, pullRequest: number, fix: boolean) => Promise<void>;
  onShowTerminal: (id: string) => void;
  onShowJob: (id: string) => void;
}) {
  const unread = repo.queueReading || !!repo.error;
  const items = unread ? [] : repo.queue;
  const held = unread ? [] : repo.held;
  const skipped = unread ? [] : repo.skipped;
  const triage = repo.triage;
  const pulls = repo.pullRequests;
  // What each section's own All / Mine switch leaves.
  const [triageMine, setTriageMine] = useMine("triage", repo.name);
  const triageListed = triageMine ? triage.filter(underMine) : triage;
  const [pullsMine, setPullsMine] = useMine("pulls", repo.name);
  const pullsListed = pullsMine ? pulls.filter(underMine) : pulls;
  const [pullsOpen, setPullsOpen] = useShown(repo.name, "pulls");
  const [triageOpen, setTriageOpen] = useShown(repo.name, "triage");
  const [queueOpen, setQueueOpen] = useShown(repo.name, "queue");
  const [heldOpen, setHeldOpen] = useShown(repo.name, "held");
  const [skippedOpen, setSkippedOpen] = useShown(repo.name, "skipped");
  const [all, setAll] = useShown(repo.name, "all");
  const [filter, setFilter] = useState("");
  const filterable = items.length + held.length + skipped.length + triage.length + pulls.length > FILTER_FROM;
  // A filter box that hides (the repo down to FILTER_FROM items or fewer) takes its filter with it.
  useEffect(() => {
    if (!filterable) setFilter("");
  }, [filterable]);
  const m = filterable ? matcher(filter) : null;
  // Typing a filter opens each section it matches in, so a match in Held out or Skipped (why #57 isn't queued, say)
  // shows without a click.
  const onFilter = (v: string) => {
    setFilter(v);
    const next = matcher(v);
    if (!next) return;
    if (!queueOpen && items.some((it) => itemMatches(it, next))) setQueueOpen(true);
    if (!heldOpen && held.some((is) => next(is.number, is.title))) setHeldOpen(true);
    if (!skippedOpen && skipped.some((it) => itemMatches(it, next))) setSkippedOpen(true);
    if (!triageOpen && triageListed.some((is) => next(is.number, is.title))) setTriageOpen(true);
    if (!pullsOpen && pullsListed.some((pr) => next(pr.number, pr.title))) setPullsOpen(true);
  };
  const queue = m ? items.filter((it) => itemMatches(it, m)) : items;
  const heldShown = m ? held.filter((is) => m(is.number, is.title)) : held;
  const skippedShown = m ? skipped.filter((it) => itemMatches(it, m)) : skipped;
  const triageShown = m ? triageListed.filter((is) => m(is.number, is.title)) : triageListed;
  const pullsShown = m ? pullsListed.filter((pr) => m(pr.number, pr.title)) : pullsListed;
  const rows = !m && !all ? queue.slice(0, HEAD) : queue;
  return (
    <>
      {filterable && <Filter value={filter} onChange={onFilter} />}
      {unread ? (
        <p role="status">{repo.queueReading ? "Reading issues from GitHub…" : repo.error}</p>
      ) : (
        <>
          <SectionHeading id={`${id}-queue`} name="Queue" open={queueOpen} onToggle={() => setQueueOpen(!queueOpen)} shown={queue.length} total={items.length} filtering={m !== null} />
          {queueOpen &&
            (items.length === 0 ? (
              <p id={`${id}-queue`}>Nothing ready.</p>
            ) : queue.length === 0 ? (
              <p id={`${id}-queue`}>No match.</p>
            ) : (
              <>
                <ol aria-label="Queue" id={`${id}-queue`} className="section-scroll">
                  {rows.map((it) => (
                    <li key={key(it)}>
                      <Item repo={repo.name} item={it} />
                      <PendingButton aria-label={`Start ${refs(it)}`} busyLabel="Starting…" disabled={starting || !!startWhy} title={startWhy} onClick={() => onStart(repo.name, it)}>
                        Start
                      </PendingButton>
                      <PendingButton aria-label={`Skip ${refs(it)}`} busyLabel="Skipping…" onClick={() => onSkip(repo.name, it)}>
                        Skip
                      </PendingButton>
                    </li>
                  ))}
                </ol>
                {!m && queue.length > HEAD && (
                  <p className="section-more">
                    <button type="button" onClick={() => setAll(!all)}>
                      {all ? "Show fewer" : `Show all ${queue.length}`}
                    </button>
                  </p>
                )}
              </>
            ))}
        </>
      )}
      {held.length > 0 && (
        <>
          <SectionHeading id={`${id}-held`} name="Held out" open={heldOpen} onToggle={() => setHeldOpen(!heldOpen)} shown={heldShown.length} total={held.length} filtering={m !== null} />
          {heldOpen &&
            (heldShown.length === 0 ? (
              <p id={`${id}-held`}>No match.</p>
            ) : (
              <ul aria-label="Held out" id={`${id}-held`} className="section-scroll">
                {heldShown.map((is) =>
                  is.startAnyway ? (
                    <li key={is.number}>
                      <div>
                        <IssueLink repo={repo.name} number={is.number} /> {is.title}: {is.reason}
                      </div>
                      <PendingButton
                        aria-label={`Start anyway #${is.number}`}
                        busyLabel="Starting…"
                        disabled={starting || !!startWhy}
                        title={startWhy ?? "Build the whole spec in one job, without tickets"}
                        onClick={() => onStartAnyway(repo.name, { kind: "issues", issues: [{ number: is.number, title: is.title }] })}
                      >
                        Start anyway
                      </PendingButton>
                    </li>
                  ) : (
                    <li key={is.number}>
                      <IssueLink repo={repo.name} number={is.number} /> {is.title}: {is.reason}
                    </li>
                  ),
                )}
              </ul>
            ))}
        </>
      )}
      {skipped.length > 0 && (
        <>
          <SectionHeading
            id={`${id}-skipped`}
            name="Skipped"
            open={skippedOpen}
            onToggle={() => setSkippedOpen(!skippedOpen)}
            shown={skippedShown.length}
            total={skipped.length}
            filtering={m !== null}
          />
          {skippedOpen &&
            (skippedShown.length === 0 ? (
              <p id={`${id}-skipped`}>No match.</p>
            ) : (
              <ul aria-label="Skipped" id={`${id}-skipped`} className="section-scroll">
                {skippedShown.map((it) => (
                  <li key={key(it)}>
                    <Item repo={repo.name} item={it} />
                    <PendingButton aria-label={`Unskip ${refs(it)}`} busyLabel="Unskipping…" onClick={() => onUnskip(repo.name, it)}>
                      Unskip
                    </PendingButton>
                  </li>
                ))}
              </ul>
            ))}
        </>
      )}
      <TriageSection
        repo={repo.name}
        id={id}
        triage={triage}
        shown={triageShown}
        open={triageOpen}
        onToggle={() => setTriageOpen(!triageOpen)}
        filtering={m !== null}
        mine={triageMine}
        onMine={setTriageMine}
        onTriage={onTriage}
        onShowTerminal={onShowTerminal}
      />
      <OpenPullRequestsSection
        repo={repo.name}
        id={id}
        prs={pulls}
        error={repo.pullRequestsError}
        shown={pullsShown}
        open={pullsOpen}
        onToggle={() => setPullsOpen(!pullsOpen)}
        filtering={m !== null}
        onReview={onReview}
        onShowTerminal={onShowTerminal}
        mine={pullsMine}
        onMine={setPullsMine}
        onShowJob={onShowJob}
      />
    </>
  );
}

// TriageSection is a repo's triage queue under its collapsible heading, with the All / Mine switch, shown (those the
// switch and the filter leave) of triage; nothing when triage is empty.
function TriageSection({
  repo,
  id,
  triage,
  shown,
  open,
  onToggle,
  filtering,
  mine,
  onMine,
  onTriage,
  onShowTerminal,
}: {
  repo: string;
  id: string;
  triage: TriageIssue[];
  shown: TriageIssue[];
  open: boolean;
  onToggle: () => void;
  filtering: boolean; // by the panel's filter
  mine: boolean; // only Mine
  onMine: (mine: boolean) => void;
  onTriage: (repo: string, issue: number) => Promise<void>;
  onShowTerminal: (id: string) => void;
}) {
  if (triage.length === 0) return null;
  return (
    <>
      <SectionHeading id={`${id}-triage`} name="Triage" open={open} onToggle={onToggle} shown={shown.length} total={triage.length} filtering={filtering || mine} />
      {open && <MineSwitch label="Which triage issues" mine={mine} onMine={onMine} />}
      {open &&
        (shown.length === 0 ? (
          <p id={`${id}-triage`}>{noneShown(mine, triage)}</p>
        ) : (
          <ul aria-label="Triage" id={`${id}-triage`} className="section-scroll">
            {shown.map((is) => (
              <TriageRow key={is.number} repo={repo} issue={is} onTriage={onTriage} onShowTerminal={onShowTerminal} />
            ))}
          </ul>
        ))}
    </>
  );
}

// TriageRow is one issue of the triage queue: its link and title, then Start triage, or Open its terminal while its
// triage terminal is open, with "needs you" beside it while that waits on you. Neither button on a device that may not open terminals.
function TriageRow({
  repo,
  issue,
  onTriage,
  onShowTerminal,
}: {
  repo: string;
  issue: TriageIssue;
  onTriage: (repo: string, issue: number) => Promise<void>;
  onShowTerminal: (id: string) => void;
}) {
  const terminals = useContext(TerminalAllowed);
  const open = issue.terminal;
  return (
    <li>
      <div>
        <span>
          <IssueLink repo={repo} number={issue.number} />
        </span>
        <span>{issue.title}</span>
      </div>
      {issue.needsYou && <span data-status="needs-you">{statusWord("needs-you")}</span>}
      {terminals &&
        (open ? (
          <button type="button" aria-label={`Open its terminal #${issue.number}`} onClick={() => onShowTerminal(open)}>
            Open its terminal
          </button>
        ) : (
          <PendingButton aria-label={`Start triage #${issue.number}`} busyLabel="Starting…" onClick={() => onTriage(repo, issue.number)}>
            Start triage
          </PendingButton>
        ))}
    </li>
  );
}

function refs(it: QueueItem): string {
  return numbers(it)
    .map((n) => `#${n}`)
    .join(" ");
}
