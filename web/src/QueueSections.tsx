import { useSyncExternalStore } from "react";
import { numbers, type QueueItem } from "./api";
import { notify, subscribe } from "./pageStore";

// The queue shows its first HEAD items (what Auto would start next) until Show all; past FILTER_FROM items in all,
// across the queue, held out, skipped, triage, human, waiting and open pull requests, the panel offers a filter.
export const HEAD = 10;
export const FILTER_FROM = 10;

type Section = "queue" | "held" | "skipped" | "triage" | "human" | "waiting" | "pulls";

// Which of a repo's sections are open, and whether its whole queue shows, for the life of the page: a re-render, a
// poll or the panel mounted again keeps them. The queue starts open, the others closed.
const remembered = new Map<string, Partial<Record<Section | "all", boolean>>>();

const DEFAULTS: Record<Section | "all", boolean> = { queue: true, held: false, skipped: false, triage: false, human: false, waiting: false, pulls: false, all: false };

// setShown sets one of a repo's remembered switches, from anywhere: a card that is showing follows.
export function setShown(repo: string, what: Section | "all", v: boolean) {
  remembered.set(repo, { ...remembered.get(repo), [what]: v });
  notify();
}

// useShown is one of a repo's remembered switches, with its setter.
export function useShown(repo: string, what: Section | "all"): [boolean, (v: boolean) => void] {
  const v = useSyncExternalStore(subscribe, () => remembered.get(repo)?.[what] ?? DEFAULTS[what]);
  return [v, (next) => setShown(repo, what, next)];
}

// useAllHuman is whether Overview's Human section shows every issue, remembered as a repo's switches are: under no repo.
export const useAllHuman = () => useShown("", "all");

// forgetSections drops every remembered switch, as a page load does (a test's cleanup).
export function forgetSections() {
  remembered.clear();
}

export type Match = (n: number, title: string) => boolean;

// matcher is the filter as a test on a number and a title: `#123` or `123` matches that number, and any text matches
// a title that contains it, letter case aside. An empty filter is null: nothing is filtered.
export function matcher(filter: string): Match | null {
  const q = filter.trim().toLowerCase();
  if (q === "") return null;
  const num = /^#?(\d+)$/.exec(q)?.[1];
  return (n, title) => (num !== undefined && n === Number(num)) || title.toLowerCase().includes(q);
}

// itemMatches says whether a queue or skipped item matches: a spec by its number or title, an issue group when any of
// its issues does.
export function itemMatches(it: QueueItem, m: Match): boolean {
  if (it.kind === "spec") return it.number !== undefined && m(it.number, it.title ?? "");
  return (it.issues ?? []).some((is) => m(is.number, is.title));
}

// SectionHeading is a section's heading: a toggle with its name and count, "N" or, while filtering, "X of N" (shown of
// total).
export function SectionHeading({
  id,
  name,
  open,
  onToggle,
  shown,
  total,
  filtering,
}: {
  id: string; // the section's body, there only while it is open
  name: string;
  open: boolean;
  onToggle: () => void;
  shown: number;
  total: number;
  filtering: boolean;
}) {
  return (
    <h3 className="section-head">
      <button type="button" className="repo-toggle" aria-expanded={open} aria-controls={open ? id : undefined} onClick={onToggle}>
        <span aria-hidden="true">{open ? "\u25BE" : "\u25B8"}</span>
        {name} ({filtering ? `${shown} of ${total}` : total})
      </button>
    </h3>
  );
}

// Filter is the panel's filter box.
export function Filter({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <p className="queue-filter">
      <label>
        Filter <input type="search" value={value} placeholder="#123 or a title" onChange={(e) => onChange(e.target.value)} />
      </label>
    </p>
  );
}

export function key(it: QueueItem): string {
  return `${it.kind}-${numbers(it).join("-")}`;
}
