import { type ReactNode, useEffect, useId, useRef } from "react";
import type { SetupStep, Worker } from "./api";
import { dollars } from "./money";

const STEP_NAMES: Record<SetupStep["step"], string> = {
  connect: "Connect",
  repos: "Repos",
  tools: "Tools",
  github: "GitHub",
  accounts: "Claude accounts",
  capacity: "Capacity",
};

// stepName is a step of a worker's setup checklist, as the page names it.
export const stepName = (step: SetupStep["step"]) => STEP_NAMES[step] ?? step;

// MachineState is a machine's state as its line says it: a word or two, and how it is colored, which only repeats it.
export interface MachineState {
  word: "Ready" | "Needs you" | "Setting up" | "Unreachable" | "Asleep" | "Not checked yet";
  tone: "ok" | "attention" | "idle";
}

const NEEDS_YOU: MachineState = { word: "Needs you", tone: "attention" };
const SETTING_UP: MachineState = { word: "Setting up", tone: "idle" };
export const READY: MachineState = { word: "Ready", tone: "ok" };

// workerState is a worker's state on its line. Whatever keeps it from taking jobs until the operator does something is
// Needs you: a check that found something missing (an asleep Sprite's last one too, as nothing checks it again by
// itself), a cloud worker that wasn't made, or one that takes no jobs.
export function workerState(w: Worker): MachineState {
  if (w.state === "failed" || w.unavailable) return NEEDS_YOU;
  if (w.state || w.settingUp) return SETTING_UP;
  switch (w.readiness?.status) {
    case "ready":
      return READY;
    case "not-ready":
      return NEEDS_YOU;
    case "unreachable":
      return { word: "Unreachable", tone: "attention" };
    case "asleep":
      return w.readiness.lastStatus === "not-ready" ? NEEDS_YOU : { word: "Asleep", tone: "idle" };
  }
  return { word: "Not checked yet", tone: "idle" };
}

const OS_NAMES: Record<string, string> = { darwin: "macOS", linux: "Linux" };

// platformText is a machine's OS and CPU: "macOS, arm64, 10 CPUs". Empty until a check has found them.
export function platformText({ os, arch, cpus }: { os?: string; arch?: string; cpus?: number }): string {
  if (!os) return "";
  return [OS_NAMES[os] ?? os, arch, cpus ? `${cpus} ${cpus === 1 ? "CPU" : "CPUs"}` : ""].filter(Boolean).join(", ");
}

// loadText is a machine's jobs against its sessions at once (0: no cap). The two are set side by side, not as "2 of 5":
// a job waiting only for a Merge click holds no session, so there can be more jobs than sessions.
export function loadText(jobs: number, sessionsAtOnce: number): string {
  return `${jobs} ${jobs === 1 ? "job" : "jobs"}, ${sessionsAtOnce > 0 ? `${sessionsAtOnce} at once` : "no cap"}`;
}

// workerExtras is what a worker's line adds under it: that it is a cloud worker with its usage this month, how many
// problems inside stop its jobs, and how many warnings are inside, which don't change its state; while it is being set up,
// the step that needs the operator instead.
export function workerExtras(w: Worker): string {
  const waiting = w.setup.find((s) => s.state === "needs-you");
  const problems = w.readiness?.problems ?? [];
  const blocking = problems.filter((p) => p.blocks).length;
  const warnings = problems.length - blocking;
  return [
    w.cloud ? "Cloud worker" : "",
    w.usageCents !== undefined ? `${dollars(w.usageCents)} this month` : "",
    w.settingUp ? (w.canFinish ? "Ready to finish" : waiting ? `${stepName(waiting.step)} needs you` : "") : "",
    w.settingUp ? "" : blocking > 0 ? (blocking === 1 ? "1 problem stops its jobs" : `${blocking} problems stop its jobs`) : "",
    warnings > 0 && !w.settingUp ? `${warnings} ${warnings === 1 ? "warning" : "warnings"}` : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

// MachineRow is a machine in the list: its line, a button that opens and closes its details under it.
export function MachineRow({
  name,
  state,
  platform,
  load,
  extras,
  open,
  takesFocus = false,
  onToggle,
  children,
}: {
  name: string;
  state: MachineState;
  platform: string;
  load: string;
  extras?: string;
  open: boolean;
  takesFocus?: boolean; // its line takes the focus: it was added just now, or a link here opened it
  onToggle: () => void;
  children: ReactNode;
}) {
  const id = useId();
  const line = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (takesFocus) line.current?.focus();
  }, [takesFocus]);
  return (
    <li aria-label={name} className="machine">
      <button ref={line} type="button" className="machine-line" aria-expanded={open} aria-controls={id} onClick={onToggle}>
        <span className="machine-name">{name}</span>{" "}
        <span className={`machine-state machine-${state.tone}`}>{state.word}</span>{" "}
        <span className="machine-platform">{platform}</span>{" "}
        <span className="machine-load">{load}</span>{" "}
        {extras && <span className="machine-extras">{extras}</span>}
        <span className="machine-chevron" aria-hidden="true">
          {open ? "▾" : "▸"}
        </span>
      </button>
      <MachinePanel id={id} open={open}>
        {children}
      </MachinePanel>
    </li>
  );
}

// MachinePanel is the place under a line, or for a new machine at the end of the list, where details open. What is in it
// is made when it first opens and then stays, hidden while it is closed, so an unsaved number or a sign-in under way is
// still there when it opens again.
export function MachinePanel({ id, open, children }: { id: string; open: boolean; children: ReactNode }) {
  const opened = useRef(false);
  if (open) opened.current = true; // safe to repeat: once opened it stays so
  return (
    <div id={id} className="machine-panel" hidden={!open}>
      {opened.current && children}
    </div>
  );
}
