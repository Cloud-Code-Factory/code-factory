import { useCallback, useEffect, useId, useRef, useState } from "react";
import { flushSync } from "react-dom";
import {
  addCloudWorker,
  addWorker,
  checkWorker,
  dismissSuggestion,
  editRepo,
  editWorker,
  finishWorker,
  getWorkers,
  type Numbers,
  removeWorker,
  setMachineSessions,
  setWorkerImplementers,
  type Worker,
  type WorkerRepo,
  type Workers,
} from "./api";
import { AddMachine } from "./AddMachine";
import { CapacityTest, MacSuggested, testable } from "./CapacityTest";
import { JobsSuggestion } from "./JobsSuggestion";
import { type MachineChange, MachineNumbers } from "./MachineNumbers";
import { loadText, MachinePanel, MachineRow, platformText, READY, stepName, workerExtras, workerState } from "./MachineRow";
import { opensTheMac } from "./hash";
import type { MachineKind } from "./machineKinds";
import { errorMessage, PendingButton, usePending } from "./Pending";
import { SettingsTabLink } from "./SettingsTabLink";
import { SetupChecklist, type StepName } from "./SetupChecklist";
import { WorkerReadiness } from "./WorkerReadiness";
import { WORKERS_DOCS } from "./workersDocs";

const CLOUD_POLL_MS = 1000; // how often a cloud worker being made or checked is looked at again
const CLOUD_REFRESH_MS = 30_000; // how often cloud workers' usage and availability are read again

// Where something opens, or is said: the Mac's details, a worker's, a new machine's, or the list as a whole.
const MAC = "mac";
const NEW = "new";
const LIST = "list";
const workerPlace = (alias: string) => `worker:${alias}`;

// Act runs a change and reads the machines again, then says done, or why not, at a place: at, or doneAt once done. It
// resolves whether the change was made.
type Act = (at: string, what: () => Promise<unknown>, done: string, doneAt?: string) => Promise<boolean>;

