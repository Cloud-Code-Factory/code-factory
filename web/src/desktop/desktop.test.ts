// Unit tests for the desktop's window geometry and the layout kept in this browser, written from a spec.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  cascade,
  GAP,
  GRAB,
  inView,
  magnet,
  maximized,
  MIN_H,
  MIN_W,
  overlap,
  place,
  reachable,
  type Rect,
  snapAt,
  snapRect,
  spotlight,
  tile,
  TITLE_H,
} from "./geometry";
import {
  emptyLayout,
  type Layout,
  loadLayout,
  raised,
  saveLayout,
  switchedFull,
  usedNow,
  type Win,
  withWindow,
} from "./layout";

const desk = { w: 1440, h: 820 };
const unmeasured = [
  { w: 0, h: 800 },
  { w: 1200, h: 0 },
  { w: -1, h: -1 },
];

describe("constants", () => {
  it("has the contract values", () => {
    expect([MIN_W, MIN_H, TITLE_H, GAP, GRAB]).toEqual([460, 270, 36, 12, 96]);
  });
});

describe("reachable", () => {
  it("returns the rect itself on a desk not measured yet", () => {
    const r = { x: -5000, y: -5000, w: 1, h: 1 };
    for (const d of unmeasured) expect(reachable(r, d)).toBe(r);
  });

  it("caps the size at the desk and raises it to the least size", () => {
    expect(reachable({ x: 0, y: -50, w: 3000, h: 200 }, desk)).toEqual({ x: 0, y: 0, w: 1440, h: 270 });
  });

  it("keeps GRAB pixels on the desk and the title bar visible", () => {
    const r = reachable({ x: 1300, y: 900, w: 700, h: 500 }, { w: 1000, h: 600 });
    expect(r).toEqual({ x: 904, y: 564, w: 700, h: 500 });
    expect(reachable({ x: -2000, y: 10, w: 700, h: 500 }, { w: 1000, h: 600 }).x).toBe(GRAB - 700);
  });

  it("lets the least size give way to a desk smaller than it", () => {
    expect(reachable({ x: 0, y: 0, w: 100, h: 100 }, { w: 300, h: 200 })).toEqual({ x: 0, y: 0, w: 300, h: 200 });
  });

  it("leaves a window that's already reachable alone", () => {
    expect(reachable({ x: 40, y: 50, w: 500, h: 300 }, desk)).toEqual({ x: 40, y: 50, w: 500, h: 300 });
  });
});

describe("inView", () => {
  const small = { w: 1000, h: 600 };
  it("returns the same object on a desk not measured yet", () => {
    const r = { x: 9999, y: 9999, w: 5, h: 5 };
    expect(inView(r, { w: 0, h: 0 })).toBe(r);
  });
  it("brings a window wholly onto the desk", () => {
    expect(inView({ x: 1300, y: 900, w: 700, h: 500 }, small)).toEqual({ x: 300, y: 100, w: 700, h: 500 });
    expect(inView({ x: -400, y: 50, w: 3000, h: 300 }, small)).toEqual({ x: 0, y: 50, w: 1000, h: 300 });
  });
  it("leaves a window inside as it is", () => {
    expect(inView({ x: 10, y: 20, w: 500, h: 300 }, small)).toEqual({ x: 10, y: 20, w: 500, h: 300 });
  });
});

describe("maximized", () => {
  it("fills the desk", () => {
    expect(maximized({ w: 1200, h: 800 })).toEqual({ x: 0, y: 0, w: 1200, h: 800 });
  });
});

const inside = (r: Rect, d: { w: number; h: number }) => r.x >= 0 && r.y >= 0 && r.x + r.w <= d.w && r.y + r.h <= d.h;

