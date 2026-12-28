// The desktop's window geometry: sizes, tiling, cascading, placing a new window, snapping and edge magnets.
// Every rectangle is in the desktop's own pixels, origin at its top-left. A desk with no width or height hasn't
// been measured yet. Written from a spec.

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Size {
  w: number;
  h: number;
}

export type Snap = "left" | "right" | "max" | null;

/** Smallest window width: about 60 columns of the 12px terminal plus its scrollbar; three fit across 1440px. */
export const MIN_W = 460;
/** Smallest window height: about 15 rows under the title bar. */
export const MIN_H = 270;
/** Title bar height. */
export const TITLE_H = 36;
/** Margin between tiled windows and from the desk's edges. */
export const GAP = 12;
/** How much of a window's width stays on the desk, so its title bar can still be dragged. */
export const GRAB = 96;

const measured = (desk: Size) => desk.w > 0 && desk.h > 0;

/** v raised to lo, then lowered to hi; lo wins when hi < lo. */
function clamp(v: number, lo: number, hi: number): number {
  if (hi < lo) return lo;
  return Math.min(Math.max(v, lo), hi);
}

function fitSize(r: Rect, desk: Size): Size {
  return {
    w: clamp(r.w, Math.min(MIN_W, desk.w), desk.w),
    h: clamp(r.h, Math.min(MIN_H, desk.h), desk.h),
  };
}

/** A window the user can still get hold of: GRAB pixels of it across, and its title bar, on the desk. */
export function reachable(r: Rect, desk: Size): Rect {
  if (!measured(desk)) return r;
  const { w, h } = fitSize(r, desk);
  return {
    x: clamp(r.x, GRAB - w, desk.w - GRAB),
    y: clamp(r.y, 0, desk.h - TITLE_H),
    w,
    h,
  };
}

/** Wholly on the desk, for a window coming back from the taskbar after the desk may have shrunk. */
export function inView(r: Rect, desk: Size): Rect {
  if (!measured(desk)) return r;
  const { w, h } = fitSize(r, desk);
  return { x: clamp(r.x, 0, desk.w - w), y: clamp(r.y, 0, desk.h - h), w, h };
}

export function maximized(desk: Size): Rect {
  return { x: 0, y: 0, w: desk.w, h: desk.h };
}

/** k cells along a length, each at least `least` when there's room: their starts and their common size. */
function spread(k: number, length: number, least: number): { starts: number[]; size: number } {
  const room = Math.max(0, length - 2 * GAP);
  const s = Math.min(room, Math.max(least, (length - GAP * (k + 1)) / k));
  const step = k > 1 ? Math.min(s + GAP, (room - s) / (k - 1)) : 0;
  const starts: number[] = [];
  for (let i = 0; i < k; i++) starts.push(Math.round(GAP + i * step));
  return { starts, size: Math.floor(s) };
}

function tileScore(n: number, cols: number, desk: Size): number {
  const rows = Math.ceil(n / cols);
  const cw = (desk.w - GAP * (cols + 1)) / cols;
  const ch = (desk.h - GAP * (rows + 1)) / rows;
  const tooSmall = cw < MIN_W || ch < MIN_H ? 100 : 0;
  return tooSmall + Math.abs(Math.log(cw / ch / 1.6)) + 0.05 * (rows * cols - n);
}

/** Every window side by side, filling the desk, in reading order. */
export function tile(n: number, desk: Size): Rect[] {
  if (n <= 0 || !measured(desk)) return [];
  let cols = 1;
  let best = Number.NaN;
  for (let c = 1; c <= n; c++) {
    const score = tileScore(n, c, desk);
    if (Number.isNaN(score)) continue;
    if (Number.isNaN(best) || score < best) {
      best = score;
      cols = c;
    }
  }
  const rows = Math.ceil(n / cols);
  const down = spread(rows, desk.h, MIN_H);
  const out: Rect[] = [];
  for (let row = 0; row < rows; row++) {
    const count = row < rows - 1 ? cols : n - cols * (rows - 1);
    const across = spread(count, desk.w, MIN_W);
    for (let i = 0; i < count; i++) {
      out.push({ x: across.starts[i] ?? GAP, y: down.starts[row] ?? GAP, w: across.size, h: down.size });
    }
  }
  return out;
}

/**
 * One big window at the desk's full height and about two thirds of its width, and as many of the other n - 1 as fit, none
 * under MIN_H, in a column on its right that is never narrower than MIN_W: 1 + column.length windows fit. column is
 * empty when there's one window, when the big one couldn't be at least as wide as the column, or when the desk is too low
 * for a window in it: the big one then has the whole desk. null for no windows or a desk not measured.
 */
