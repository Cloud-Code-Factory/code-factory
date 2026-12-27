import type { RepoState } from "./api";

export type WhereJobsRun = RepoState["whereJobsRun"];

// WhereJobsRunOptions are the choices of a repo's Where jobs run. With never (the repo's Never use workers is on), those
// that use workers are disabled, and say why.
export function WhereJobsRunOptions({ never = false }: { never?: boolean }) {
  const why = never ? ": Never use workers is on" : "";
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

// offersWorkers says whether Where jobs run shows for the repo, in its settings and on its card: there is a worker, or it
// is set to use them.
export function offersWorkers(repo: RepoState): boolean {
  return repo.machines.some((m) => m.worker !== "") || repo.whereJobsRun !== "mac";
}
