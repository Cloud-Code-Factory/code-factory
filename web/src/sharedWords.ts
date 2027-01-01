import type { DisplayNext, WorkerHealth } from "./generated/server";

// Words the console's Overview and the wall display both use, so they say the same thing the same way. What they call
// a job's status is in statusWords.ts.

// duration is how long something has gone on, to the minute.
export function duration(seconds: number): string {
  const min = Math.floor(seconds / 60);
  if (min < 1) return "under a minute";
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  return h < 24 ? `${h} h ${min % 60} min` : `${Math.floor(h / 24)} d ${h % 24} h`;
}

// timeLeft is how long until a finish estimate, "2h 10m" or "34m", and "0m" once it has passed.
export function timeLeft(finish: Date, now: Date): string {
  const mins = Math.max(0, Math.round((finish.getTime() - now.getTime()) / 60000));
  const h = Math.floor(mins / 60);
  return `${h > 0 ? `${h}h ` : ""}${mins % 60}m`;
}

// AUTO_WORDS says whether a repo's Auto starts what is up next there by itself.
export const AUTO_WORDS: Record<DisplayNext["auto"], string> = { on: "Auto on", off: "Auto off", paused: "Auto paused" };

// usageLeft is what is left of an account's usage windows, or that its usage isn't known when there are none.
export function usageLeft(left: { window: string; percent: number }[]): string {
  if (left.length === 0) return "usage not known";
  return `${left.map((w) => `${windowNames[w.window] ?? w.window} ${w.percent}%`).join(", ")} left`;
}

const windowNames: Record<string, string> = { five_hour: "5 h", seven_day: "7 d" };

// accountName is an account's name, where "" is the default account.
export const accountName = (name: string): string => name || "Default account";

// healthWords say how a worker is.
export const healthWords: Record<WorkerHealth["health"], string> = { ok: "OK", problem: "problem", checking: "checking", "setting-up": "being set up" };

// percent is a figure, or a placeholder (not 0%) while it isn't known.
export const percent = (n?: number): string => (n === undefined ? "–" : `${n}%`);

// machineUse is a machine's CPU and memory, in percent.
export const machineUse = (cpu?: number, memory?: number): string => `CPU ${percent(cpu)} mem ${percent(memory)}`;

// What is said with nothing running, waiting on you or failed.
export const ALL_QUIET = "All quiet: nothing is running or waiting on you";
