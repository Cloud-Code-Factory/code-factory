import { useEffect, useRef, useState } from "react";
import { editRepo, type Machine, type RepoState } from "./api";
import { useConsole } from "./consoleState";
import { kindNamed, MACHINE_KINDS, type MachineKind, orderLine, orderSaid } from "./machineKinds";
import { errorMessage } from "./Pending";
import { useChipPopover } from "./popover";
import { PopoverIcon } from "./PopoverIcon";
import { KindsList, macUncapped, useSavedAtOnce } from "./WhereJobsRun";

// The machines of a repo's card, by who starts the work: beside Auto, where it runs (RunsOn) and where its next job would
// go (nextJob); apart from it, the machine for what is started by hand (useByHand, ByHandOn).

const nameOf = (m: Machine) => (m.worker === "" ? "The Mac" : m.worker);

// whyOf is why the machine can't take a job, but for where Auto runs: that says nothing about the machine.
const whyOf = (m: Machine) => (m.whyAutoOnly ? undefined : m.why);

// hasMenu says whether the card lets a machine be picked by hand: there are workers, or the Mac is off for Auto, as
// the Mac then takes a job only once it is picked.
function hasMenu(repo: RepoState): boolean {
  return repo.machines.length > 1 || (!repo.autoRunsOn.includes("mac") && repo.machines.length > 0);
}

// RunsOn is the repo's Where jobs run beside Auto: a button that shows the order, and opens the list that changes it in a
// popover. Each change is saved at once. When one can't be, the list goes back and the popover says why, or the page's
// problem line does once the popover is closed.
export function RunsOn({ repo }: { repo: RepoState }) {
  const { submit, setProblem } = useConsole();
  const { open, wrap, popoverId, close, button } = useChipPopover();
  const [failed, setFailed] = useState<string | null>(null);
  const openNow = useRef(open); // as it is once a save has failed
  useEffect(() => {
    openNow.current = open;
    if (!open) setFailed(null);
    return () => {
      openNow.current = false;
    };
  }, [open]);
  const kinds = useSavedAtOnce(repo.autoRunsOn, async (autoRunsOn) => {
    setFailed(null);
    setProblem(null);
    try {
      await submit(() => editRepo(repo.name, { autoRunsOn }));
    } catch (err: unknown) {
      if (openNow.current) setFailed(errorMessage(err));
      else setProblem(`Where ${repo.name}'s jobs run wasn't saved: ${errorMessage(err)}`);
      throw err;
    }
  });
  return (
    <div className="auto-runs-on-wrap" ref={wrap}>
      <button {...button} className="auto-runs-on" aria-label={`Auto runs on ${orderSaid(kinds.value)}. Change the order`} title="Where jobs run: change the order">
        runs on {orderLine(kinds.value)}
      </button>
      {open && (
        <div id={popoverId} className="auto-runs-on-popover">
          <KindsList
            label="Where jobs run"
            present={repo.machines.map((m) => m.kind)}
            macUncapped={macUncapped(repo)}
            never={repo.neverUseWorkers}
            onLeave={() => {
              button.ref.current?.focus(); // Settings gives the focus back to it
              close();
            }}
            {...kinds}
          />
          {failed && <p role="alert">Not saved: {failed}</p>}
        </div>
      )}
    </div>
  );
}

// nextJob says where Auto's next job would go, by the server's pick, and why when that isn't of the first kind that is
// on, or there is none. Nothing with Auto off or paused (paused is the global Pause), with no machines to choose from, or while the card says the repo waits for a
// worker, which names each worker's reason already.
export function nextJob(repo: RepoState, paused: boolean): string | null {
  if (!repo.auto || paused || repo.pauses.length > 0 || !hasMenu(repo) || repo.waitingForWorker) return null;
  const pick = repo.machines.find((m) => m.pick);
  // The kinds that are on before the pick's, or all of them when there is none.
  const before = pick ? repo.autoRunsOn.slice(0, repo.autoRunsOn.indexOf(pick.kind)) : repo.autoRunsOn;
  const whysOf = (kind: MachineKind) => {
    const machines = repo.machines.filter((m) => m.kind === kind);
    if (machines.length === 0) return [`there are no ${kindNamed(kind).name}`];
    return machines.flatMap((m) => (whyOf(m) ? [`${nameOf(m)}: ${whyOf(m)}`] : []));
  };
  const whys = before.flatMap(whysOf).join("; ");
  return `next job: ${pick ? nameOf(pick) : "no machine can take one"}${whys && ` (${whys})`}`;
}

// ByHand is the machine that what is started by hand goes to. worker is its alias, "" the Mac, and undefined when there is
// no choice (no menu) or, with the Mac off for Auto, no worker of the kinds that are on. startWhy and terminalWhy are why the server would refuse a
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
    startWhy: worker === undefined ? `there are no ${kindsOr(repo)}: pick The Mac under By hand on to start it there` : shown?.startWhy,
    terminalWhy: shown?.terminalWhy,
  };
}

// followed is the machine while none is picked: Auto's pick. While Auto has none it is the Mac, or with the Mac off for
// Auto the first worker, by the repo's order of kinds, that can take a start by hand, else the first a terminal can open
// on, else the first; undefined with no workers of the kinds that are on: one of a kind that is off is only ever picked.
function followed({ machines, autoRunsOn }: RepoState): string | undefined {
  const pick = machines.find((m) => m.pick);
  if (pick) return pick.worker;
  if (autoRunsOn.includes("mac")) return "";
  const ws = autoRunsOn.flatMap((kind) => machines.filter((m) => m.kind === kind));
  return (ws.find((m) => !m.startWhy) ?? ws.find((m) => !m.terminalWhy) ?? ws[0])?.worker;
}

// kindsOr are the kinds that are on for the repo, as in "there are no My workers or Cloud workers".
const kindsOr = (repo: RepoState) => repo.autoRunsOn.map((k) => kindNamed(k).name).join(" or ");

// followedLabel names what followed gives: Auto's pick, or that it has none and what stands in for it.
function followedLabel(repo: RepoState): string {
  const worker = followed(repo);
  const m = repo.machines.find((x) => x.worker === worker);
  if (!m) return `Auto's pick: none, as there are no ${kindsOr(repo)}: terminals open on the Mac`;
  if (m.pick) return `Auto's pick: ${nameOf(m)}`;
  const why = whyOf(m);
  return `Auto's pick: none, so ${nameOf(m)}${why ? ` (${why})` : ""}`;
}

// AUTOS is the By hand on menu's value for following Auto's pick: no alias is a "?".
const AUTOS = "?";

// ByHandOn is where Start starts a job, and Shell, Claude, Start triage, Explain, Review and Review & fix open: Auto's pick first,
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
            The machine for what you start yourself: Shell, Claude, Start, Start triage, Explain, Review and Review &amp; fix. Auto doesn't follow it. A job
            uses the account's own sign-in on that machine: its config folder there, signed in on its own.
          </>
        }
      >
        <span aria-hidden="true">?</span>
      </PopoverIcon>
    </span>
  );
}
