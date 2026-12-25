import { useState } from "react";

// The All / Mine switch of a repo's section, for its triage queue and its open pull requests. The server decides what is
// Mine; the page only filters by it.

// Each list's repos that show only Mine, kept in this browser under one versioned key a list, as the repos toggled by
// hand are (RepoPanel); a repo left out shows All. A browser that keeps nothing switches for the visit only.
const KEYS = { triage: "code-factory.triage-mine.v1", pulls: "code-factory.pulls-mine.v1" };

type List = keyof typeof KEYS;

function loadMine(list: List): Record<string, boolean> {
  try {
    const v: unknown = JSON.parse(window.localStorage.getItem(KEYS[list]) ?? "{}");
    return v && typeof v === "object" ? (v as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

// useMine is whether a repo's list shows only Mine, with its setter.
export function useMine(list: List, repo: string): [boolean, (v: boolean) => void] {
  const [mine, setMine] = useState(() => loadMine(list)[repo] === true);
  const set = (next: boolean) => {
    setMine(next);
    try {
      window.localStorage.setItem(KEYS[list], JSON.stringify({ ...loadMine(list), [repo]: next }));
    } catch {
      /* not kept: this visit's choice still holds */
    }
  };
  return [mine, set];
}

// underMine is whether Mine lists it: it is yours, or it is listed only for its open terminal while the list isn't read
// (it has no title then), so that whose it is isn't known and its terminal must stay in reach.
export const underMine = (it: { mine?: boolean; title: string }): boolean => it.mine === true || !it.title;

// MineSwitch is the switch itself, named label.
export function MineSwitch({ label, mine, onMine }: { label: string; mine: boolean; onMine: (mine: boolean) => void }) {
  return (
    <div role="group" aria-label={label} className="mine-switch">
      <button type="button" aria-pressed={!mine} onClick={() => onMine(false)}>
        All
      </button>
      <button type="button" aria-pressed={mine} onClick={() => onMine(true)}>
        Mine
      </button>
    </div>
  );
}

// noneShown is what an open section says when the switch and the filter leave nothing of all.
export const noneShown = (mine: boolean, all: { mine?: boolean; title: string }[]): string =>
  mine && !all.some(underMine) ? "None of these are yours." : "No match.";
