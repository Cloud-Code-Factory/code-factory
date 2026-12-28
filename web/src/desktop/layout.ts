// The desktop's arrangement, kept per browser in localStorage (deliberately not on the server: each screen gets
// its own). A browser that can't store anything starts tiled each visit. Written from a spec.
import type { Rect } from "./geometry";

export interface Win extends Rect {
  /** Stacking order, higher in front. */
  z: number;
  /** Minimized. */
  min?: boolean;
  /** Minimized by Spotlight, not by hand: it comes back when there's room, or when Spotlight is turned off. Only with min. */
  bySpotlight?: boolean;
  /** Maximized. */
  max?: boolean;
  /** Size and place before it snapped to a side, taken back when dragged off. */
  restore?: Rect;
  /** The half it's snapped to (follows the desk as it resizes). */
  side?: "left" | "right";
  /** Put where it is by hand (dragged, resized, snapped or cascaded) since it was last tiled. */
  moved?: boolean;
  /** ms timestamp of its last use (a move, a raise, being the big one until now): the oldest are the ones forgotten, and
   * the ones Spotlight minimizes. Arranging the windows keeps their order by it. */
  used: number;
}

export interface Layout {
  /** By window key (a job's id, or another key). */
  wins: Record<string, Win>;
  /** Non-job windows opened from the taskbar (tmux windows code-factory doesn't own). */
  opened: string[];
  /** Keys in order of use, latest first; absent until first set. */
  recent?: string[];
  /** Auto tile on. */
  autoTile?: boolean;
  /** Spotlight on; never with autoTile. The big window is the one in front (frontWindow), so it isn't kept. */
  spotlight?: boolean;
  /** Spotlight's column, top to bottom, as last arranged; absent until first set. */
  column?: string[];
}

const KEY = "code-factory.desktop.v1";
const KEEP = 60;

export function emptyLayout(): Layout {
  return { wins: {}, opened: [] };
}

const finite = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v);
const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null;
const strings = (v: unknown[]): string[] => v.filter((s): s is string => typeof s === "string");

function isRect(v: unknown): v is Rect {
  return isObject(v) && finite(v.x) && finite(v.y) && finite(v.w) && finite(v.h);
}

function loadWin(v: unknown): Win | null {
  if (!isRect(v)) return null;
  const o = v as unknown as Record<string, unknown>;
  if (!finite(o.z) || !finite(o.used)) return null;
  if ("restore" in o && o.restore !== undefined && !isRect(o.restore)) return null;
  const w = { ...o } as unknown as Win;
  if (w.side !== undefined && w.side !== "left" && w.side !== "right") delete w.side;
  if (w.side !== undefined && w.restore === undefined) delete w.side;
  if (w.restore !== undefined && w.side === undefined) delete w.restore;
  if (w.bySpotlight !== undefined && (w.bySpotlight !== true || !w.min)) delete w.bySpotlight;
  return w;
}

/** The stored arrangement, checked; empty when there's none or it can't be read. Never throws. */
export function loadLayout(): Layout {
  try {
    const raw = localStorage.getItem(KEY);
    if (raw === null) return emptyLayout();
    const v: unknown = JSON.parse(raw);
    if (!isObject(v)) return emptyLayout();
    const wins: Record<string, Win> = {};
    if (isObject(v.wins)) {
      for (const [k, stored] of Object.entries(v.wins)) {
        const w = loadWin(stored);
        if (w) wins[k] = w;
      }
    }
    const l: Layout = { wins, opened: Array.isArray(v.opened) ? strings(v.opened) : [] };
    if (Array.isArray(v.recent)) l.recent = strings(v.recent);
    if (v.spotlight === true) {
      l.spotlight = true;
      if (Array.isArray(v.column)) l.column = strings(v.column);
      return l;
    }
    if (v.autoTile === true) l.autoTile = true;
    return broughtBack(l); // nothing else would show what Spotlight minimized
  } catch {
    return emptyLayout();
  }
}

