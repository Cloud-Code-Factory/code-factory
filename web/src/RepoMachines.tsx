import { useState } from "react";
import { editRepo, type Machine, type RepoState } from "./api";
import { useConsole } from "./consoleState";
import { MACHINE_KINDS } from "./machineKinds";
import { PopoverIcon } from "./PopoverIcon";
import { type WhereJobsRun, WhereJobsRunOptions } from "./WhereJobsRun";

// The machines of a repo's card, by who starts the work: beside Auto, where it runs (RunsOn) and where its next job would
// go (nextJob); apart from it, the machine for what is started by hand (useByHand, ByHandOn).

const nameOf = (m: Machine) => (m.worker === "" ? "The Mac" : m.worker);

// whyOf is why the machine can't take a job, but for where Auto runs: that says nothing about the machine.
const whyOf = (m: Machine) => (m.whyAutoOnly ? undefined : m.why);

// hasMenu says whether the card lets a machine be picked by hand: there are workers, or the repo runs on workers only, as
// the Mac then takes a job only once it is picked.
function hasMenu(repo: RepoState): boolean {
  return repo.machines.length > 1 || (repo.whereJobsRun === "workers-only" && repo.machines.length > 0);
}

// RunsOn is the repo's Where jobs run beside Auto, the one its settings have: a change is saved at once.
export function RunsOn({ repo }: { repo: RepoState }) {
  const { act } = useConsole();
  const [saving, setSaving] = useState<WhereJobsRun | null>(null);
  const save = (whereJobsRun: WhereJobsRun) => {
    setSaving(whereJobsRun);
    void act(() => editRepo(repo.name, { whereJobsRun })).finally(() => setSaving(null));
  };
  return (
    <label title="Where jobs run, as in this repo's settings">
      runs on{" "}
      {/* Not disabled while it saves, which would lose the focus. */}
      <select
        aria-label="Auto runs on"
        aria-busy={saving !== null || undefined}
        value={saving ?? repo.whereJobsRun}
        onChange={(e) => saving === null && save(e.target.value as WhereJobsRun)}
      >
        <WhereJobsRunOptions never={repo.neverUseWorkers} />
      </select>
    </label>
  );
}

// nextJob says where Auto's next job would go, by the server's pick, and why when that isn't Where jobs run's first choice
// or there is none. Nothing with Auto off or paused (paused is the global Pause), with no machines to choose from, or while the card says the repo waits for a
// worker, which names each worker's reason already.
export function nextJob(repo: RepoState, paused: boolean): string | null {
  if (!repo.auto || paused || repo.pauses.length > 0 || !hasMenu(repo) || repo.waitingForWorker) return null;
  const pick = repo.machines.find((m) => m.pick);
  const mac = repo.machines.filter((m) => m.worker === "");
  const workers = repo.machines.filter((m) => m.worker !== "");
  const first = repo.whereJobsRun === "mac" ? mac : workers;
  if (pick && first.includes(pick)) return `next job: ${nameOf(pick)}`;
  const passedOver = !pick && repo.whereJobsRun === "workers-first" ? [...workers, ...mac] : first;
  const whys = passedOver.flatMap((m) => (whyOf(m) ? [`${nameOf(m)}: ${whyOf(m)}`] : [])).join("; ");
  return `next job: ${pick ? nameOf(pick) : "no machine can take one"}${whys && ` (${whys})`}`;
}

// ByHand is the machine that what is started by hand goes to. worker is its alias, "" the Mac, and undefined when there is
// no choice (no menu) or, for a repo on workers only, no worker. startWhy and terminalWhy are why the server would refuse a
// start and a terminal there: their buttons wait for another pick.
export interface ByHand {
  menu: boolean;
  picked: string | null; // the machine picked, or null while it follows Auto's pick
  choose: (worker: string | null) => void;
  worker?: string;
  startWhy?: string;
  terminalWhy?: string;
}

