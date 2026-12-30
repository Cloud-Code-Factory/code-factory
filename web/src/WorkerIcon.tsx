import { createContext, useContext } from "react";
import type { WorkerHealth } from "./generated/server";

export type WorkerKind = WorkerHealth["kind"];

// WorkerKinds is the kind of each worker in the config, by its alias, for the console's icons.
export const WorkerKinds = createContext<ReadonlyMap<string, WorkerKind>>(new Map());

// kindsOf is WorkerKinds' value from the state's workers.
export const kindsOf = (workers: WorkerHealth[] | undefined): ReadonlyMap<string, WorkerKind> => new Map(workers?.map((w) => [w.worker, w.kind]));

// WorkerIcon marks what runs on a worker, before the name of a window, a running job or a Terminals view row, in the
// console and on the wall display: a cloud on a cloud worker, a server on any other, one whose kind isn't known (it left
// the config) included. The drawings are inline SVGs about 1em square in the text's color, told apart by shape alone.
// Nothing without a worker: what runs on this machine has no icon.
//
// The kind is the console's WorkerKinds', unless kind gives it: the wall display's jobs carry their own.
//
// It is decorative where the worker is named beside it, in text or in the accessible name. Where it isn't (an unowned
// tmux window's title bar and Windows list row), spoken gives it the tooltip's words for a screen reader. tooltip is
// false on a taskbar button, whose own tooltip names the worker.
export function WorkerIcon({ worker, kind, spoken = false, tooltip = true }: { worker?: string; kind?: WorkerKind; spoken?: boolean; tooltip?: boolean }) {
  const kinds = useContext(WorkerKinds);
  if (!worker) return null;
  const is = kind ?? kinds.get(worker);
  const says = `Runs on ${is === "cloud" ? "the cloud worker" : is === "own" ? "your worker" : "the worker"} ${worker}`;
  return (
    <span className="runs-on" data-icon={is === "cloud" ? "cloud" : "server"} title={tooltip ? says : undefined} {...(spoken ? { role: "img", "aria-label": says } : { "aria-hidden": true })}>
      <svg className="icon" aria-hidden="true" viewBox="0 0 24 24" width="1em" height="1em" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
        {is === "cloud" ? (
          <path d="M7 19a5 5 0 0 1-.6-9.96A6 6 0 0 1 18 10.1 4.5 4.5 0 0 1 17.5 19z" />
        ) : (
          <path d="M4 3h16a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM4 14h16a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-5a1 1 0 0 1 1-1zM7 6.5h.01M7 17.5h.01" />
        )}
      </svg>
    </span>
  );
}