// WorkersSettings is the Settings modal's Workers section (ADR 0007): one list of machines, the Mac first and then the
// workers, a line each, whose details open under it, one machine at a time. Add a machine opens the add form in the same
// kind of place, at the end of the list, where the new machine's line will be. Only the Mac's console adds, checks,
// changes or removes a machine; a remote device sees them read-only. shown: its tab is the open one. onRemoveDisplay opens
// a worker's wall display in the Wall display tab, at the commands that remove it.
export function WorkersSettings({ shown = true, onRemoveDisplay }: { shown?: boolean; onRemoveDisplay: (alias: string) => void }) {
  const [view, setView] = useState<Workers | null>(null);
  const [open, setOpen] = useState<string | null>(() => (opensTheMac(window.location.hash) ? MAC : null)); // the one place that is open
  const [focused, setFocused] = useState<string | null>(null); // the machine whose line takes the focus: added, or linked to, here last
  const [said, setSaid] = useState<{ at: string; problem?: string; note?: string } | null>(null);
  useEffect(() => {
    // A link to the Mac's details followed here, such as a repo's Where jobs run in a checklist: they open in place.
    const show = () => {
      if (!opensTheMac(window.location.hash)) return;
      setOpen(MAC);
      setFocused(MAC);
    };
    window.addEventListener("hashchange", show);
    return () => window.removeEventListener("hashchange", show);
  }, []);
  const addButton = useRef<HTMLButtonElement>(null);
  const newId = useId();

  const load = useCallback(async () => {
    const v = await getWorkers();
    setView(v);
    return v;
  }, []);
  // Read again each time its tab is shown: Wall display changes some of it.
  useEffect(() => {
    if (shown) load().catch((err: unknown) => setSaid({ at: LIST, problem: errorMessage(err) }));
  }, [shown, load]);

  // A cloud worker being made or checked: its line follows it until its readiness is in.
  const busy = view?.workers.some((w) => w.state === "creating" || w.state === "checking") ?? false;
  useEffect(() => {
    if (!busy) return;
    const t = setInterval(() => load().catch(() => {}), CLOUD_POLL_MS);
    return () => clearInterval(t);
  }, [busy, load]);

  // A worker being set up that has no check yet, as after a restart: its steps show once the check is in.
  const unchecked = view?.workers.some((w) => w.settingUp && !w.state && !w.readiness) ?? false;
  useEffect(() => {
    if (!unchecked) return;
    const t = setInterval(() => load().catch(() => {}), CLOUD_POLL_MS);
    return () => clearInterval(t);
  }, [unchecked, load]);

  // Cloud workers' usage and availability are read from the account again while Settings is open.
  const hasCloud = view?.workers.some((w) => w.cloud) ?? false;
  useEffect(() => {
    if (!hasCloud) return;
    const t = setInterval(() => load().catch(() => {}), CLOUD_REFRESH_MS);
    return () => clearInterval(t);
  }, [hasCloud, load]);

  const act: Act = async (at, what, done, doneAt = at) => {
    setSaid(null);
    try {
      await what();
      await load();
      setSaid({ at: doneAt, note: done });
      return true;
    } catch (err: unknown) {
      setSaid({ at, problem: errorMessage(err) });
      return false;
    }
  };
  const toggle = (place: string) => {
    setSaid(null);
    setFocused(null);
    setOpen(open === place ? null : place);
  };
  const add = async (name: string, what: () => Promise<unknown>, done: string) => {
    const place = workerPlace(name);
    if (!(await act(NEW, what, done, place))) return false;
    setOpen(place);
    setFocused(place);
    return true;
  };
  const remove = async (alias: string) => {
    if (!(await act(workerPlace(alias), () => removeWorker(alias), `Removed ${alias}.`, LIST))) return;
    setOpen(null);
    addButton.current?.focus(); // the Remove that had the focus is gone
  };
  const says = (at: string) =>
    said?.at === at && (
      <>
        {said.problem && <p role="alert">{said.problem}</p>}
        {said.note && <p role="status">{said.note}</p>}
      </>
    );

  if (!view) {
    return (
      <section aria-labelledby="settings-workers">
        <h3 id="settings-workers">Workers</h3>
        {says(LIST) || <p>Loading…</p>}
      </section>
    );
  }
  const readOnly = !view.canEdit;
  const saveMac = (n: Numbers) => act(MAC, () => setMachineSessions({ sessionsAtOnce: n.sessions, implementersAtOnce: n.implementers }), "Saved.");
  return (
    <section aria-labelledby="settings-workers" className="workers-settings">
      <h3 id="settings-workers">Workers</h3>
      <div className="machines-top">
        {!readOnly && (
          <button ref={addButton} type="button" aria-expanded={open === NEW} aria-controls={newId} onClick={() => toggle(NEW)}>
            Add a machine
          </button>
        )}
        <p>
          {view.workers.length === 0 && "A worker is another machine that runs jobs' sessions for the Mac. "}
          {readOnly && "Only the Mac's console can add, change or remove workers. "}
          <a href={WORKERS_DOCS} target="_blank" rel="noopener noreferrer">
            How workers work
          </a>
        </p>
      </div>
      <ul aria-label="Machines" className="machines">
        <MachineRow
          name="The Mac"
          state={READY}
          platform={platformText(view.mac)}
          load={loadText(view.mac.jobs.length, view.machineSessionsAtOnce)}
          open={open === MAC}
          takesFocus={focused === MAC}
          onToggle={() => toggle(MAC)}
        >
          <Jobs names={view.mac.jobs} />
          <MachineNumbers
            machine="the Mac"
            noCap
            sessions={view.machineSessionsAtOnce}
            implementers={view.machineImplementersAtOnce}
            readOnly={readOnly}
            save={(c) => act(MAC, () => setMachineSessions(numbersChange(c)), "Saved.")}
          />
          {!readOnly && (
            <>
              <MacSuggested
                mac={view.mac}
                saved={{ sessions: view.machineSessionsAtOnce, implementers: view.machineImplementersAtOnce }}
                save={saveMac}
              />
              <CapacityTest save={saveMac} />
            </>
          )}
          {says(MAC)}
        </MachineRow>
        {view.workers.map((w) => {
          const place = workerPlace(w.alias);
          return (
            <MachineRow
              key={w.alias}
              name={w.alias}
              state={workerState(w)}
              platform={platformText(w.readiness ?? {})}
              load={loadText(w.jobs.length, w.sessionsAtOnce)}
              extras={workerExtras(w)}
              open={open === place}
              takesFocus={focused === place}
              onToggle={() => toggle(place)}
            >
              <WorkerDetails worker={w} repos={view.repos} present={["mac", ...view.workers.map((x): MachineKind => (x.cloud ? "cloud-workers" : "my-workers"))]} macUncapped={view.machineSessionsAtOnce === 0} readOnly={readOnly} act={act} reload={load} onRemove={() => remove(w.alias)} onRemoveDisplay={() => onRemoveDisplay(w.alias)} />
              {says(place)}
            </MachineRow>
          );
        })}
        {!readOnly && (
          <li aria-label="New machine" className="machine" hidden={open !== NEW}>
            <MachinePanel id={newId} open={open === NEW}>
              <AddMachine
                open={open === NEW}
                aliases={view.aliases}
                cloud={view.cloud}
                onAdd={(alias) => add(alias, () => addWorker(alias), `Added ${alias}.`)}
                onConnected={(name) => add(name, async () => {}, `Added ${name}.`)}
                onAddCloud={(name) => add(name, () => addCloudWorker(name), `Adding ${name}.`)}
              />
              {says(NEW)}
            </MachinePanel>
          </li>
        )}
      </ul>
      {says(LIST)}
    </section>
  );
}