/** Stores the arrangement, keeping the 60 most recently used windows and the first 60 recent keys. */
export function saveLayout(l: Layout): void {
  const entries = Object.entries(l.wins);
  let wins = l.wins;
  if (entries.length > KEEP) {
    const kept = new Set(
      [...entries]
        .sort(([, a], [, b]) => b.used - a.used)
        .slice(0, KEEP)
        .map(([k]) => k),
    );
    wins = Object.fromEntries(entries.filter(([k]) => kept.has(k)));
  }
  const out: Layout = { ...l, wins };
  if (l.recent) out.recent = l.recent.slice(0, KEEP);
  try {
    localStorage.setItem(KEY, JSON.stringify(out));
  } catch {
    // This visit's arrangement still holds.
  }
}

/**
 * The key of the window in front, of keys (the windows open): the one full window, else the highest that has a place
 * and isn't minimized. The one definition of "in front": the taskbar, the window frames and Needs you's list use it.
 */
export function frontWindow(l: Layout, keys: Iterable<string>, full: string | null): string | null {
  if (full !== null) return full;
  let front: string | null = null;
  for (const k of keys) {
    const w = l.wins[k];
    if (w && !w.min && (front === null || w.z >= l.wins[front]!.z)) front = k;
  }
  return front;
}

/** The windows Spotlight minimized shown again; those minimized by hand stay so. */
export function broughtBack(l: Layout): Layout {
  if (!Object.values(l.wins).some((w) => w.bySpotlight)) return l;
  const wins = Object.entries(l.wins).map(([k, w]) => [k, w.bySpotlight ? { ...w, min: false, bySpotlight: undefined } : w]);
  return { ...l, wins: Object.fromEntries(wins) };
}

/** A window minimized by hand. */
export const minimized = (w: Win): Win => ({ ...w, min: true, bySpotlight: undefined });

/** Orders window keys by use, the latest first; of two last used at once, the one further in front. */
export const byUse = (l: Layout) => (a: string, b: string) =>
  l.wins[b]!.used - l.wins[a]!.used || l.wins[b]!.z - l.wins[a]!.z;

/** That window in front and shown. */
export function raised(l: Layout, key: string): Layout {
  const w = l.wins[key];
  if (!w) return l;
  let top = 0;
  for (const o of Object.values(l.wins)) top = Math.max(top, o.z);
  const alone = Object.entries(l.wins).every(([k, o]) => k === key || o.z < top);
  if (w.z === top && alone && !w.min) return l;
  return { ...l, wins: { ...l.wins, [key]: { ...w, z: top + 1, min: false, bySpotlight: undefined, used: Date.now() } } };
}

/**
 * Spotlight's big window changing from `was`, `showing` being the windows on show till then, of keys (the windows open).
 * `was` still showing was in use until now. Gone (closed or minimized), it leaves the front to whichever of the others
 * was used last, not the next highest: unless one just shown or opened by hand has come to the front itself.
 */
export function handedOver(l: Layout, keys: string[], was: string | null, showing: string[]): Layout {
  const front = frontWindow(l, keys, null);
  if (was === null || front === null || front === was) return l;
  const old = l.wins[was];
  if (old && !old.min && keys.includes(was)) {
    return { ...l, wins: { ...l.wins, [was]: { ...old, used: Math.max(old.used, l.wins[front]!.used) } } };
  }
  if (!showing.includes(front)) return l;
  const left = keys.filter((k) => showing.includes(k) && l.wins[k] && !l.wins[k].min);
  return raised(l, left.sort(byUse(l))[0] ?? front);
}

/** Full-window mode moving from window `from` to `to`: `from` minimized, `to` raised. */
export function switchedFull(l: Layout, from: string, to: string): Layout {
  const f = l.wins[from];
  let next = l;
  if (f && from !== to && (!f.min || f.bySpotlight)) next = { ...l, wins: { ...l.wins, [from]: minimized(f) } };
  return raised(next, to);
}

/** `key` becomes the most recently used; `byZ` (front first) is the order when none is recorded yet. */
export function usedNow(l: Layout, key: string, byZ: string[]): Layout {
  const start = l.recent ?? byZ;
  if (start[0] === key) return l.recent ? l : { ...l, recent: start.slice(0, KEEP) };
  return { ...l, recent: [key, ...start.filter((k) => k !== key)].slice(0, KEEP) };
}

/** Makes sure a window exists for `key`: a job (`listed`) already has one; another key is added to `opened`. */
export function withWindow(l: Layout, key: string, listed: boolean): Layout {
  if (listed || l.opened.includes(key)) return l;
  return { ...l, opened: [...l.opened, key] };
}