describe("tile", () => {
  it("gives nothing for no windows or a desk not measured", () => {
    expect(tile(0, desk)).toEqual([]);
    expect(tile(-2, desk)).toEqual([]);
    for (const d of unmeasured) expect(tile(3, d)).toEqual([]);
  });

  it("fills the desk with one window", () => {
    expect(tile(1, { w: 1200, h: 800 })).toEqual([{ x: 12, y: 12, w: 1176, h: 776 }]);
  });

  it("stacks two on a tall-ish desk and sets them side by side on a wide one", () => {
    expect(tile(2, { w: 1200, h: 800 })).toEqual([
      { x: 12, y: 12, w: 1176, h: 382 },
      { x: 12, y: 406, w: 1176, h: 382 },
    ]);
    expect(tile(2, { w: 1200, h: 600 })).toEqual([
      { x: 12, y: 12, w: 582, h: 576 },
      { x: 606, y: 12, w: 582, h: 576 },
    ]);
  });

  it("gives the last row's windows its whole width", () => {
    // 3 on 1440×820: 2 columns, 2 rows; the third alone spans the bottom row.
    const t = tile(3, desk);
    expect(t).toHaveLength(3);
    expect(t[0]).toEqual({ x: 12, y: 12, w: 702, h: 392 });
    expect(t[1]).toEqual({ x: 726, y: 12, w: 702, h: 392 });
    expect(t[2]).toEqual({ x: 12, y: 416, w: 1416, h: 392 });
  });

  it("keeps a few windows apart, inside, and at least the least size", () => {
    for (let n = 1; n <= 6; n++) {
      const t = tile(n, desk);
      expect(t).toHaveLength(n);
      for (const r of t) {
        expect(inside(r, desk)).toBe(true);
        expect(r.w).toBeGreaterThanOrEqual(MIN_W);
        expect(r.h).toBeGreaterThanOrEqual(MIN_H);
      }
      t.forEach((a, i) => t.slice(i + 1).forEach((b) => expect(overlap(a, b)).toBe(0)));
    }
  });

  it("overlaps many windows evenly, still inside and at least MIN_W wide", () => {
    const t = tile(14, desk);
    expect(t).toHaveLength(14);
    for (const r of t) {
      expect(inside(r, desk)).toBe(true);
      expect(r.w).toBeGreaterThanOrEqual(MIN_W);
    }
  });
});

describe("cascade", () => {
  it("gives nothing for no windows or a desk not measured", () => {
    expect(cascade(0, desk)).toEqual([]);
    expect(cascade(2, { w: 0, h: 0 })).toEqual([]);
  });
  it("steps each window down and right", () => {
    expect(cascade(2, { w: 1200, h: 800 })).toEqual([
      { x: 12, y: 12, w: 720, h: 520 },
      { x: 44, y: 44, w: 720, h: 520 },
    ]);
  });
  it("starts a new column when the windows reach the bottom", () => {
    // 1200×800: h 520, per column floor((800-520-12)/32)+1 = 9.
    const c = cascade(10, { w: 1200, h: 800 });
    expect(c[8]).toEqual({ x: 12 + 8 * 32, y: 12 + 8 * 32, w: 720, h: 520 });
    expect(c[9]).toEqual({ x: 12 + 4 * 32, y: 12, w: 720, h: 520 });
  });
  it("caps the size and honours another step", () => {
    const c = cascade(2, { w: 3000, h: 2000 }, 10);
    expect(c[0]).toEqual({ x: 12, y: 12, w: 960, h: 640 });
    expect(c[1]).toEqual({ x: 22, y: 22, w: 960, h: 640 });
  });
});