export function spotlight(n: number, desk: Size): { big: Rect; column: Rect[] } | null {
  const whole = tile(1, desk)[0];
  if (n <= 0 || !whole) return null;
  const room = desk.w - 3 * GAP;
  const w = Math.max(MIN_W, Math.floor(room / 3));
  const rows = Math.min(n - 1, Math.floor((desk.h - GAP) / (MIN_H + GAP)));
  if (rows < 1 || room - w < w) return { big: whole, column: [] };
  const big = { ...whole, w: room - w };
  const down = spread(rows, desk.h, MIN_H);
  return { big, column: down.starts.map((y) => ({ x: big.x + big.w + GAP, y, w, h: down.size })) };
}

/** Windows stacked down and to the right, each title bar showing under the next. */
export function cascade(n: number, desk: Size, step = 32): Rect[] {
  if (n <= 0 || !measured(desk)) return [];
  const w = Math.round(clamp(0.6 * desk.w, Math.min(MIN_W, desk.w), 960));
  const h = Math.round(clamp(0.65 * desk.h, Math.min(MIN_H, desk.h), 640));
  const perColumn = Math.max(1, Math.floor((desk.h - h - GAP) / step) + 1);
  const out: Rect[] = [];
  for (let i = 0; i < n; i++) {
    const k = i % perColumn;
    const c = Math.floor(i / perColumn);
    out.push(reachable({ x: GAP + k * step + c * 4 * step, y: GAP + k * step, w, h }, desk));
  }
  return out;
}

function candidates(last: number): number[] {
  const out = [GAP];
  for (let v = GAP + 24; v < last; v += 24) out.push(v);
  if (last > GAP) out.push(last);
  return out;
}

/** Where a new window goes: the first spot on a coarse grid that covers no open window, else the one covering least. */
export function place(open: Rect[], desk: Size): Rect {
  const w = Math.round(clamp(Math.min(760, 0.5 * desk.w), Math.min(MIN_W, desk.w), desk.w));
  const h = Math.round(clamp(Math.min(460, 0.6 * desk.h), Math.min(MIN_H, desk.h), desk.h));
  if (!measured(desk)) return { x: GAP, y: GAP, w, h };
  let best: Rect | null = null;
  let bestCost = Number.POSITIVE_INFINITY;
  for (const y of candidates(desk.h - GAP - h)) {
    for (const x of candidates(desk.w - GAP - w)) {
      const r = { x, y, w, h };
      let cost = 0;
      for (const o of open) cost += overlap(r, o);
      if (cost === 0) return r;
      if (cost < bestCost) {
        bestCost = cost;
        best = r;
      }
    }
  }
  return reachable(best ?? { x: GAP, y: GAP, w, h }, desk);
}

/** The area two rectangles share; 0 when apart or only touching. */
export function overlap(a: Rect, b: Rect): number {
  const w = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x);
  const h = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
  return w > 0 && h > 0 ? w * h : 0;
}

/** Where a window dragged with the pointer at (px, py) would snap. */
export function snapAt(px: number, py: number, desk: Size, edge = 14): Snap {
  if (!measured(desk)) return null;
  if (py <= edge) return "max";
  if (px <= edge) return "left";
  if (px >= desk.w - edge) return "right";
  return null;
}

export function snapRect(s: Exclude<Snap, null>, desk: Size): Rect {
  if (s === "max") return maximized(desk);
  const half = Math.round(desk.w / 2);
  return s === "left" ? { x: 0, y: 0, w: half, h: desk.h } : { x: half, y: 0, w: desk.w - half, h: desk.h };
}

const spansMeet = (a: number, aLen: number, b: number, bLen: number) => a < b + bLen && b < a + aLen;

function nearest(v: number, options: number[], dist: number): number {
  let out = v;
  let best = dist + 1;
  for (const o of options) {
    const d = Math.abs(o - v);
    if (d < best) {
      best = d;
      out = o;
    }
  }
  return out;
}

/** While dragging, a window's edges pull to the desk's edges and other windows' edges nearby. */
export function magnet(r: Rect, others: Rect[], desk: Size, dist = 10): { x: number; y: number } {
  const xs = [0, desk.w - r.w];
  const ys = [0, desk.h - r.h];
  for (const o of others) {
    if (spansMeet(r.y, r.h, o.y, o.h)) xs.push(o.x + o.w, o.x - r.w);
    xs.push(o.x, o.x + o.w - r.w);
    if (spansMeet(r.x, r.w, o.x, o.w)) ys.push(o.y + o.h, o.y - r.h);
    ys.push(o.y, o.y + o.h - r.h);
  }
  return { x: nearest(r.x, xs, dist), y: nearest(r.y, ys, dist) };
}
