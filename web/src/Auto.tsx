import { useRef } from "react";
import type { GlobalEstimate, NoFinish, RepoEstimate, RepoState } from "./api";
import { useNarrow } from "./desktop/narrow";
import { PendingButton, usePending } from "./Pending";
import { useChipPopover, useKeptOnScreen } from "./popover";
import { timeLeft } from "./sharedWords";
import { PopoverIcon } from "./PopoverIcon";
import { nextJob, RunsOn } from "./RepoMachines";
import { offersWorkers } from "./WhereJobsRun";

// AutoControls is a repo's Auto switch, with workers where it runs, its sessions at once and the slots its jobs hold, where
// its next job would go, and why Auto is paused: an
// amber icon whose popover gives each pause's reason. A pause for failed jobs is lifted by turning Auto on again,
// so its Resume Auto stays beside the icon; the others (usage cap, login) lift themselves.
export function AutoControls({
  repo,
  paused,
  onAuto,
}: {
  repo: RepoState;
  paused: boolean; // the global Pause
  onAuto: (repo: string, on: boolean) => Promise<void>;
}) {
  const pauses = repo.pauses;
  const next = nextJob(repo, paused);
  // The switch takes no other change while one is being saved.
  const [switching, run] = usePending();
  return (
    <div className="auto-controls">
      <label>
        <input
          type="checkbox"
          checked={repo.auto}
          disabled={switching}
          aria-busy={switching || undefined}
          onChange={(e) => {
            const on = e.target.checked;
            void run(() => onAuto(repo.name, on));
          }}
        />
        Auto
      </label>{" "}
      {offersWorkers(repo) && <RunsOn repo={repo} />}{" "}
      <span>
        {repo.slotsHeld} of {repo.sessionsAtOnce} sessions at once in
        use
        {next && ` · ${next}`}
      </span>
      {pauses.length > 0 && (
        <>
          {" "}
          <span role="status" className="auto-paused">
            <PausedIcon reasons={pauses.map((p) => p.reason)} />
            {pauses.some((p) => p.kind === "failed-jobs") && (
              <PendingButton
                busyLabel="Resuming…"
                onClick={() => onAuto(repo.name, true)}
              >
                Resume Auto
              </PendingButton>
            )}
          </span>
        </>
      )}
      {repo.estimate && (
        <p data-testid="estimate">
          {join([
            ...rateAndFinish(repo.estimate),
            repo.estimate.held > 0 ? `+${repo.estimate.held} held` : null,
          ])}
        </p>
      )}
    </div>
  );
}

// PausedIcon is the ⚠ that says Auto is paused, named with the reasons. Its popover gives each in full.
function PausedIcon({ reasons }: { reasons: string[] }) {
  return (
    <PopoverIcon
      look="paused"
      label={`Auto paused: ${reasons.join("; ")}`}
      popover={reasons.map((r) => (
        <span key={r}>Auto paused: {r}</span>
      ))}
    >
      <span aria-hidden="true">⚠</span>
    </PopoverIcon>
  );
}

// GlobalFinish is a chip with the finish estimate over every repo with Auto on or with a typical job length while Auto
// is off; nothing when there is none.
export function GlobalFinish({ estimate }: { estimate?: GlobalEstimate }) {
  if (!estimate?.finish || estimate.why) return null;
  return <EstimateChip estimate={estimate} finish={new Date(estimate.finish)} />;
}

// AutoStatus is the header's lines on what Auto can't do now. The one line a memory pause shows while it is on (it
// covers every repo, so no repo repeats it): Auto paused when the Mac and every worker are memory-paused, else the machines
// Auto places nothing new on. That the Mac is slow is the slow Mac banner's to say (SlowMac). And a line while the Mac is running a capacity test.
export function AutoStatus({
  autoHeld,
  memoryPausedOn = [],
  macTesting = false,
}: {
  autoHeld: boolean; // every machine is held back, by a memory pause or, for the Mac, by being slow
  memoryPausedOn?: string[];
  macTesting?: boolean; // the Mac is running a capacity test
}) {
  return (
    <>
      {autoHeld && memoryPausedOn.includes("") ? (
        <p role="status" className="memory-pause">
          {memoryPausedOn.some((m) => m !== "")
            ? "Auto paused: every machine's memory pressure is critical. Running jobs carry on."
            : "Auto paused: the Mac's memory pressure is critical. Running jobs carry on."}
        </p>
      ) : (
        memoryPausedOn.length > 0 && (
          <p role="status" className="memory-pause">
            Auto places nothing new on{" "}
            {andList(
              memoryPausedOn.map((m) => (m === "" ? "the Mac" : m)),
            )}
            : {memoryPausedOn.length === 1 ? "its" : "their"} memory pressure is
            critical. {autoHeld ? "Running jobs carry on." : "Jobs go to the other machines; running jobs carry on."}
          </p>
        )
      )}
      {macTesting && (
        <p role="status" className="memory-pause">
          The Mac is running a capacity test: no job or terminal starts on it until that ends. Jobs on workers carry on.
        </p>
      )}
    </>
  );
}