describe("spotlight", () => {
  const whole = { x: 12, y: 12, w: 1416, h: 796 };
  it("gives nothing for no windows or a desk not measured", () => {
    expect(spotlight(0, desk)).toBeNull();
    for (const d of unmeasured) expect(spotlight(2, d)).toBeNull();
  });
  it("fills the desk with one window", () => {
    expect(spotlight(1, desk)).toEqual({ big: whole, column: [] });
  });
  it("gives the big window two thirds of the width and the whole height, the others a column on its right", () => {
    expect(spotlight(3, desk)).toEqual({
      big: { x: 12, y: 12, w: 936, h: 796 },
      column: [
        { x: 960, y: 12, w: 468, h: 392 },
        { x: 960, y: 416, w: 468, h: 392 },
      ],
    });
  });
  it("never makes the column narrower than the least width: the big window gives way", () => {
    expect(spotlight(2, { w: 1200, h: 800 })).toEqual({
      big: { x: 12, y: 12, w: 704, h: 776 },
      column: [{ x: 728, y: 12, w: 460, h: 776 }],
    });
  });
  it("has no column on a desk where the big window couldn't be as wide as it", () => {
    expect(spotlight(2, { w: 956, h: 800 })!.column).toHaveLength(1);
    expect(spotlight(3, { w: 955, h: 800 })).toEqual({ big: { x: 12, y: 12, w: 931, h: 776 }, column: [] });
  });
  it("keeps a few windows apart, inside, and at least the least size", () => {
    for (const d of [desk, { w: 956, h: 860 }, { w: 1201, h: 859 }, { w: 2560, h: 1300 }]) {
      for (const n of [2, 3, 8]) {
        const { big, column } = spotlight(n, d)!;
        const all = [big, ...column];
        if (n < 8) expect(all).toHaveLength(n);
        all.forEach((r, i) => {
          expect(inside(r, d)).toBe(true);
          expect(r.w).toBeGreaterThanOrEqual(MIN_W);
          expect(r.h).toBeGreaterThanOrEqual(MIN_H);
          for (const o of all.slice(i + 1)) expect(overlap(r, o)).toBe(0);
        });
      }
    }
  });
  it("gives the column only as many places as fit at the least height", () => {
    // Three take 3 times 270 and four gaps of 12.
    expect(spotlight(7, { w: 1440, h: 858 })!.column.map((r) => [r.y, r.h])).toEqual([[12, 270], [294, 270], [576, 270]]);
    expect(spotlight(7, { w: 1440, h: 857 })!.column).toHaveLength(2);
    expect(spotlight(7, { w: 1440, h: 294 })!.column).toHaveLength(1);
    expect(spotlight(3, { w: 1440, h: 293 })).toEqual({ big: { x: 12, y: 12, w: 1416, h: 269 }, column: [] });
  });
});

describe("place", () => {
  const d = { w: 1200, h: 800 };
  it("puts the first window in the top-left corner", () => {
    expect(place([], d)).toEqual({ x: 12, y: 12, w: 600, h: 460 });
  });
  it("finds a free spot beside an open window", () => {
    // The first grid x clear of it on the top row: 12 + 24·13.
    expect(place([{ x: 12, y: 12, w: 300, h: 200 }], d)).toEqual({ x: 324, y: 12, w: 600, h: 460 });
  });
  it("takes the first spot that covers least when every one covers something", () => {
    // 600×460 can't clear a 600×460 window at the top-left; the far corner covers 24×144 of it.
    expect(place([{ x: 12, y: 12, w: 600, h: 460 }], d)).toEqual({ x: 588, y: 328, w: 600, h: 460 });
  });
  it("goes where it covers least when nothing is free", () => {
    expect(place([{ x: 12, y: 12, w: 1176, h: 776 }], d)).toEqual({ x: 12, y: 12, w: 600, h: 460 });
  });
  it("uses GAP on a desk not measured", () => {
    const p = place([], { w: 0, h: 0 });
    expect([p.x, p.y]).toEqual([GAP, GAP]);
  });
});

describe("overlap", () => {
  it("is the intersection's area", () => {
    expect(overlap({ x: 0, y: 0, w: 10, h: 10 }, { x: 5, y: 5, w: 10, h: 10 })).toBe(25);
  });
  it("is 0 when apart or only touching", () => {
    expect(overlap({ x: 0, y: 0, w: 10, h: 10 }, { x: 10, y: 0, w: 10, h: 10 })).toBe(0);
    expect(overlap({ x: 0, y: 0, w: 10, h: 10 }, { x: 50, y: 50, w: 10, h: 10 })).toBe(0);
  });
});

describe("snapAt", () => {
  it("finds the side or top under the pointer", () => {
    expect(snapAt(5, 400, desk)).toBe("left");
    expect(snapAt(1436, 400, desk)).toBe("right");
    expect(snapAt(700, 3, desk)).toBe("max");
    expect(snapAt(700, 400, desk)).toBeNull();
  });
  it("checks the top first, and honours the edge", () => {
    expect(snapAt(2, 2, desk)).toBe("max");
    expect(snapAt(30, 400, desk, 40)).toBe("left");
  });
  it("snaps nowhere on a desk not measured", () => {
    expect(snapAt(0, 0, { w: 0, h: 0 })).toBeNull();
  });
});

