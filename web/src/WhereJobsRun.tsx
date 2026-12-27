import type { Machine, RepoState } from "./api";

export type WhereJobsRun = RepoState["whereJobsRun"];

// WhereJobsRunOptions are the choices of a repo's Where jobs run. With never (its Never use workers is on) those that use
// workers are disabled, and say why.
export function WhereJobsRunOptions({ never = false }: { never?: boolean }) {
  const why = never ? " (Never use workers is on)" : "";
  return (
    <>
      <option value="mac">The Mac only</option>
      <option value="workers-first" disabled={never}>
        Workers first, then the Mac{why}
      </option>
      <option value="workers-only" disabled={never}>
        Workers only{why}
      </option>
    </>
  );
}

// offersWhereJobsRun says whether a repo's Where jobs run is offered: once there are workers, or while it is set to use
// them.
export function offersWhereJobsRun(repo: RepoState): boolean {
  return repo.machines.some((m) => m.worker !== "") || repo.whereJobsRun !== "mac";
}

// machineName is what a repo's card calls a machine.
export function machineName(m: Machine): string {
  return m.worker === "" ? "The Mac" : m.worker;
}
