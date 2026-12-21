import { useEffect, useId, useRef, useState } from "react";
import type { GlobalEstimate, NoFinish, RepoState } from "./api";
import { PendingButton, usePending } from "./Pending";

// AutoControls is a repo's Auto switch, its sessions at once and the slots its jobs hold, and why Auto is paused: an
// amber icon whose popover gives each pause's reason. A pause for failed jobs is lifted by turning Auto on again,
// so its Resume Auto stays beside the icon; the others (usage cap, login) lift themselves.
export function AutoControls({
  repo,
  onAuto,
}: {
  repo: RepoState;
  onAuto: (repo: string, on: boolean) => Promise<void>;
}) {
  const pauses = repo.pauses;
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
      <span>
        {repo.slotsHeld} of {repo.sessionsAtOnce} sessions at once in
        use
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
            ...rateAndFinish(repo.estimate, repo.estimate.autoOff),
            repo.estimate.held > 0 ? `+${repo.estimate.held} held` : null,
          ])}
        </p>
      )}
    </div>
  );
}

// PausedIcon is the ⚠ that says Auto is paused, named with the reasons. Its popover gives each in full: it opens while
// a mouse hovers it or the keyboard focuses it, and a tap (or click) toggles it; Escape or a tap outside closes it.
// A tap focuses the button too, so focus from a pointer doesn't open it: the tap's click does.
type OpenedBy = "hover" | "focus" | "click";
function PausedIcon({ reasons }: { reasons: string[] }) {
  const [opened, setOpened] = useState<OpenedBy | null>(null);
  const pointing = useRef(false);
  const wrap = useRef<HTMLSpanElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const id = useId();
  const lines = reasons.map((r) => `Auto paused: ${r}`);

  useEffect(() => {
    if (opened === null) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpened(null);
    };
    const onDown = (e: Event) => {
      if (wrap.current && !wrap.current.contains(e.target as Node))
        setOpened(null);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("mousedown", onDown);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("mousedown", onDown);
    };
  }, [opened]);

  return (
    <span className="paused-icon-wrap" ref={wrap}>
      <button
        ref={button}
        type="button"
        className="paused-icon"
        aria-label={`Auto paused: ${reasons.join("; ")}`}
        aria-expanded={opened !== null}
        aria-describedby={opened !== null ? `${id}-tip` : undefined}
        onPointerEnter={(e) => {
          if (e.pointerType !== "touch" && opened === null) setOpened("hover");
        }}
        onPointerLeave={(e) => {
          if (e.pointerType !== "touch" && opened === "hover") setOpened(null);
        }}
        onPointerDown={() => {
          pointing.current = true;
        }}
        onFocus={() => {
          if (!pointing.current && opened === null) setOpened("focus");
        }}
        onBlur={() => {
          if (opened === "focus") setOpened(null);
        }}
        onClick={() => {
          pointing.current = false;
          setOpened((o) => (o === "click" ? null : "click"));
        }}
      >
        <span aria-hidden="true">⚠</span>
      </button>
      {opened !== null && (
        <span id={`${id}-tip`} role="tooltip" className="paused-popover">
          {lines.map((l) => (
            <span key={l}>{l}</span>
          ))}
        </span>
      )}
    </span>
  );
}

// GlobalPause stops all starting, in every repo; running jobs carry on.
// Beside it, the one line a memory pause shows while it is on (it covers every repo, so no repo repeats it): Auto
// paused when every machine is memory-paused, else the machines Auto places nothing new on. Then the
// estimate over every repo with Auto on or with a typical job length while Auto is off, when there is one.
export function GlobalPause({
  paused,
  memoryPaused,
  memoryPausedOn = [],
  estimate,
  onPause,
}: {
  paused: boolean;
  memoryPaused: boolean;
  memoryPausedOn?: string[];
  estimate?: GlobalEstimate;
  onPause: (on: boolean) => Promise<void>;
}) {
  return (
    <>
      <PauseButton paused={paused} onPause={onPause} />
      {memoryPaused ? (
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
            critical. Jobs go to the other machines; running jobs carry on.
          </p>
        )
      )}
      {estimate && (
        <p data-testid="global-estimate">
          All repos:{" "}
          {join([
            ...rateAndFinish(estimate),
            count(estimate.paused, "paused"),
            count(estimate.autoOff, "Auto off"),
            // With no repo rated, "estimate after first merge" already says it.
            estimate.why === "not-yet"
              ? null
              : count(estimate.notEstimated, "not yet estimated"),
          ])}
        </p>
      )}
    </>
  );
}

