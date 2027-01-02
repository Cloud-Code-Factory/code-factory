import { createContext, type MouseEvent as ReactMouseEvent, type RefObject, useContext, useEffect, useId, useLayoutEffect, useRef, useState } from "react";

// HeaderCovered says a full window covers the header, which stays in the page out of reach (App.tsx): whatever a chip in
// it had open closes.
export const HeaderCovered = createContext(false);

// useChipPopover is a button that opens a popover (the header's Machines chip, finish estimate, Remote and Needs you, and
// where Auto runs on a repo's card): a click or tap on the button opens and closes it, Escape closes it and returns focus
// to the button, and a click or tap outside wrap closes it, as does a window covering the header (HeaderCovered). close
// closes it from inside. button is the button's props; the popover, rendered inside wrap while open, takes popoverId as
// its id.
export function useChipPopover() {
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  // Closed as it renders, not after, so it is never drawn open again when the header is back.
  const covered = useContext(HeaderCovered);
  if (covered && open) setOpen(false);
  const popoverId = `${useId()}-popover`;

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      button.current?.focus();
    };
    // pointerdown as well as mousedown: iOS Safari sends no mousedown for a tap on plain content, so a phone's tap
    // outside the popover would not close it.
    const onDown = (e: Event) => {
      if (wrap.current && !wrap.current.contains(e.target as Node))
        setOpen(false);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("mousedown", onDown);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("mousedown", onDown);
    };
  }, [open]);

  return {
    open,
    wrap,
    popoverId,
    close: () => setOpen(false),
    button: {
      ref: button,
      type: "button" as const,
      "aria-expanded": open,
      "aria-controls": popoverId,
      onClick: () => setOpen((o) => !o),
    },
  };
}

// How long a double-click's second click can come after its first: macOS and Windows allow 500 ms.
export const DOUBLE_CLICK_MS = 500;

// How far from the first click (px) the second can be: a finger's or pen's second tap lands further off than a mouse's click.
const MOUSE_REACH = 8;
const TOUCH_REACH = 40;

// The last press on the page and the one before it. Not every browser gives a click's pointerType, but the press it came
// from always has one; and a browser may count as a double tap's second one further off than TOUCH_REACH.
type Spot = { clientX: number; clientY: number };
type Press = Spot & { touch: boolean };
const touches = (pointerType: string | undefined) => !!pointerType && pointerType !== "mouse"; // a finger or a pen
let press: Press | null = null;
let pressBefore: Press | null = null;
window.addEventListener(
  "pointerdown",
  (e) => {
    pressBefore = press;
    press = { touch: touches(e.pointerType), clientX: e.clientX, clientY: e.clientY };
  },
  true,
);

// byTouch is whether a click came from a finger or a pen.
function byTouch(e: ReactMouseEvent): boolean {
  const type = (e.nativeEvent as Partial<PointerEvent>).pointerType;
  return type ? touches(type) : !!press?.touch;
}

const apart = (a: Spot, b: Spot) => Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);

// isSecond is whether the browser counts a click as a double-click's second, and it is within reach of the first.
const isSecond = (e: ReactMouseEvent) => e.detail > 1 && !(byTouch(e) && pressBefore && apart(e, pressBefore) > TOUCH_REACH);

// swallowSecondClick has a double-click's or double tap's second click, on what e's click just closed, do nothing: it
// would land on whatever was under that. It goes by time and distance, as a browser may count a second tap as a first. A
// click elsewhere in that time works, as does one from the keyboard.
export function swallowSecondClick(e: ReactMouseEvent) {
  if (e.detail === 0) return; // the keyboard's
  const first = { clientX: e.clientX, clientY: e.clientY };
  const reach = byTouch(e) ? TOUCH_REACH : MOUSE_REACH;
  const kinds = ["pointerdown", "mousedown", "pointerup", "mouseup", "click", "dblclick"] as const;
  const swallow = (next: MouseEvent) => {
    if (next.type === "click" && next.detail === 0) return; // the keyboard's
    if (apart(next, first) > reach) return;
    next.preventDefault();
    next.stopPropagation();
  };
  for (const kind of kinds) window.addEventListener(kind, swallow, true);
  window.setTimeout(() => {
    for (const kind of kinds) window.removeEventListener(kind, swallow, true);
  }, DOUBLE_CLICK_MS);
}

// useSettledClicks is the onClickCapture of a list whose rows have buttons, such as Merge and End job, and come and go. A
// click just after the rows moved does nothing, nor does a double-click's second: another row's button may have come under
// the pointer. The keyboard's clicks (detail 0) go to what has focus. rows is a string that changes as the rows move.
// With list, the list's element, the rows have also moved when one is elsewhere on the screen than it was, or
// taller or shorter, whatever did it: a line more in a row, or a banner over the whole page. Scrolling and resizing don't count.
export function useSettledClicks(rows: string, list?: RefObject<HTMLElement | null>) {
  const last = useRef(rows);
  const lastPlaces = useRef<string | null>(null);
  const movedAt = useRef(-Infinity);
  // moved notes whether the rows are elsewhere than last time. None is anywhere while the list is hidden.
  const moved = () => {
    const at = places(list?.current);
    const was = lastPlaces.current;
    lastPlaces.current = at;
    return at !== null && was !== null && at !== was;
  };
  useLayoutEffect(() => {
    const elsewhere = moved();
    if (last.current === rows && !elsewhere) return;
    last.current = rows;
    movedAt.current = performance.now();
  });
  useEffect(() => {
    if (!list) return;
    const again = () => {
      lastPlaces.current = places(list.current);
    };
    window.addEventListener("scroll", again, true);
    window.addEventListener("resize", again);
    return () => {
      window.removeEventListener("scroll", again, true);
      window.removeEventListener("resize", again);
    };
  }, [list]);
  return (e: ReactMouseEvent) => {
    if (moved()) movedAt.current = performance.now(); // by something that didn't draw the list again
    const unsettled = performance.now() - movedAt.current < DOUBLE_CLICK_MS;
    if (e.detail === 0 || (!unsettled && !isSecond(e))) return;
    e.preventDefault();
    e.stopPropagation();
  };
}

// places is where each of a list's rows starts and ends on the screen, or null with no list, or while it is hidden. Only
// the rows that can take a tap (.win-item) count, not Overview's Accounts and Machines lines: those move below the rows.
// Where a row ends says that the last one grew or shrank, moving its own buttons, as no row below it moves.
const places = (list: HTMLElement | null | undefined): string | null => {
  if (!list || list.closest("[hidden]")) return null;
  return Array.from(list.querySelectorAll("li.win-item"), (li) => {
    const { top, bottom } = li.getBoundingClientRect();
    return `${Math.round(top)}-${Math.round(bottom)}`;
  }).join();
};

// useKeptOnScreen moves a chip's popover, which opens under its chip, left when it would run past the screen's right
// edge, while on. Placed again on every render, as new content changes its width and the header's other items move the
// chip, and when the window is resized.
export function useKeptOnScreen(popover: RefObject<HTMLElement | null>, on: boolean) {
  useLayoutEffect(() => {
    if (!on) return;
    const place = () => {
      const el = popover.current;
      if (!el) return;
      el.style.left = "";
      const margin = 8;
      const past = el.getBoundingClientRect().right + margin - document.documentElement.clientWidth;
      if (past > 0) el.style.left = `${-past}px`;
    };
    place();
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  });
}
