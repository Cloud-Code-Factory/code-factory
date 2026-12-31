import { type Dispatch, type MouseEvent as ReactMouseEvent, type ReactNode, type SetStateAction, useEffect, useLayoutEffect, useRef, useState } from "react";
import { cascade, inView, maximized, place, reachable, type Rect, type Size, snapRect, spotlight, tile } from "./geometry";
import { broughtBack, byUse, frontWindow, handedOver, type Layout, minimized, switchedFull, type Win } from "./layout";
import { type TaskItem, Taskbar } from "./Taskbar";
import { useNarrow } from "./narrow";
import { byKey, byName, nameOf } from "./order";
import { type Clicked, WindowFrame } from "./WindowFrame";
import { WindowList, type Waiting } from "./WindowList";

// The desktop: a window per item, each moved by its title bar, resized by its edges, snapped to a half or the whole
// by dragging it to a side or the top, maximized, or taken full window. Tile and Cascade arrange them all. Where they
// are is this browser's (layout.ts), held by the page so others (Needs you, the Jobs list) can raise a window.
// Written fresh after the console's Desktop (SOURCE.md), cut down: no spaces, combined windows, Shell or laptop.
//
// The taskbar's buttons go A to Z by name (order.ts), and tiling and cascading place the windows in that order. Only the
// set of windows changing places or tiles any: a change of order alone (a tmux window renamed) moves nothing on the
// desk, nor any window's element in the page, which would take the keyboard from its terminal.
//
// A window seen for the first time gets a place: all tiled when none has one yet (a first visit, or a browser that
// keeps nothing), else wherever covers the least of those showing. Placing a window never moves the keyboard.
//
// Auto tile (kept with the arrangement): while it's on, the windows on show are tiled again, as Tile does, each time
// that set changes: a window opens or closes, is minimized or comes back. A new window is tiled in, not placed.
// Moving, sizing, snapping or arranging by hand is left until the next change.
//
// Spotlight (kept with the arrangement; never on with Auto tile): while it's on, the window in front is big and the
// others on show are in a column on its right, arranged again each time that set changes or another comes to the front.
// Which is big is only ever which is in front (layout.ts's frontWindow). The column's order is kept, since a window
// that comes to the front from it trades places with the big one. A small window comes to the front by a plain click, not
// a press (WindowFrame.tsx). A new window that wasn't opened by hand here goes behind the big one, so it joins the column.
// When the big one goes, the one used last of the rest takes over (layout.ts's handedOver).
// Of more windows than fit, it minimizes those used longest ago, marked (bySpotlight) apart from those minimized by hand:
// as places free up it brings them back, the one used last first, and all of them when it's turned off.
//
// A minimized window is in the taskbar only: its content (a terminal) isn't rendered, so its connection closes, and
// showing it again connects anew.
//
// On a narrow screen (a phone) there's no desktop and no taskbar: the Windows list (WindowList.tsx) stands in
// for them, and a row opens its window full screen, with a back chevron in place of Exit full window. The arrangement
// is left as it was, for when the screen is wide again. Across the breakpoint the window full window stays where it is
// in the page, so its terminal keeps its connection: a tablet rotated with a window open loses nothing.

// The layout with the windows of keys that are on show (placed, not minimized) arranged by how, in keys' order (the
// taskbar's): what Tile and Cascade do, and Auto tile. keepMax leaves a maximized window as it is (it follows the
// desk), for Auto tile when the desk's size changed. Being arranged isn't being used: they keep their order of use, only
// made recent, so that they aren't the ones the browser forgets.
function arranged(l: Layout, keys: string[], desk: Size, how: typeof tile, keepMax = false): Layout {
  const on = keys.filter((k) => l.wins[k] && !l.wins[k].min && !(keepMax && l.wins[k].max));
  const rects = how(on.length, desk);
  const now = Date.now();
  const use = [...on].sort(byUse(l));
  const wins = { ...l.wins };
  on.forEach((k, n) => {
    const used = now - use.indexOf(k);
    if (rects[n]) wins[k] = { ...wins[k]!, ...rects[n], max: false, restore: undefined, side: undefined, moved: undefined, used };
  });
  return { ...l, wins };
}