// EstimateChip is when all repos should finish, with the time left: "~11:17 PM (in 45m)". On a narrow screen a finish that
// isn't today is the date and time alone, "~Dec 18, 9:05 AM", so the header keeps to two lines: the time left is then in
// its name and the popover's first line. Its popover says the rest, a fact a line, leaving out what doesn't apply; at
// least one does, as a finish comes from a rate or from the running jobs of repos that are paused, have Auto off or have
// no rate yet. On a narrow screen the popover spans the screen; on a wider one it opens under the chip, moved left when it would run past the screen's right edge.
function EstimateChip({
  estimate,
  finish,
}: {
  estimate: GlobalEstimate;
  finish: Date;
}) {
  const narrow = useNarrow();
  const { open, wrap, popoverId, button } = useChipPopover();
  const popover = useRef<HTMLDivElement>(null);
  useKeptOnScreen(popover, open && !narrow);
  const now = new Date();
  const at = finishAt(finish, now);
  const short = narrow && !isToday(finish, now);
  const name = `All repos should finish around ${at.slice(1)}`; // "around" says the "~"
  const { rate, noRate, pausedRunning, paused, autoOff, notEstimated } = estimate;
  return (
    <div className="estimate-wrap" ref={wrap}>
      <button
        {...button}
        className="estimate-chip"
        aria-label={name}
        title={`${name}. ${narrow ? "Tap" : "Click"} for details.`}
      >
        {short ? `~${finishTime(finish, now)}` : at}
      </button>
      {open && (
        <div
          ref={popover}
          id={popoverId}
          className={`estimate-popover${narrow ? " compact" : ""}`}
        >
          {short && <p>{timeLeft(finish, now)} left</p>}
          {rate !== undefined && <p>{rateFigure(rate)} issues/h</p>}
          {noRate > 0 && (
            <p>{repoCount(noRate)} with no rate yet, running jobs only</p>
          )}
          {/* The rate, which may not be what is merging now, still counts every paused repo with work left; the
              finish takes only the running jobs of one, and leaves out one with none. */}
          {pausedRunning > 0 && (
            <p>{repoCount(pausedRunning)} paused, running jobs only</p>
          )}
          {paused > 0 && <p>{repoCount(paused)} paused, not counted</p>}
          {autoOff > 0 && (
            <p>{repoCount(autoOff)} with Auto off, running jobs only</p>
          )}
          {notEstimated > 0 && (
            <p>{repoCount(notEstimated)} with no estimate yet</p>
          )}
        </div>
      )}
    </div>
  );
}

// repoCount is "1 repo" or "3 repos".
function repoCount(n: number): string {
  return n === 1 ? "1 repo" : `${n} repos`;
}