// andList joins names as a sentence does: "a", "a and b", "a, b and c".
function andList(names: string[]): string {
  return names.length <= 1
    ? names.join("")
    : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

// PauseButton is the global Pause as an icon: a Pause icon while starting goes on, else a Play icon that lifts
// the pause, with an amber Paused tag beside it so the state shows at a glance. Each icon's hover says what it does.
function PauseButton({
  paused,
  onPause,
}: {
  paused: boolean;
  onPause: (on: boolean) => Promise<void>;
}) {
  return paused ? (
    <span className="global-pause">
      <PendingButton
        className="icon-button"
        aria-label="Resume starting"
        title="Paused: nothing starts by itself. Running jobs carry on. Resume starting."
        busyLabel="Resuming…"
        busyInTitle
        onClick={() => onPause(false)}
      >
        <PlayIcon />
      </PendingButton>
      <span role="status" className="paused-tag">
        Paused
      </span>
    </span>
  ) : (
    <span className="global-pause">
      <PendingButton
        className="icon-button"
        aria-label="Pause all starting"
        title="Pause all starting: nothing new starts by itself, in any repo. Running jobs carry on."
        busyLabel="Pausing…"
        busyInTitle
        onClick={() => onPause(true)}
      >
        <PauseIcon />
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
// ~3:40 PM (in 38m)".
function rateAndFinish(
  e: { rate?: number; jobLength?: number; finish?: string; why?: NoFinish },
  off = false,
): (string | null)[] {
  // A small rate would read 0.0 at one decimal, so it gets two.
  const digits = e.rate !== undefined && e.rate > 0 && e.rate < 0.1 ? 2 : 1;
  const rate =
    e.rate === undefined ? null : `${e.rate.toFixed(digits)} issues/h`;
  const length =
    e.jobLength === undefined ? null : `jobs take ~${duration(e.jobLength)}`;
  const finish = e.why
    ? noFinish[e.why]
    : e.finish
      ? `${off ? "running jobs " : ""}${finishAt(new Date(e.finish), new Date())}`
      : null;
  return [off ? "Auto off" : null, rate, length, finish];
}

// duration is seconds as "55m" or "1h 5m", to the nearest minute.
function duration(secs: number): string {
  const mins = Math.round(secs / 60);
  const h = Math.floor(mins / 60);
  return h > 0 ? `${h}h ${mins % 60}m` : `${mins}m`;
}

// finishAt is "~3:40 PM (in 2h 10m)", with the date in front when it isn't today.
function finishAt(finish: Date, now: Date): string {
  const time = finish.toLocaleTimeString("en-US", {
    hour: "numeric",
    minute: "2-digit",
  });
  const day =
    finish.toDateString() === now.toDateString()
      ? ""
      : `${finish.toLocaleDateString("en-US", { month: "short", day: "numeric" })}, `;
  const mins = Math.max(
    0,
    Math.round((finish.getTime() - now.getTime()) / 60000),
  );
  const h = Math.floor(mins / 60);
  return `~${day}${time} (in ${h > 0 ? `${h}h ` : ""}${mins % 60}m)`;
}

// count is "+2 repos paused"; null for none.
function count(n: number, what: string): string | null {
  return n > 0 ? `+${n} ${n === 1 ? "repo" : "repos"} ${what}` : null;
}

function join(parts: (string | null)[]): string {
  return parts.filter((p) => p !== null).join(" · ");
}
