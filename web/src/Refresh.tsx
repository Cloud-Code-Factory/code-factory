import { useEffect, useState } from "react";
import { refreshFromGitHub } from "./api";
import { errorMessage, usePending } from "./Pending";

// readAgo is when the queues were last read from GitHub, as the refresh icon's tooltip says it: "Read from GitHub just
// now", "… 2 min ago", or, before the first read, "Not read from GitHub yet".
export function readAgo(readAt: string | undefined, now: number = Date.now()): string {
  const at = readAt ? Date.parse(readAt) : NaN;
  if (Number.isNaN(at)) return "Not read from GitHub yet";
  const mins = Math.floor(Math.max(0, now - at) / 60_000);
  if (mins < 1) return "Read from GitHub just now";
  if (mins < 60) return `Read from GitHub ${mins} min ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `Read from GitHub ${hours} h ago`;
  const days = Math.floor(hours / 24);
  return `Read from GitHub ${days} ${days === 1 ? "day" : "days"} ago`;
}

// RefreshButton is the Repos view's refresh icon: it reads every repo's queue and triage queue from GitHub now (a
// full pass: merged pull requests are noticed and Auto fills free slots too), instead of waiting for the refresh. While
// the pass runs the icon spins and the button is disabled; when it ends, onChange fetches the state at once. Its
// tooltip says when GitHub was last read, kept up to date every 30 s with no new props. A refusal goes to onProblem.
export function RefreshButton({
  readAt,
  onChange,
  onProblem,
}: {
  readAt?: string; // the state's queuesReadAt
  onChange: () => Promise<void>;
  onProblem: (problem: string | null) => void;
}) {
  const [busy, run] = usePending();
  const now = useNow(30_000);
  const click = () =>
    void run(async () => {
      onProblem(null);
      try {
        await refreshFromGitHub();
      } catch (err: unknown) {
        onProblem(errorMessage(err));
      }
      await onChange();
    });
  return (
    <button
      type="button"
      className="icon-button refresh-button"
      aria-label="Refresh from GitHub"
      title={busy ? "Reading from GitHub…" : readAgo(readAt, now)}
      disabled={busy}
      aria-busy={busy || undefined}
      onClick={click}
    >
      <RefreshIcon />
    </button>
  );
}

// useNow is the time now, read again every ms milliseconds, so a relative time shown from it moves on by itself.
function useNow(ms: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(id);
  }, [ms]);
  return now;
}

// RefreshIcon is two arrows chasing round a circle, drawn as the gear is: about 1em square, in the button's text color,
// decorative (the button carries the name).
function RefreshIcon() {
  return (
    <svg
      className="icon"
      aria-hidden="true"
      viewBox="0 0 24 24"
      width="1em"
      height="1em"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M21 12a9 9 0 0 1-15.36 6.36L3 16" />
      <path d="M3 12a9 9 0 0 1 15.36-6.36L21 8" />
      <path d="M21 3v5h-5" />
      <path d="M3 21v-5h5" />
    </svg>
  );
}