// A press this soon after a click made a small window big, and this near it, is that click's double: what is under the
// pointer by then is the window that took its place.
const DOUBLE_MS = 500;
const DOUBLE_PX = 8;

// A desk that changes size this soon after the browser window did changed because of it.
const RESIZE_MS = 500;
// The most a scrollbar takes: the page's comes and goes with a banner or a problem line, in a short window.
const SCROLLBAR = 20;

// placedByHand is whether any of items' windows was put where it is by hand since it was last tiled; a maximized one, which
// follows the desk, only counts with withMax.
const placedByHand = (l: Layout, items: DeskItem[], withMax = false) =>
  items.some(({ key }) => l.wins[key]?.moved && (withMax || !l.wins[key].max));

// Cascaded, the windows on show also stack in keys' order, each over the one before it: one left in front (raised, or
// opened since) would cover the titles of those after it.
function cascaded(l: Layout, keys: string[], desk: Size): Layout {
  const next = arranged(l, keys, desk, cascade);
  const wins = { ...next.wins };
  let z = Math.max(0, ...Object.values(wins).map((w) => w.z));
  for (const k of keys) if (wins[k] && !wins[k].min) wins[k] = { ...wins[k], z: ++z, moved: true };
  return { ...next, wins };
}

// The layout with the windows of keys that are on show, or that Spotlight minimized, arranged by Spotlight: `big` (the one
// in front) big, as many others as fit in the column, and the rest, those used longest ago, minimized. One on show stays
// so before one minimized comes back. With none on show, the one minimized that was used last becomes the big one.
// The column keeps its order, and a window new to it takes a place left in it, so that no other moves: when big comes
// from it, the window that was big (of the new ones, the highest) takes its place there. The rest go at its end, in keys'
// order. A maximized window stays maximized, over the place it has when restored, unless it was minimized here.
// `used` is left alone, as being arranged isn't being used.
function spotlit(l: Layout, keys: string[], big: string | null, desk: Size): Layout {
  const away = (k: string) => !!l.wins[k]!.bySpotlight;
  const ranked = keys
    .filter((k) => l.wins[k] && (!l.wins[k].min || away(k)))
    .sort((a, b) => Number(away(a)) - Number(away(b)) || byUse(l)(a, b));
  const main = big ?? ranked[0];
  const places = spotlight(ranked.length, desk);
  if (main === undefined || !places) return l;
  const others = ranked.filter((k) => k !== main);
  const stay = others.slice(0, places.column.length);

  const slots = (l.column ?? []).map((k) => (stay.includes(k) ? k : null)); // null: a place left
  const fresh = keys.filter((k) => stay.includes(k) && !slots.includes(k));
  const at = l.column?.indexOf(main) ?? -1;
  if (at >= 0 && fresh.length > 0) {
    const was = fresh.reduce((top, k) => (l.wins[k]!.z > l.wins[top]!.z ? k : top));
    slots[at] = was;
    fresh.splice(fresh.indexOf(was), 1);
  }
  const column = [...slots.map((k) => k ?? fresh.shift()), ...fresh].filter((k) => k !== undefined);

  const wins = { ...l.wins };
  const put = (k: string, r: Rect) => {
    const w = wins[k]!;
    wins[k] = { ...w, ...r, restore: undefined, side: undefined, moved: undefined };
    if (away(k)) wins[k] = { ...wins[k], min: false, max: false, bySpotlight: undefined };
  };
  put(main, places.big);
  column.forEach((k, n) => put(k, places.column[n]!));
  for (const k of others) if (!stay.includes(k)) wins[k] = { ...wins[k]!, min: true, bySpotlight: true };
  // One brought back never comes in front of the big one.
  const top = Math.max(...stay.map((k) => wins[k]!.z));
  if (wins[main]!.z <= top) wins[main] = { ...wins[main]!, z: top + 1 };
  // With no room for a column, the order is kept for when there is.
  return { ...l, wins, column: others.length > 0 && stay.length === 0 ? l.column : column };
}

