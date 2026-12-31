import { createContext, useContext } from "react";
import type { WorkerHealth } from "./generated/server";

export type WorkerKind = WorkerHealth["kind"];

// WorkerKinds is the kind of each worker in the config, by its alias, for the console's icons.
export const WorkerKinds = createContext<ReadonlyMap<string, WorkerKind>>(new Map());

// kindsOf is WorkerKinds' value from the state's workers.
export const kindsOf = (workers: WorkerHealth[] | undefined): ReadonlyMap<string, WorkerKind> => new Map(workers?.map((w) => [w.worker, w.kind]));

// MachineIcon marks which machine something runs on, before the name of a window, a running job or a Terminals view row, or
// the machine itself before its own name (MachineName), in the console and on the wall display: the Apple logo on the Mac (no worker), a cloud on a cloud worker, a server on any
// other, one whose kind isn't known (it left the config) included. The drawings are inline SVGs about 1em square in the
// text's color, told apart by shape alone: the logo is solid, the other two outlines.
//
// No worker says the Mac, so leave the icon out where the machine isn't known or isn't to be marked. The kind is the
// console's WorkerKinds', unless kind gives it: the wall display's jobs and workers carry their own.
//
// It is decorative where the worker is named beside it, in text or in the accessible name, and always on the Mac, which a
// screen reader tells by no worker being named. Where a worker isn't named (an unowned tmux window's title bar and Windows
// list row), spoken gives it the tooltip's words for a screen reader. tooltip is false on a taskbar button, which has
// its own, and by a machine's own name (MachineName), where nothing "runs on" it.
export function MachineIcon({ worker, kind, spoken = false, tooltip = true }: { worker?: string; kind?: WorkerKind; spoken?: boolean; tooltip?: boolean }) {
  const kinds = useContext(WorkerKinds);
  const is = worker ? (kind ?? kinds.get(worker)) : undefined;
  const drawing = !worker ? "apple" : is === "cloud" ? "cloud" : "server";
  const says = !worker ? "Runs on the Mac" : `Runs on ${is === "cloud" ? "the cloud worker" : is === "own" ? "your worker" : "the worker"} ${worker}`;
  return (
    <span className="runs-on" data-icon={drawing} title={tooltip ? says : undefined} {...(spoken && worker ? { role: "img", "aria-label": says } : { "aria-hidden": true })}>
      {DRAWINGS[drawing]}
    </span>
  );
}

const outline = (d: string) => (
  <svg className="icon" aria-hidden="true" viewBox="0 0 24 24" width="1em" height="1em" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d={d} />
  </svg>
);

const DRAWINGS = {
  // Its path fills a 24 by 24 square, so a wider viewBox makes it about as tall as the server.
  apple: (
    <svg className="icon" aria-hidden="true" viewBox="-2 -2 28 28" width="1em" height="1em" fill="currentColor">
      <path d="M12.152 6.896c-.948 0-2.415-1.078-3.96-1.04-2.04.027-3.91 1.183-4.961 3.014-2.117 3.675-.546 9.103 1.519 12.09 1.013 1.454 2.208 3.09 3.792 3.039 1.52-.065 2.09-.987 3.935-.987 1.831 0 2.35.987 3.96.948 1.637-.026 2.676-1.48 3.676-2.948 1.156-1.688 1.636-3.325 1.662-3.415-.039-.013-3.182-1.221-3.22-4.857-.026-3.04 2.48-4.494 2.597-4.559-1.429-2.09-3.623-2.324-4.39-2.376-2-.156-3.675 1.09-4.61 1.09zM15.53 3.83c.843-1.012 1.4-2.427 1.245-3.83-1.207.052-2.662.805-3.532 1.818-.78.896-1.454 2.338-1.273 3.714 1.338.104 2.715-.688 3.559-1.701" />
    </svg>
  ),
  cloud: outline("M7 19a5 5 0 0 1-.6-9.96A6 6 0 0 1 18 10.1 4.5 4.5 0 0 1 17.5 19z"),
  server: outline("M4 3h16a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM4 14h16a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-5a1 1 0 0 1 1-1zM7 6.5h.01M7 17.5h.01"),
};
