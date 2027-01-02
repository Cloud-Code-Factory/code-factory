import { useSyncExternalStore } from "react";
import { notify, subscribe } from "./pageStore";

// The All / Mine switch of a repo's section, for its triage queue, its human and waiting issues and its open pull requests.
// The server decides what is Mine; the page only filters by it.

// Each list's repos that show only Mine, kept in this browser under one versioned key a list, as the repos toggled by
// hand are (RepoPanel); a repo left out shows All. A browser that keeps nothing switches for the visit only.
const KEYS = {
  triage: "code-factory.triage-mine.v1",
  human: "code-factory.human-mine.v1",
  waiting: "code-factory.waiting-mine.v1",
  pulls: "code-factory.pulls-mine.v1",
};

type List = keyof typeof KEYS;

// What this page shows, read from the browser once: a switch in another tab changes this one at its next load.
const shown = new Map<string, boolean>();

function loadMine(list: List): Record<string, boolean> {
  try {
    const v: unknown = JSON.parse(window.localStorage.getItem(KEYS[list]) ?? "{}");
    return v && typeof v === "object" ? (v as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

function showsMine(list: List, repo: string): boolean {
  const key = `${list} ${repo}`;
  let mine = shown.get(key);
  if (mine === undefined) {
    mine = loadMine(list)[repo] === true;
    shown.set(key, mine);
  }
  return mine;
}

function showMine(list: List, repo: string, mine: boolean) {
  shown.set(`${list} ${repo}`, mine);
  try {
    window.localStorage.setItem(KEYS[list], JSON.stringify({ ...loadMine(list), [repo]: mine }));
  } catch {
    /* not kept: this visit's choice still holds */
  }
  notify();
}

// useMine is whether a repo's list shows only Mine, with its setter. Every component that reads the same one follows it.
export function useMine(list: List, repo: string): [boolean, (v: boolean) => void] {
  const mine = useSyncExternalStore(subscribe, () => showsMine(list, repo));
  return [mine, (next) => showMine(list, repo, next)];
}

// useMineRepos is which of repos show only Mine in their list, for a list over several repos; it follows their switches
// as useMine does.
export function useMineRepos(list: List, repos: string[]): string[] {
  // As one string, which stays the same value while nothing changes. A repo's name has no space.
  const names = useSyncExternalStore(subscribe, () => repos.filter((r) => showsMine(list, r)).join(" "));
  return names.split(" ");
}

// forgetMine drops what this page shows, as a page load does (a test's cleanup); what the browser keeps stays.
export function forgetMine() {
  shown.clear();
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