export interface DeskItem {
  key: string;
  label: string;
  heading: ReactNode; // the title bar's content
  content: ReactNode; // what the window holds: a job's terminal
  attention?: boolean; // waiting on you: a badge on the window and its taskbar button
  flash?: boolean; // just started waiting on you
  closable?: boolean; // an unowned tmux window comes off the desktop by its X, which closes only the view
  closeButton?: ReactNode; // the title bar's last control, for a window it ends: a terminal's X
  // A phone's Windows list row: the window's own name (label, the window's accessible name, may add its worker), its
  // repo, its status in words (statusKey, a job's status, colours it) and the worker it runs on.
  name?: string;
  repo?: string;
  status?: string;
  statusKey?: string;
  worker?: string;
  taskWorker?: string; // an unowned tmux window's worker: named on its taskbar button, but not in its title bar or the Windows list, where only its icon (MachineIcon) says it
  why?: string; // waiting on you: why, as Needs you says it, and what to know before answering
  note?: string;
  details?: ReactNode; // what else the row shows: a job's issue links, pull request, use figures and error
}

// A tmux window code-factory doesn't own and that isn't open: in the taskbar only, opened by its button.
export interface Closed {
  key: string;
  label: string;
  worker?: string; // the worker it's on, for its button; a phone's Windows list has its icon alone
}