// useByHand keeps the machine picked in By hand on, for the visit only: Auto never follows it. A pick of a machine no
// longer listed (a worker taken out of the config), or of a worker once the repo never uses them, falls back to Auto's.
export function useByHand(repo: RepoState): ByHand {
  const [chosen, choose] = useState<string | null>(null);
  const { machines } = repo;
  const menu = hasMenu(repo);
  if (!menu) return { menu, picked: null, choose };
  const picked = chosen !== null && machines.some((m) => m.worker === chosen) && (chosen === "" || !repo.neverUseWorkers) ? chosen : null;
  const worker = picked ?? followed(repo);
  const shown = machines.find((m) => m.worker === (worker ?? "")); // with no worker to show, terminals open on the Mac
  return {
    menu,
    picked,
    choose,
    worker,
    startWhy: worker === undefined ? "there are no workers: pick The Mac under By hand on to start it there" : shown?.startWhy,
    terminalWhy: shown?.terminalWhy,
  };
}

// followed is the machine while none is picked: Auto's pick. While Auto has none it is the Mac, or for a repo on workers
// only the first worker that can take a start by hand, else the first a terminal can open on, else the first; undefined
// with no workers.
function followed({ machines, whereJobsRun }: RepoState): string | undefined {
  const pick = machines.find((m) => m.pick);
  if (pick) return pick.worker;
  if (whereJobsRun !== "workers-only") return "";
  const ws = machines.filter((m) => m.worker !== "");
  return (ws.find((m) => !m.startWhy) ?? ws.find((m) => !m.terminalWhy) ?? ws[0])?.worker;
}

// followedLabel names what followed gives: Auto's pick, or that it has none and what stands in for it.
function followedLabel(repo: RepoState): string {
  const worker = followed(repo);
  const m = repo.machines.find((x) => x.worker === worker);
  if (!m) return "No worker: terminals open on the Mac";
  if (m.pick) return `Auto's pick: ${nameOf(m)}`;
  const why = whyOf(m);
  return `Auto's pick: none, so ${nameOf(m)}${why ? ` (${why})` : ""}`;
}

// AUTOS is the By hand on menu's value for following Auto's pick: no alias is a "?".
const AUTOS = "?";

// ByHandOn is where Start starts a job, and Shell, Claude, Start triage, Review and Review & fix open: Auto's pick first,
// then the machines, each a fixed choice, grouped by kind so that the ones billed by use show. One that can't take a job now says why, and the server says which
// are disabled. Its ? icon says what it picks beyond the buttons beside it, and whose sign-in a job uses.
export function ByHandOn({ repo, byHand }: { repo: RepoState; byHand: ByHand }) {
  return (
    <span className="machine-menu">
      <label>
        By hand on{" "}
        <select value={byHand.picked ?? AUTOS} onChange={(e) => byHand.choose(e.target.value === AUTOS ? null : e.target.value)}>
          <option value={AUTOS}>{followedLabel(repo)}</option>
          {MACHINE_KINDS.map(({ kind, name }) => {
            const machines = repo.machines.filter((m) => m.kind === kind);
            return (
              machines.length > 0 && (
                <optgroup key={kind} label={name}>
                  {machines.map((m) => (
                    <option key={m.worker} value={m.worker} disabled={m.menuDisabled}>
                      {whyOf(m) ? `${nameOf(m)}: ${whyOf(m)}` : nameOf(m)}
                    </option>
                  ))}
                </optgroup>
              )
            );
          })}
        </select>
      </label>
      <PopoverIcon
        look="help"
        label="About By hand on"
        popover={
          <>
            The machine for what you start yourself: Shell, Claude, Start, Start triage, Review and Review &amp; fix. Auto doesn't follow it. A job
            uses the account's own sign-in on that machine: its config folder there, signed in on its own.
          </>
        }
      >
        <span aria-hidden="true">?</span>
      </PopoverIcon>
    </span>
  );
}
