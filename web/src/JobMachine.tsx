import type { BlankTerminal, Job } from "./api";

// JobMachine says which worker a job runs on, and when that worker can't be reached: the job is kept, not
// failed, and isn't in Needs you; nothing for a job on this machine.
export function JobMachine({ job }: { job: Job }) {
  if (!job.worker) return null;
  return (
    <>
      <span className="job-machine" title={`Runs on the worker ${job.worker}`}>
        on {job.worker}
      </span>{" "}
      {job.unreachable && (
        <>
          <span
            className="job-unreachable"
            title={`The worker ${job.worker} can't be reached: the job is kept, its session carries on there, and Code Factory catches up once the worker is back`}
          >
            worker unreachable
          </span>{" "}
        </>
      )}
    </>
  );
}

// TerminalMachine is JobMachine for a blank terminal: which worker it runs on, and when that worker can't be
// reached (the terminal is kept, not dropped); nothing for one on this machine.
export function TerminalMachine({ terminal }: { terminal: BlankTerminal }) {
  if (!terminal.worker) return null;
  return (
    <>
      <span className="job-machine" title={`Runs on the worker ${terminal.worker}`}>
        on {terminal.worker}
      </span>{" "}
      {terminal.unreachable && (
        <>
          <span
            className="job-unreachable"
            title={`The worker ${terminal.worker} can't be reached: the terminal is kept, it carries on there, and its view comes back once the worker is back`}
          >
            worker unreachable
          </span>{" "}
        </>
      )}
    </>
  );
}