export function Desktop({
  items,
  layout,
  setLayout,
  full,
  front,
  byHand,
  onRaise,
  onFull,
  onExitFull,
  closed = [],
  onOpen,
  onClose,
  list = true,
  onRepos,
  onBack,
  backName,
  waiting,
  finished,
  onShowWaiting,
}: {
  items: DeskItem[];
  waiting?: Waiting[]; // a narrow screen's list: the jobs and terminals waiting on you with no window on the desktop
  finished?: ReactNode; // a narrow screen's list: its Finished section, after the rows
  onShowWaiting?: (key: string) => void; // a tap on one of those: Needs you's Show window
  list?: boolean; // a narrow screen shows the Windows list: false while another tab shows
  onRepos?: () => void; // the empty list's way to the Repos tab
  onBack?: () => void; // a narrow screen's back chevron, from full window to the tab behind it; onExitFull when left out
  backName?: string; // the back chevron's name, which says where it goes
  closed?: Closed[];
  onOpen?: (key: string) => void;
  onClose?: (key: string) => void;
  layout: Layout;
  setLayout: Dispatch<SetStateAction<Layout>>;
  full: string | null; // the window the address puts full window
  front: string | null; // the window in front (layout.ts's frontWindow)
  byHand: (key: string) => boolean; // whether a window was opened or shown by hand in this console, since the page opened
  onRaise: (key: string, withKeyboard: boolean) => void;
  onFull: (key: string) => void;
  onExitFull: () => void;
}) {
  const deskRef = useRef<HTMLDivElement>(null);
  const [desk, setDesk] = useState<Size>({ w: 0, h: 0 });
  const [snap, setSnap] = useState<{ rect: Rect; on: boolean } | null>(null);
  const narrow = useNarrow();

  // The desk is measured while it's there: on a wide screen.
  useLayoutEffect(() => {
    const el = deskRef.current;
    if (!el) return;
    const measure = () =>
      setDesk((d) => (d.w === el.clientWidth && d.h === el.clientHeight ? d : { w: el.clientWidth, h: el.clientHeight }));
    measure();
    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", measure);
      return () => window.removeEventListener("resize", measure);
    }
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [narrow]);

  // The desktop as last seen, for what changed since: its size, the windows on show, those Spotlight had minimized and the
  // one in front. null while there's no desktop.
  const lastSize = useRef<Size | null>(null);
  const lastKeys = useRef<string | null>(null);
  const lastAway = useRef<string[]>([]);
  const lastFront = useRef<string | null>(null);

  // The windows in the taskbar's order, and which they are, whatever their order.
  const ordered = byName(items, nameOf);
  const orderedKeys = ordered.map((i) => i.key);
  const keys = byKey(items).map((i) => i.key).join("\n");
  // The window in front on the desktop, whichever is full window over it.
  const deskFront = (l: Layout) => frontWindow(l, items.map((i) => i.key), null);
  const inSpotlight = (l: Layout) => spotlit(l, orderedKeys, deskFront(l), desk);
  useLayoutEffect(() => {
    if (narrow || desk.w === 0 || items.every((i) => layout.wins[i.key])) return;
    const wasFront = lastFront.current;
    const wasShown = lastKeys.current?.split("\n") ?? [];
    setLayout((l) => {
      const wins = { ...l.wins };
      let z = Math.max(0, ...Object.values(wins).map((w) => w.z));
      const now = Date.now();
      const known = ordered.filter((i) => wins[i.key]);
      if (l.autoTile || l.spotlight) {
        // Arranged in with the rest: in Spotlight behind the big one, but for a window opened by hand here.
        let under = Math.min(0, ...Object.values(wins).map((w) => w.z)) - ordered.length;
        for (const i of ordered) {
          if (wins[i.key]) continue;
          wins[i.key] = { x: 0, y: 0, w: 0, h: 0, z: l.spotlight && !byHand(i.key) ? under++ : ++z, used: now };
        }
        const next = { ...l, wins };
        return l.spotlight ? inSpotlight(handedOver(next, orderedKeys, wasFront ?? deskFront(l), wasShown)) : arranged(next, orderedKeys, desk, tile);
      }
      if (known.length === 0) {
        tile(ordered.length, desk).forEach((r, k) => {
          wins[ordered[k]!.key] = { ...r, z: ++z, used: now };
        });
      } else {
        const open = known.filter((i) => !wins[i.key]!.min).map((i) => reachable(wins[i.key]!, desk));
        for (const i of ordered) {
          if (wins[i.key]) continue;
          const r = place(open, desk);
          open.push(r);
          wins[i.key] = { ...r, z: ++z, used: now };
        }
      }
      return { ...l, wins };
    });
    // keys stands for items: which windows there are, not their order.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [narrow, desk.w, desk.h, keys]);

  const update = (key: string, f: (w: Win) => Win) =>
    setLayout((l) => {
      const w = l.wins[key];
      return w ? { ...l, wins: { ...l.wins, [key]: f(w) } } : l;
    });
  // Maximized or snapped to a half, a window follows the desk as it changes size: the browser window resized, or
  // a banner (an update, installing the console) or a problem line coming or going above it.
  const shown = (w: Win) => (w.max ? maximized(desk) : w.side ? snapRect(w.side, desk) : reachable(w, desk));

  const placed = !narrow && desk.w > 0 ? items.filter((i) => layout.wins[i.key]) : [];
  const onShow = placed.filter((i) => !layout.wins[i.key]!.min);
  // The window full window shows on any screen, placed or not: crossing the breakpoint keeps it, and its terminal.
  // In their keys' order, which nothing changes: an element moved in the page loses the keyboard.
  const rendered = byKey(items.filter((i) => i.key === full || (placed.includes(i) && !layout.wins[i.key]!.min)));
  const stacking = [...placed].sort((a, b) => layout.wins[a.key]!.z - layout.wins[b.key]!.z);

  // Tile and Cascade arrange the windows on show, and turn Spotlight off. Auto tile and Spotlight turn each other off;
  // turning Spotlight off tiles once. However it's turned off, the windows it minimized come back first.
  const noSpotlight = (l: Layout): Layout => ({ ...broughtBack(l), spotlight: false });
  const tileAll = () => setLayout((l) => arranged(noSpotlight(l), orderedKeys, desk, tile));
  const cascadeAll = () => setLayout((l) => cascaded(noSpotlight(l), orderedKeys, desk));
  const setAutoTile = (on: boolean) =>
    setLayout((l) =>
      on ? arranged({ ...noSpotlight(l), autoTile: true }, orderedKeys, desk, tile) : { ...l, autoTile: false },
    );
  const setSpotlight = (on: boolean) => {
    if (!on) return tileAll();
    setLayout((l) => {
      // Asked for, as Tile is, it takes a maximized window too. The column starts afresh, A to Z.
      const wins = Object.fromEntries(Object.entries(l.wins).map(([k, w]) => [k, w.max && !w.min ? { ...w, max: false } : w]));
      return inSpotlight({ ...l, wins, column: [], spotlight: true, autoTile: false });
    });
  };

  // Auto tile and Spotlight: the windows on show arranged again when that set changes, for Spotlight when another comes
  // to the front, or when the desk's size changes (a banner or
  // problem line coming or going, while none was placed by hand). Not when the desktop first shows them (a visit or
  // the screen wide again finds them where they were left), only on a change seen since.
  // When the desk's size changed, a maximized window stays maximized, even if the set changed in the same render (a
  // window opening as a problem line goes): a banner coming or going shouldn't undo it. In Spotlight it always does.
  // The windows Spotlight itself minimized or brought back aren't a change (one shown by hand comes to the front).
  const onShowKeys = byKey(onShow).map((i) => i.key).join("\n"); // the set, whatever its order
  const away = placed.filter((i) => layout.wins[i.key]!.bySpotlight).map((i) => i.key);
  const inFront = deskFront(layout);
  const browserResizedAt = useRef(-Infinity);
  useEffect(() => {
    const resized = () => {
      browserResizedAt.current = performance.now();
    };
    window.addEventListener("resize", resized);
    return () => window.removeEventListener("resize", resized);
  }, []);
  useLayoutEffect(() => {
    if (narrow || desk.w === 0) {
      // what changes while there's no desktop isn't a change seen: wide again, they stay put
      lastSize.current = null;
      lastKeys.current = null;
      // On a wide screen not measured yet, the one in front as the page opened, for one raised before the first showing.
      lastFront.current = narrow ? null : (lastFront.current ?? inFront);
      return;
    }
    const wasSize = lastSize.current;
    const wasKeys = lastKeys.current;
    const wasAway = lastAway.current;
    const wasFront = lastFront.current;
    lastSize.current = desk;
    lastKeys.current = onShowKeys;
    lastAway.current = away;
    lastFront.current = inFront;
    if (wasSize === null || wasKeys === null || !(layout.autoTile || layout.spotlight)) {
      if (!layout.spotlight) return;
      // First showing, nothing moves; but with only windows Spotlight minimized (the big one ended since), it shows one,
      // and one raised since the page opened (its address puts it full window) becomes the big one.
      if (inFront === null && away.length > 0) setLayout(inSpotlight);
      else if (wasSize === null && wasFront !== null && wasFront !== inFront) {
        setLayout((l) => inSpotlight(handedOver(l, orderedKeys, wasFront, onShowKeys.split("\n"))));
      }
      return;
    }
    const resized = wasSize.w !== desk.w || wasSize.h !== desk.h;
    const [before, now] = [wasKeys, onShowKeys].map((ks) => ks.split("\n").filter(Boolean)) as [string[], string[]];
    const changed =
      before.some((k) => !now.includes(k) && !away.includes(k)) || now.some((k) => !before.includes(k) && !wasAway.includes(k));
    if (!changed && !(layout.spotlight && wasFront !== inFront)) {
      if (!resized) return;
      // A banner or problem line coming or going changes the desk's height, which mustn't undo an arrangement made by
      // hand. The browser window resized, or the side panel, does.
      const browserResized = performance.now() - browserResizedAt.current < RESIZE_MS;
      const panelResized = Math.abs(wasSize.w - desk.w) > SCROLLBAR;
      if (!browserResized && !panelResized && placedByHand(layout, onShow)) return;
    }
    setLayout((l) =>
      l.spotlight
        ? inSpotlight(handedOver(l, orderedKeys, wasFront, before))
        : arranged(l, orderedKeys, desk, tile, resized),
    );
    // desk.w, desk.h and onShowKeys stand for the desk's size and the windows on show.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [narrow, desk.w, desk.h, onShowKeys, inFront]);

  // withKeyboard raises a window with the keyboard, on a wide screen only.
  const withKeyboard = (key: string) => {
    if (!narrow) onRaise(key, true);
  };

  // Maximize and Restore, by their button or a double click on the title.
  const toggleMax = (key: string) => {
    const wasMax = layout.wins[key]?.max;
    update(key, (x) => ({ ...x, max: !x.max, used: Date.now() }));
    // Restored under Auto tile, it goes back in among the others, which may have been tiled without it.
    if (wasMax && layout.autoTile && !placedByHand(layout, onShow, true)) {
      setLayout((l) => arranged(l, orderedKeys, desk, tile, true));
    }
    // In Spotlight it takes its place there, whatever was put by hand; the others stay where they are.
    if (wasMax && layout.spotlight) {
      setLayout((l) => {
        const place = inSpotlight(l).wins[key];
        return place ? { ...l, wins: { ...l.wins, [key]: place } } : l;
      });
    }
    withKeyboard(key);
  };

  // A plain click on a small window in Spotlight makes it big, with the keyboard. The rest of a double click
  // (its press within DOUBLE_MS, whenever it's let go) lands on the window that took its place, and mustn't swap them back
  // or maximize that one: on the title it maximizes the window clicked, as on any.
  const swapped = useRef<Clicked & { key: string; when: number; again: boolean }>(null);
  const swapTo = (key: string, at: Clicked) => {
    swapped.current = { ...at, key, when: performance.now(), again: false };
    onRaise(key, true);
  };
  const dropDouble = (e: ReactMouseEvent) => {
    if (!swapped.current) return;
    const { key, when, x, y, title, again } = swapped.current;
    if (e.type === "pointerdown" && performance.now() - when > DOUBLE_MS) swapped.current = null; // a new click
    if (!swapped.current || (!again && performance.now() - when > DOUBLE_MS)) return;
    if (Math.abs(e.clientX - x) > DOUBLE_PX || Math.abs(e.clientY - y) > DOUBLE_PX) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.type === "pointerdown") swapped.current.again = true;
    if (e.type !== "dblclick") return;
    swapped.current = null;
    if (title) toggleMax(key);
  };

  // A taskbar button: in full window, another's takes the full window to it (the one left is minimized), and its own
  // leaves full window, minimized; on the desktop, the window in front minimizes and any other comes forward, shown,
  // with the keyboard.
  const activate = (key: string) => {
    // Only a window that isn't open is opened; a listed one with no place yet (a narrow screen's) is raised below.
    if (closed.some((c) => c.key === key)) {
      onOpen?.(key);
      return;
    }
    if (full) {
      if (key === full) {
        update(key, minimized);
        onExitFull();
      } else {
        setLayout((l) => switchedFull(l, full, key));
        onFull(key);
        onRaise(key, true);
      }
      return;
    }
    if (key === front) update(key, minimized);
    else {
      // Coming back from the taskbar, wholly on the desktop, which may have shrunk while it was away.
      if (layout.wins[key]?.min && desk.w > 0) update(key, (x) => (x.min ? { ...x, ...inView(x, desk) } : x));
      onRaise(key, true);
    }
  };
  const buttons: TaskItem[] = [
    ...items.map((i) => ({
      key: i.key,
      name: nameOf(i),
      worker: i.worker ?? i.taskWorker,
      min: !!layout.wins[i.key]?.min,
      front: i.key === front,
      open: true,
      attention: i.attention,
      flash: i.flash,
    })),
    ...closed.map((c) => ({ key: c.key, name: c.label, worker: c.worker, min: false, front: false, open: false })),
  ];
  const tasks = byName(buttons, (b) => b.name);

  const empty = items.length === 0 && <p className="desk-empty">No job is running.</p>;

  // A narrow screen's list: a row opens its window full window (one not open, opened first).
  const listed = narrow && !full;
  const pick = (key: string, open: boolean) => {
    if (waiting?.some((w) => w.key === key)) {
      onShowWaiting?.(key);
      return;
    }
    if (!open) onOpen?.(key);
    onFull(key);
  };
  const none: Rect = { x: 0, y: 0, w: 0, h: 0 };

  return (
    // Hidden on a narrow screen while another tab shows and no window is full screen: it has nothing to show then, and
    // would draw as an empty box under the Repos view. Hidden, not removed, so its windows stay mounted.
    <section aria-label="Desktop" className="desktop" data-narrow={narrow || undefined} hidden={listed && !list}>
      {!narrow && (onShow.length > 0 || layout.spotlight) && (
        <div className="desk-tools" role="toolbar" aria-label="Arrange">
          <button type="button" onClick={tileAll} aria-label="Tile the windows" title="Tile: side by side">
            Tile
          </button>
          <button type="button" onClick={cascadeAll} aria-label="Cascade the windows" title="Cascade: stacked, each title showing">
            Cascade
          </button>
          <label className="auto-tile" title="Auto tile: tile again as windows open, close, minimize and come back">
            <input type="checkbox" checked={!!layout.autoTile} onChange={(e) => setAutoTile(e.target.checked)} />
            Auto tile
          </label>
          <label className="auto-tile" title="Spotlight: the window in front big, the others in a column beside it">
            <input type="checkbox" checked={!!layout.spotlight} onChange={(e) => setSpotlight(e.target.checked)} />
            Spotlight
          </label>
        </div>
      )}
      {listed && list && <WindowList items={items} closed={closed} waiting={waiting} finished={finished} onPick={pick} onRepos={onRepos} />}
      {/* The same element on any screen, so the window full window in it stays mounted across the breakpoint. */}
      <div
        ref={deskRef}
        className="desk"
        hidden={listed}
        onPointerDownCapture={dropDouble}
        onMouseDownCapture={dropDouble}
        onClickCapture={dropDouble}
        onDoubleClickCapture={dropDouble}
      >
        <div
          className="snap-ghost"
          aria-hidden
          style={
            snap
              ? { left: snap.rect.x, top: snap.rect.y, width: snap.rect.w, height: snap.rect.h, opacity: snap.on ? 1 : 0 }
              : { opacity: 0 }
          }
        />
        {!narrow && empty}
        {rendered.map((it) => {
          const w = layout.wins[it.key];
          return (
            <WindowFrame
              key={it.key}
              label={it.label}
              worker={it.worker ?? it.taskWorker}
              workerUnnamed={!it.worker}
              heading={it.heading}
              rect={w ? shown(w) : none}
              normal={w ? (w.restore ?? { x: w.x, y: w.y, w: w.w, h: w.h }) : none}
              snapped={!!w?.max || !!w?.restore}
              z={stacking.indexOf(it) + 1}
              max={!!w?.max}
              full={full === it.key}
              front={it.key === front}
              attention={it.attention}
              reason={it.why && it.note ? `${it.why} ${it.note}` : it.why}
              flash={it.flash}
              desk={desk}
              others={onShow.filter((o) => o !== it).map((o) => shown(layout.wins[o.key]!))}
              onBack={narrow ? (onBack ?? onExitFull) : undefined}
              backName={backName}
              onRaise={(withKeyboard) => onRaise(it.key, withKeyboard)}
              onPlainClick={!narrow && !full && layout.spotlight && it.key !== front ? (at) => swapTo(it.key, at) : undefined}
              onGeometry={(g, s) => {
                update(it.key, (x) => {
                  if (x.min) return x; // minimized while it was dragged
                  const base = { ...x, used: Date.now(), moved: true };
                  // Maximized isn't a place of its own: restored under Auto tile, it's tiled in with the others.
                  if (s === "max") return { ...base, ...g, moved: x.moved, max: true, restore: undefined, side: undefined };
                  if (s) return { ...base, ...snapRect(s, desk), max: false, restore: { x: g.x, y: g.y, w: g.w, h: g.h }, side: s };
                  return { ...base, ...g, max: false, restore: undefined, side: undefined };
                });
                // Maximized by a drag to the top, a small window in Spotlight comes to the front, as by its button;
                // not one minimized while it was dragged.
                if (s === "max" && lastKeys.current?.split("\n").includes(it.key)) onRaise(it.key, false);
              }}
              onSnapPreview={(s) => setSnap((was) => (s ? { rect: snapRect(s, desk), on: true } : was && { ...was, on: false }))}
              // Maximize, Restore, Full window and Exit full window end with the window's terminal holding the
              // keyboard, not the button pressed; a narrow screen's never takes it, so no on-screen keyboard pops up.
              onToggleMax={() => toggleMax(it.key)}
              onMinimize={() => update(it.key, minimized)}
              onClose={it.closable && onClose ? () => onClose(it.key) : undefined}
              closeButton={it.closeButton}
              onFull={() => {
                onFull(it.key);
                withKeyboard(it.key);
              }}
              onExitFull={() => {
                onExitFull();
                withKeyboard(it.key);
              }}
            >
              {it.content}
            </WindowFrame>
          );
        })}
      </div>
      {!narrow && <Taskbar items={tasks} onActivate={activate} />}
    </section>
  );
}
