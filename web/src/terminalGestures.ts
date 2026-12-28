// Reading a live terminal on a phone. The browser terminal is attached to tmux, which redraws its whole screen,
// so the history is tmux's: a vertical swipe asks the server to scroll it (a scroll frame, internal/term). In a
// full-screen app with mouse tracking on, such as Claude, the server sends the app wheel events instead. A
// two-finger pinch changes the terminal's font size, kept on this device for every terminal. A terminal is drawn smaller
// than the size kept where its least columns wouldn't fit its box (LiveTerminal.tsx fitBox).

// FONT_MIN and FONT_MAX bound the font size a pinch can set; FONT_DEFAULT is the size before any pinch.
export const FONT_MIN = 8;
export const FONT_MAX = 20;
export const FONT_DEFAULT = 12;
const FONT_KEY = "code-factory.terminal-font.v1";

// A finger that moves less than this (px) is a tap, which still focuses the terminal, not a swipe.
export const TAP_SLOP = 8;

const clampFont = (n: number) => Math.min(FONT_MAX, Math.max(FONT_MIN, Math.round(n)));

// loadFontSize is the font size kept on this device, or FONT_DEFAULT.
export function loadFontSize(): number {
  try {
    const n = Number(window.localStorage.getItem(FONT_KEY));
    return n > 0 ? clampFont(n) : FONT_DEFAULT;
  } catch {
    return FONT_DEFAULT;
  }
}

// saveFontSize keeps a pinch's font size on this device.
export function saveFontSize(n: number) {
  try {
    window.localStorage.setItem(FONT_KEY, String(n));
  } catch {
    /* not kept: this terminal still has it */
  }
}

export type Gestures = {
  // scroll asks to scroll tmux's history by lines: above 0 back (the finger moved down), below 0 forward.
  scroll: (lines: number) => void;
  // fontSize is the font size the terminal is drawn at now. setFontSize sets and keeps it (and refits, which sends the
  // new size), or the largest that fits the terminal's box if that is smaller.
  fontSize: () => number;
  setFontSize: (n: number) => void;
  // lineHeight is one row's height in px.
  lineHeight: () => number;
};

// attachGestures listens for swipes and pinches on el, the terminal's box, until the returned function is called.
export function attachGestures(el: HTMLElement, g: Gestures): () => void {
  let swipe: { y: number; moved: boolean; rest: number } | null = null;
  let pinch: { dist: number; size: number } | null = null;
  let swiped = false;
  const dist = (t: TouchList) => Math.hypot(t[0]!.clientX - t[1]!.clientX, t[0]!.clientY - t[1]!.clientY);

  const start = (e: TouchEvent) => {
    if (e.touches.length >= 2) {
      swipe = null;
      pinch = { dist: dist(e.touches) || 1, size: g.fontSize() };
      swiped = true;
    } else if (e.touches.length === 1 && !pinch) {
      swipe = { y: e.touches[0]!.clientY, moved: false, rest: 0 };
      swiped = false;
    }
  };
  const move = (e: TouchEvent) => {
    if (pinch && e.touches.length >= 2) {
      e.preventDefault();
      const size = clampFont((pinch.size * dist(e.touches)) / pinch.dist);
      if (size !== g.fontSize()) {
        g.setFontSize(size);
        // Past the largest that fits, the pinch counts from here, so pinching back in shrinks the text at once.
        if (g.fontSize() < size) pinch = { dist: dist(e.touches) || 1, size: g.fontSize() };
      }
      return;
    }
    if (!swipe || e.touches.length !== 1) return;
    const y = e.touches[0]!.clientY;
    const dy = y - swipe.y + swipe.rest;
    if (!swipe.moved && Math.abs(dy) < TAP_SLOP) return;
    swipe.moved = swiped = true;
    e.preventDefault();
    const line = g.lineHeight();
    const lines = Math.trunc(dy / line);
    swipe.y = y;
    swipe.rest = dy - lines * line;
    if (lines !== 0) g.scroll(lines);
  };
  const end = (e: TouchEvent) => {
    if (e.touches.length === 0) {
      // A swipe's or pinch's end is kept from the terminal: its click would take the keyboard.
      if (swiped && e.cancelable) e.preventDefault();
      swipe = null;
      pinch = null;
    }
  };
  const opts = { capture: true, passive: false } as const;
  el.addEventListener("touchstart", start, opts);
  el.addEventListener("touchmove", move, opts);
  el.addEventListener("touchend", end, opts);
  el.addEventListener("touchcancel", end, opts);
  return () => {
    el.removeEventListener("touchstart", start, opts);
    el.removeEventListener("touchmove", move, opts);
    el.removeEventListener("touchend", end, opts);
    el.removeEventListener("touchcancel", end, opts);
  };
}