describe("snapRect", () => {
  it("gives the halves and the whole desk", () => {
    const d = { w: 1200, h: 800 };
    expect(snapRect("left", d)).toEqual({ x: 0, y: 0, w: 600, h: 800 });
    expect(snapRect("right", d)).toEqual({ x: 600, y: 0, w: 600, h: 800 });
    expect(snapRect("max", d)).toEqual({ x: 0, y: 0, w: 1200, h: 800 });
    expect(snapRect("left", { w: 1000, h: 600 })).toEqual({ x: 0, y: 0, w: 500, h: 600 });
    expect(snapRect("right", { w: 1001, h: 600 })).toEqual({ x: 501, y: 0, w: 500, h: 600 });
  });
});

describe("magnet", () => {
  const other = { x: 100, y: 100, w: 500, h: 400 };
  it("pulls flush against a neighbour beside it", () => {
    expect(magnet({ x: 606, y: 140, w: 500, h: 300 }, [other], desk)).toEqual({ x: 600, y: 140 });
  });
  it("pulls to the desk's edges", () => {
    expect(magnet({ x: 7, y: 5, w: 500, h: 300 }, [], desk)).toEqual({ x: 0, y: 0 });
    expect(magnet({ x: 935, y: 515, w: 500, h: 300 }, [], desk)).toEqual({ x: 940, y: 520 });
  });
  it("leaves a window far from any edge alone", () => {
    expect(magnet({ x: 300, y: 300, w: 500, h: 300 }, [other], desk)).toEqual({ x: 300, y: 300 });
  });
  it("lines edges up even without overlapping", () => {
    // Below the other window: left edges line up, and top flush under it.
    expect(magnet({ x: 104, y: 505, w: 300, h: 200 }, [other], desk)).toEqual({ x: 100, y: 500 });
  });
  it("only pulls flush sideways when the windows share rows", () => {
    // Far below: flush against other's right (600) isn't offered; the right edges line up (600 - 300 = 300) aren't near.
    expect(magnet({ x: 604, y: 700, w: 300, h: 100 }, [other], desk).x).toBe(604);
  });
  it("pulls at most dist pixels", () => {
    expect(magnet({ x: 10, y: 300, w: 500, h: 300 }, [], desk).x).toBe(0);
    expect(magnet({ x: 11, y: 300, w: 500, h: 300 }, [], desk).x).toBe(11);
    expect(magnet({ x: 20, y: 300, w: 500, h: 300 }, [], desk, 20).x).toBe(0);
  });
});

// The layout kept in this browser.

const KEY = "code-factory.desktop.v1";
const win = (z: number, more: Partial<Win> = {}): Win => ({ x: 40, y: 50, w: 500, h: 300, z, used: 1, ...more });
const stored = (v: unknown) => localStorage.setItem(KEY, typeof v === "string" ? v : JSON.stringify(v));

describe("emptyLayout", () => {
  it("has no windows and nothing opened, and no other keys", () => {
    expect(emptyLayout()).toStrictEqual({ wins: {}, opened: [] });
  });
});

