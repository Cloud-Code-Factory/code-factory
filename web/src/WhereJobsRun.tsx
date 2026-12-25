import type { RepoState } from "./api";

export type WhereJobsRun = RepoState["whereJobsRun"];

// WhereJobsRunOptions are the choices of a repo's Where jobs run.
export function WhereJobsRunOptions() {
  return (
    <>
      <option value="mac">The Mac only</option>
      <option value="workers-first">Workers first, then the Mac</option>
      <option value="workers-only">Workers only</option>
    </>
  );
}