// numbersChange is a change to a machine's numbers as the server takes it, only what was changed: empty sessions, on the
// Mac alone, are no cap, and empty implementers the default, both 0.
function numbersChange(c: MachineChange) {
  return {
    ...(c.sessions !== undefined && { sessionsAtOnce: Number(c.sessions) }),
    ...(c.implementers !== undefined && { implementersAtOnce: Number(c.implementers) }),
  };
}

function Jobs({ names }: { names: string[] }) {
  return names.length > 0 && <p className="machine-text">Jobs: {names.join(", ")}</p>;
}

// cloudStateText is a cloud worker while it is made and checked.
function cloudStateText(w: Worker): string {
  switch (w.state) {
    case "creating":
      return "Creating: Code Factory Cloud is making it…";
    case "checking":
      return "Checking…";
    case "failed":
      return `Failed: ${w.error ?? "Code Factory Cloud couldn't make it"}`;
  }
  return "";
}

// WorkerDetails is an open worker: what needs the operator, its accounts, its jobs, what they suggest, its two numbers, then Check again
// and, apart from it, Remove. While it is being set up it is the setup checklist in place of all but those two; for any
// other worker the same checklist opens there on a click, to repair it, at the step that keeps it from being ready.
function WorkerDetails({
  worker,
  repos,
  present,
  macUncapped,
  readOnly,
  act,
  reload,
  onRemove,
  onRemoveDisplay,
}: {
  worker: Worker;
  repos: WorkerRepo[];
  present: MachineKind[]; // the kinds of machine there are
  macUncapped: boolean; // the Mac has no sessions at once of its own
  readOnly: boolean;
  act: Act;
  reload: () => Promise<unknown>;
  onRemove: () => Promise<void>;
  onRemoveDisplay: () => void;
}) {
  const { alias } = worker;
  const at = workerPlace(alias);
  const [repairing, setRepairing] = useState<{ start?: StepName } | null>(null);
  const question = worker.wallDisplay ? "display" : "worker"; // what Remove asks: about its wall display, or only whether to
  const [asked, setAsked] = useState<typeof question | null>(null); // the question Remove opened
  if (asked && asked !== question) setAsked(null); // its display came or went: the other question waits for a press of its own
  const asking = asked === question;
  const implementers = useRef<HTMLInputElement>(null);
  const removeButton = useRef<HTMLButtonElement>(null);
  const keep = () => {
    flushSync(() => setAsked(null)); // Remove is back, so it can take the focus
    removeButton.current?.focus();
  };
  const setupNeeds = worker.state ? undefined : worker.setup.find((s) => s.blocks)?.step;
  const saveNumbers = (change: Parameters<typeof editWorker>[1]) => act(at, () => editWorker(alias, change), "Saved.");
  const saveBoth = (n: Numbers) => saveNumbers({ sessionsAtOnce: n.sessions, implementersAtOnce: n.implementers });
  const numbers = (
    <>
      <MachineNumbers
        machine={alias}
        sessions={worker.sessionsAtOnce}
        implementers={worker.implementersAtOnce}
        implementersRef={implementers}
        testable={testable(worker)}
        readOnly={readOnly}
        // Only what was changed: the server may have set the other since this was read. 0 implementers is the default.
        save={(c) => saveNumbers(numbersChange(c))}
      />
      {!readOnly && !worker.state && <CapacityTest worker={worker} save={saveBoth} />}
    </>
  );
  const setAutoRunsOn = (repo: string, autoRunsOn: MachineKind[]) =>
    act(
      at,
      async () => {
        // Setting up a worker for a repo takes no extra step: a kind of worker that is on turns Never use workers off too.
        await editRepo(repo, autoRunsOn.some((k) => k !== "mac") ? { autoRunsOn, neverUseWorkers: false } : { autoRunsOn });
        // What the worker needs may have changed with it: looked at now. The setting is saved whatever the check does.
        if (!worker.state) await checkWorker(alias).catch(() => {});
      },
      "Saved.",
    );
  return (
    <>
      {worker.unavailable && (
        <span className="worker-unavailable" role="note">
          Takes no jobs: {worker.unavailable}
        </span>
      )}
      {worker.state && (
        <span className={`worker-readiness worker-${worker.state}`} role="status">
          {cloudStateText(worker)}
        </span>
      )}
      {worker.settingUp || repairing ? (
        <SetupChecklist
          worker={worker}
          repos={repos}
          present={present}
          macUncapped={macUncapped}
          start={repairing?.start}
          readOnly={readOnly}
          numbers={numbers}
          saveNumbers={saveBoth}
          reload={reload}
          setAutoRunsOn={setAutoRunsOn}
          onFinish={() => act(at, () => finishWorker(alias), `${alias} is set up, and takes jobs now.`)}
        />
      ) : (
        <>
          {setupNeeds && (
            <p className="setup-needs">
              Its setup needs you at {stepName(setupNeeds)}.{" "}
              <button type="button" onClick={() => setRepairing({ start: setupNeeds })}>
                Open {stepName(setupNeeds)}
              </button>
            </p>
          )}
          {!worker.state && worker.readiness && <WorkerReadiness r={worker.readiness} alias={alias} onSignedIn={reload} readOnly={readOnly} />}
          <Jobs names={worker.jobs} />
          {worker.afterJobs && !readOnly && (
            <JobsSuggestion
              machine={alias}
              suggestion={worker.afterJobs}
              onAccept={(n) => act(at, () => setWorkerImplementers(alias, n), "Saved.")}
              onDismiss={(n) => act(at, () => dismissSuggestion(alias, n), "Dismissed until its numbers change.")}
              onGone={() => implementers.current?.focus()}
            />
          )}
          {numbers}
          {!readOnly && !worker.cloud && (worker.wallDisplay || worker.readiness?.os === "linux") && (
            <p>
              {worker.wallDisplay ? "It has a wall display." : "It has no wall display."} <SettingsTabLink tab="wall-display">Open Wall display</SettingsTabLink>
            </p>
          )}
        </>
      )}
      {!worker.settingUp && (
        <p>
          <button type="button" aria-expanded={repairing !== null} onClick={() => setRepairing(repairing ? null : {})}>
            {repairing ? "Close the setup checklist" : "Open the setup checklist"}
          </button>
        </p>
      )}
      {!readOnly && (
        <div role="group" aria-label={`Controls for ${alias}`} className="machine-controls">
          <PendingButton busyLabel="Checking…" onClick={() => act(at, () => checkWorker(alias), `Checked ${alias}.`)}>
            Check again
          </PendingButton>
          {(worker.wallDisplay || !asking) && (
            <button
              ref={removeButton}
              type="button"
              className="danger"
              aria-expanded={worker.wallDisplay ? asking : undefined}
              onClick={() => setAsked(asking ? null : question)}
            >
              Remove
            </button>
          )}
        </div>
      )}
      {!readOnly && asking && !worker.wallDisplay && <ConfirmRemove worker={worker} onRemove={onRemove} onCancel={keep} />}
      {!readOnly && asking && worker.wallDisplay && (
        <div role="group" aria-label={`Remove ${alias}`} className="install">
          <p>
            {alias} has a wall display, which Code Factory can remove only while {alias} is a worker it can reach. Left there, it goes on
            showing the wall display, and its file with the display token stays.
          </p>
          <div className="capacity-actions">
            <button type="button" onClick={() => (setAsked(null), onRemoveDisplay())}>
              Remove the wall display first
            </button>
            <PendingButton className="danger" busyLabel="Removing…" onClick={onRemove}>
              Remove only the worker
            </PendingButton>
            <button type="button" onClick={() => setAsked(null)}>
              Keep it
            </button>
          </div>
        </div>
      )}
    </>
  );
}

// ConfirmRemove asks before a worker without a wall display is removed, in place of its Remove. The focus starts on
// Cancel, the choice that changes nothing. A refusal is said in the worker's details, and the question stays.
function ConfirmRemove({ worker, onRemove, onCancel }: { worker: Worker; onRemove: () => Promise<void>; onCancel: () => void }) {
  const id = useId();
  const [removing, run] = usePending();
  return (
    <div role="alertdialog" aria-labelledby={`${id}-name`} aria-describedby={`${id}-what`} className="install">
      <p>
        <span id={`${id}-name`}>Remove {worker.alias}?</span>{" "}
        <span id={`${id}-what`}>
          {worker.cloud
            ? "The worker and its disk are deleted at Code Factory Cloud. This can't be undone."
            : "Code Factory stops using this machine. You can add it again."}
        </span>
      </p>
      <div className="capacity-actions">
        <PendingButton className="danger" busyLabel="Removing…" pending={removing} onClick={() => run(onRemove)}>
          Remove
        </PendingButton>
        <button type="button" autoFocus disabled={removing} onClick={onCancel}>
          Cancel
        </button>
      </div>
    </div>
  );
}