describe("loadLayout and saveLayout", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
  });

  it("starts empty with nothing stored, bad JSON or storage that throws", () => {
    expect(loadLayout()).toStrictEqual(emptyLayout());
    stored("{not json");
    expect(loadLayout()).toStrictEqual(emptyLayout());
    stored("null");
    expect(loadLayout()).toStrictEqual(emptyLayout());
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied");
    });
    expect(loadLayout()).toStrictEqual(emptyLayout());
  });

  it("reads the stored format", () => {
    stored({ wins: { j1: { x: 40, y: 50, w: 500, h: 300, z: 1, used: 1 } }, opened: [], autoTile: true });
    expect(loadLayout()).toStrictEqual({
      wins: { j1: { x: 40, y: 50, w: 500, h: 300, z: 1, used: 1 } },
      opened: [],
      autoTile: true,
    });
  });

  it("drops a window whose numbers or restore aren't right", () => {
    stored({
      wins: {
        ok: win(1),
        noUsed: { x: 1, y: 1, w: 500, h: 300, z: 1 },
        badUsed: win(1, { used: "x" as unknown as number }),
        nanX: { ...win(1), x: null },
        badRestore: win(1, { restore: { x: 1, y: 1, w: "a", h: 3 } as unknown as Rect, side: "left" }),
        nullRestore: { ...win(1), restore: null },
      },
      opened: [],
    });
    expect(Object.keys(loadLayout().wins)).toEqual(["ok"]);
  });

  it("keeps a window's other fields and checks its side against its restore", () => {
    const restore = { x: 1, y: 2, w: 600, h: 400 };
    stored({
      wins: {
        snapped: win(1, { side: "left", restore, min: true }),
        oddSide: win(2, { side: "top" as "left", restore }),
        sideOnly: win(3, { side: "right" }),
        restoreOnly: win(4, { restore, max: true }),
      },
      opened: [],
    });
    const w = loadLayout().wins;
    expect(w.snapped).toStrictEqual(win(1, { side: "left", restore, min: true }));
    expect(w.oddSide).toStrictEqual(win(2));
    expect(w.sideOnly).toStrictEqual(win(3));
    expect(w.restoreOnly).toStrictEqual(win(4, { max: true }));
  });

  it("checks opened, recent and autoTile", () => {
    stored({ opened: ["a", 3, "b"], recent: ["x", null, "y"], autoTile: "yes" });
    expect(loadLayout()).toStrictEqual({ wins: {}, opened: ["a", "b"], recent: ["x", "y"] });
    stored({ wins: {}, opened: "a", recent: "x", autoTile: false });
    expect(loadLayout()).toStrictEqual({ wins: {}, opened: [] });
  });

  it("reads Spotlight and its column's order, off in an arrangement kept before it, and never on with Auto tile", () => {
    stored({ wins: {}, opened: [], spotlight: true, column: ["b", 3, "a"] });
    expect(loadLayout()).toStrictEqual({ wins: {}, opened: [], spotlight: true, column: ["b", "a"] });
    stored({ wins: {}, opened: [], spotlight: "yes", column: "a" });
    expect(loadLayout()).toStrictEqual({ wins: {}, opened: [] });
    stored({ wins: {}, opened: [], spotlight: true, autoTile: true });
    expect(loadLayout()).toStrictEqual({ wins: {}, opened: [], spotlight: true });
  });

  it("gives back Spotlight and its column's order as saved", () => {
    const l: Layout = { wins: { a: win(1), b: win(2) }, opened: [], spotlight: true, column: ["a"] };
    saveLayout(l);
    expect(loadLayout()).toEqual(l);
  });

  it("keeps which windows Spotlight minimized; with Spotlight off, those are shown", () => {
    const wins = { a: win(1), b: win(2, { min: true, bySpotlight: true }), c: win(3, { min: true }) };
    const l: Layout = { wins, opened: [], spotlight: true };
    saveLayout(l);
    expect(loadLayout()).toEqual(l);
    saveLayout({ wins, opened: [] });
    expect(loadLayout().wins).toEqual({ a: win(1), b: win(2, { min: false }), c: win(3, { min: true }) });
    stored({ wins: { a: { ...win(1), bySpotlight: true }, b: { ...win(2), min: true, bySpotlight: 1 } }, opened: [], spotlight: true });
    expect(loadLayout().wins).toStrictEqual({ a: win(1), b: win(2, { min: true }) });
  });

  it("gives back what it saved", () => {
    const l: Layout = {
      wins: { a: win(1, { min: true }), b: win(2, { side: "right", restore: { x: 1, y: 2, w: 3, h: 4 }, used: 5 }) },
      opened: ["t1"],
      recent: ["b", "a"],
      autoTile: true,
    };
    saveLayout(l);
    expect(loadLayout()).toEqual(l);
  });

  it("keeps the 60 most recently used windows and 60 recent keys", () => {
    const wins: Record<string, Win> = {};
    for (let i = 0; i < 70; i++) wins[`w${i}`] = win(i, { used: 1000 + i });
    const recent = Array.from({ length: 70 }, (_, i) => `r${i}`);
    saveLayout({ wins, opened: [], recent });
    const back = loadLayout();
    expect(Object.keys(back.wins).sort()).toEqual(Array.from({ length: 60 }, (_, i) => `w${i + 10}`).sort());
    expect(back.recent).toEqual(recent.slice(0, 60));
  });

  it("ignores storage that throws on saving", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("full");
    });
    expect(() => saveLayout(emptyLayout())).not.toThrow();
  });
});

