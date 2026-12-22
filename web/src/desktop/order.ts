// The one order of the desktop's windows, on the taskbar, in a phone's Windows list and when tiled: A to Z by the
// name shown, ignoring case, runs of digits compared as numbers (spec-2 before spec-10). Equal names go by key, so
// the order is the same at every read of the state, whatever order the server lists them in.
const names = new Intl.Collator(undefined, { numeric: true, sensitivity: "accent" });

/** The name an item goes by: its own, without the worker its label can add, so every list agrees. */
export const nameOf = (it: { name?: string; label: string }) => it.name ?? it.label;

/** Sorted by the name shown, as name gives it, into a new array. */
export function byName<T extends { key: string }>(list: readonly T[], name: (it: T) => string): T[] {
  return [...list].sort((a, b) => names.compare(name(a), name(b)) || compareKeys(a, b));
}

/** Sorted by key alone, into a new array: an order that no name changes. */
export function byKey<T extends { key: string }>(list: readonly T[]): T[] {
  return [...list].sort(compareKeys);
}

const compareKeys = (a: { key: string }, b: { key: string }) => (a.key < b.key ? -1 : a.key > b.key ? 1 : 0);
