import type { BlankTerminal, Job } from "./api";

// NotResponding marks a job or terminal whose screen can't be read, with when it last was: what is said of it beside the
// mark may be old. Nothing while it can be read, and while its worker can't be reached, which has a mark of its own
// (JobMachine).
export function NotResponding({ of }: { of: Job | BlankTerminal }) {
  if (!of.notResponding) return null;
  const { lastRead } = of.notResponding;
  const text = `Not responding, ${lastRead ? `last read ${clock(lastRead)}` : "not read yet"}`;
  return (
    <span className="job-unreachable not-responding" title={`${text}: its screen can't be read, so what is shown of it may be old. Code Factory keeps trying`}>
      {text}
    </span>
  );
}

// clock is a time of day where the page is: "3:40:05 PM", to the second, as most marks last less than a minute.
const clock = (at: string): string => new Date(at).toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit", second: "2-digit" });