describe("raised", () => {
  afterEach(() => vi.useRealTimers());

  it("brings a window to the front and shows it", () => {
    vi.useFakeTimers();
    vi.setSystemTime(5000);
    const l: Layout = { wins: { a: win(1), b: win(2, { min: true }) }, opened: [] };
    const r = raised(l, "b");
    expect(r.wins.b).toEqual({ ...win(3), min: false, used: 5000 });
    expect(r.wins.a).toBe(l.wins.a);
    expect(raised(r, "b")).toBe(r);
  });

  it("returns the layout itself for no window or one already in front", () => {
    const l: Layout = { wins: { a: win(1), b: win(2) }, opened: [] };
    expect(raised(l, "nope")).toBe(l);
    expect(raised(l, "b")).toBe(l);
  });

  it("raises a window sharing the top z, or one below zero", () => {
    const tied: Layout = { wins: { a: win(2), b: win(2) }, opened: [] };
    expect(raised(tied, "a").wins.a?.z).toBe(3);
    const low: Layout = { wins: { a: win(-3) }, opened: [] };
    expect(raised(low, "a").wins.a?.z).toBe(1);
  });
});

describe("switchedFull", () => {
  it("minimizes the window left and raises the next", () => {
    const l: Layout = { wins: { a: win(2), b: win(1) }, opened: [] };
    const s = switchedFull(l, "a", "b");
    expect(s.wins.a).toMatchObject({ min: true, z: 2 });
    expect(s.wins.b).toMatchObject({ z: 3, min: false });
  });
  it("leaves the others when from has no window", () => {
    const l: Layout = { wins: { b: win(1) }, opened: [] };
    expect(switchedFull(l, "gone", "b")).toBe(l);
  });
  it("still minimizes from when to has no window", () => {
    const l: Layout = { wins: { a: win(1) }, opened: [] };
    expect(switchedFull(l, "a", "gone").wins.a?.min).toBe(true);
  });
  it("doesn't minimize a window switched to itself", () => {
    const l: Layout = { wins: { a: win(1) }, opened: [] };
    expect(switchedFull(l, "a", "a")).toBe(l);
  });
});

describe("usedNow", () => {
  it("puts a key first, starting from the stacking order", () => {
    const l = usedNow(emptyLayout(), "b", ["a", "b", "c"]);
    expect(l.recent).toEqual(["b", "a", "c"]);
    expect(usedNow(l, "b", ["a", "b", "c"])).toBe(l);
    expect(usedNow(l, "c", []).recent).toEqual(["c", "b", "a"]);
  });
  it("sets recent when the key is already first by stacking", () => {
    const l = emptyLayout();
    const u = usedNow(l, "a", ["a", "b"]);
    expect(u).not.toBe(l);
    expect(u.recent).toEqual(["a", "b"]);
  });
  it("keeps at most 60", () => {
    const byZ = Array.from({ length: 70 }, (_, i) => `k${i}`);
    const u = usedNow(emptyLayout(), "new", byZ);
    expect(u.recent).toHaveLength(60);
    expect(u.recent?.[0]).toBe("new");
  });
});

describe("withWindow", () => {
  it("opens a window only for a key not listed and not opened", () => {
    const l: Layout = { wins: {}, opened: ["t1"] };
    expect(withWindow(l, "job", true)).toBe(l);
    expect(withWindow(l, "t1", false)).toBe(l);
    const w = withWindow(l, "t2", false);
    expect(w.opened).toEqual(["t1", "t2"]);
    expect(l.opened).toEqual(["t1"]);
  });
});