// andList joins names as a sentence does: "a", "a and b", "a, b and c".
function andList(names: string[]): string {
  return names.length <= 1
    ? names.join("")
    : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

// GlobalPause stops all starting, in every repo; running jobs carry on. It is an icon: a Pause icon while starting goes
// on, else a Play icon that lifts the pause, with an amber Paused tag before it so the state shows at a glance and the
// icon stays put as the tag comes and goes. Each icon's hover says what it does.
export function GlobalPause({
  paused,
  onPause,
}: {
  paused: boolean;
  onPause: (on: boolean) => Promise<void>;
}) {
  return (
    <span className="global-pause">
      {paused && (
        <span role="status" className="paused-tag">
          Paused
        </span>
      )}
      <PendingButton
        className="icon-button"
        aria-label={paused ? "Resume starting" : "Pause all starting"}
        title={
          paused
            ? "Paused: nothing starts by itself. Running jobs carry on. Resume starting."
            : "Pause all starting: nothing new starts by itself, in any repo. Running jobs carry on."
        }
        busyLabel={paused ? "Resuming…" : "Pausing…"}
        busyInTitle
        onClick={() => onPause(!paused)}
      >
        {paused ? <PlayIcon /> : <PauseIcon />}
      </PendingButton>
    </span>
  );
}

// PauseIcon and PlayIcon are drawn as the gear is: about 1em square, in the button's text color, decorative (the
// button carries the name).
function PauseIcon() {
  return (
    <svg
      className="icon"
      aria-hidden="true"
      viewBox="0 0 24 24"
      width="1em"
      height="1em"
      fill="currentColor"
    >
      <rect x="6" y="4" width="4" height="16" rx="1" />
      <rect x="14" y="4" width="4" height="16" rx="1" />
    </svg>
  );
}

function PlayIcon() {
  return (
    <svg
      className="icon"
      aria-hidden="true"
      viewBox="0 0 24 24"
      width="1em"
      height="1em"
      fill="currentColor"
    >
      <path d="M7 4.5v15a1 1 0 0 0 1.53.85l12-7.5a1 1 0 0 0 0-1.7l-12-7.5A1 1 0 0 0 7 4.5z" />
    </svg>
  );
}

const noFinish: Record<NoFinish, string> = {
  "not-yet": "estimate after first merge",
  paused: "paused",
  "queue-empty": "queue empty",
  "no-history": "no merged job yet",
  "no-jobs": "no jobs running",
};

// rateAndFinish reads "4.2 issues/h", then "~3:40 PM (in 2h 10m)" or why there is no finish. A repo's estimate with
// Auto off is its typical job length over its running jobs, and says so: "Auto off · jobs take ~55m · running jobs
// ~3:40 PM (in 38m)". So is a paused repo's finish while jobs run: "4.2 issues/h · paused · running jobs ~3:40 PM (in
// 38m)". And so is one whose running jobs have all its work left, without the "paused".
function rateAndFinish(e: RepoEstimate): (string | null)[] {
  const rate = e.rate === undefined ? null : `${rateFigure(e.rate)} issues/h`;
  const length =
    e.jobLength === undefined ? null : `jobs take ~${duration(e.jobLength)}`;
  const finish = e.why
    ? noFinish[e.why]
    : e.finish
      ? `${e.autoOff || e.pausedRunning || e.runningOnly ? "running jobs " : ""}${finishAt(new Date(e.finish), new Date())}`
      : null;
  return [
    e.autoOff ? "Auto off" : null,
    rate,
    length,
    e.pausedRunning ? noFinish.paused : null,
    finish,
  ];
}

// rateFigure is a rate to one decimal; a small one would read 0.0, so it gets two.
function rateFigure(rate: number): string {
  return rate.toFixed(rate > 0 && rate < 0.1 ? 2 : 1);
}

// duration is seconds as "55m" or "1h 5m", to the nearest minute.
function duration(secs: number): string {
  const mins = Math.round(secs / 60);
  const h = Math.floor(mins / 60);
  return h > 0 ? `${h}h ${mins % 60}m` : `${mins}m`;
}

// finishAt is "~3:40 PM (in 2h 10m)", with the date in front when it isn't today.
function finishAt(finish: Date, now: Date): string {
  return `~${finishTime(finish, now)} (in ${timeLeft(finish, now)})`;
}

function isToday(finish: Date, now: Date): boolean {
  return finish.toDateString() === now.toDateString();
}

// finishTime is "3:40 PM", or "Dec 18, 9:05 AM" when it isn't today.
function finishTime(finish: Date, now: Date): string {
  const time = finish.toLocaleTimeString("en-US", {
    hour: "numeric",
    minute: "2-digit",
  });
  return isToday(finish, now)
    ? time
    : `${finish.toLocaleDateString("en-US", { month: "short", day: "numeric" })}, ${time}`;
}

function join(parts: (string | null)[]): string {
  return parts.filter((p) => p !== null).join(" · ");
}
