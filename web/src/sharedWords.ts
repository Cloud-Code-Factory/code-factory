import type { DisplayNext } from "./generated/server";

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

// AUTO_WORDS says whether a repo's Auto starts what is up next there by itself.
export const AUTO_WORDS: Record<DisplayNext["auto"], string> = { on: "Auto on", off: "Auto off", paused: "Auto paused" };

// What is said with nothing running, waiting on you or failed.
export const ALL_QUIET = "All quiet: nothing is running or waiting on you";
