import { type PointerEvent as ReactPointerEvent, type ReactNode, useLayoutEffect, useRef } from "react";
import { useKeyboardFit } from "../keyboardFit";
import { CloseIcon, WINDOW_CLOSE } from "../RowIcons";
import { GRAB, magnet, MIN_H, MIN_W, type Rect, type Size, type Snap, snapAt, TITLE_H } from "./geometry";

// A window's frame on the desktop: its title bar and controls, moved by the title bar, resized by its edges, snapped
// by dragging it to a side or the top, maximized, or taken full window (over everything, keeping what's inside: its
// terminal stays connected). Written fresh after the console's WindowFrame (SOURCE.md), cut down: no stacked cards,
// spaces or animations library.
//
// On a phone (onBack given) a window is only ever full screen: its bar starts with a back chevron to the Windows
// list, then its heading (name, status, actions), and while the on-screen keyboard is up it fits the space above it.
//
// Moving and resizing don't go through React: the pointer's moves change the element's style straight away, and the
// window's new place goes to the desktop (onGeometry) when the pointer lets go. A move is a transform only.

type Edge = "n" | "s" | "e" | "w" | "ne" | "nw" | "se" | "sw";
const EDGES: Edge[] = ["n", "s", "e", "w", "ne", "nw", "se", "sw"];
const CONTROLS = "button, a, input, select, textarea";
// isBarEvent is whether an event is the title bar's own: not a control's, and not one from a dialog its content opened, whose
// events React passes up through the dialog's portal.
const isBarEvent = (e: { target: EventTarget; currentTarget: HTMLElement }) =>
  e.currentTarget.contains(e.target as Node) && !(e.target as HTMLElement).closest(CONTROLS);

// The pointer's moves come to the element pressed, not to a terminal they cross. A pointer the browser doesn't count
// as down can't be captured: the drag goes on without.
const capture = (e: ReactPointerEvent<HTMLElement>) => {
  try {
    e.currentTarget.setPointerCapture(e.pointerId);
  } catch {
    /* not captured */
  }
};

// follow calls move on each pointer move until it lets go, then end.
function follow(move: (e: PointerEvent) => void, end: () => void) {
  const up = () => {
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", up);
    window.removeEventListener("pointercancel", up);
    end();
  };
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", up);
  window.addEventListener("pointercancel", up);
}

export function WindowFrame(p: {
  label: string;
  heading: ReactNode; // the title bar's own content: name, badge, buttons
  rect: Rect; // where it shows on the desktop
  normal: Rect; // its own size, taken back when dragged off a side or out of maximized
  snapped: boolean;
  z: number;
  max: boolean;
  full: boolean;
  front: boolean; // in front of the others
  attention?: boolean; // waiting on you: a badge
  reason?: string; // why, and what to know before answering: in the title bar at full window, which covers the header's Needs you
  flash?: boolean; // just started waiting on you
  desk: Size;
  others: Rect[]; // the other windows showing, whose edges a moved window lines up with
  children: ReactNode;
  onRaise: (withKeyboard: boolean) => void;
  onGeometry: (r: Rect, snap: Snap) => void;
  onSnapPreview: (s: Snap) => void;
  onToggleMax: () => void;
  onMinimize: () => void;
  onClose?: () => void; // closes the view only: an unowned tmux window comes off the desktop by its X
  closeButton?: ReactNode; // the X of a window it ends, a terminal's, with its own tooltip and busy state: in the same place
  onFull: () => void;
  onExitFull: () => void;
  onBack?: () => void; // a phone's back chevron, in place of Exit full window
  backName?: string; // its name, which says where it goes
}) {
  const ref = useRef<HTMLElement>(null);
  const onDesk = !p.full;
  const phone = p.full && !!p.onBack;
  const backName = p.backName ?? "Back to the windows";
  useKeyboardFit(ref, phone);

  // Its place on the desktop, set on every render except while the pointer is moving it.
  useLayoutEffect(() => {
    const node = ref.current;
    if (!node || node.dataset.drag) return;
    const s = node.style;
    if (onDesk) {
      s.left = `${p.rect.x}px`;
      s.top = `${p.rect.y}px`;
      s.width = `${p.rect.w}px`;
      s.height = `${p.rect.h}px`;
      s.zIndex = String(p.z);
    } else {
      s.left = s.top = s.width = s.height = s.zIndex = "";
    }
  });

  const startMove = (e: ReactPointerEvent<HTMLElement>) => {
    if (!onDesk || e.button !== 0 || !isBarEvent(e)) return;
    const node = ref.current;
    const deskEl = node?.parentElement;
    if (!node || !deskEl) return;
    e.preventDefault(); // no text selection while dragging
    capture(e);
    const box = deskEl.getBoundingClientRect();
    const sx = e.clientX;
    const sy = e.clientY;
    let base = p.rect;
    let at = { x: base.x, y: base.y };
    let snap: Snap = null;
    let started = false;
    follow(
      (ev) => {
        const dx = ev.clientX - sx;
        const dy = ev.clientY - sy;
        if (!started) {
          if (Math.abs(dx) < 4 && Math.abs(dy) < 4) return;
          started = true;
          node.dataset.drag = "move";
          // Off a side or out of maximized, it takes its own size back, under the pointer where it was grabbed.
          if (p.snapped) {
            const along = (sx - box.left - base.x) / Math.max(1, base.w);
            base = { x: sx - box.left - along * p.normal.w, y: base.y, w: p.normal.w, h: p.normal.h };
            Object.assign(node.style, { left: `${base.x}px`, top: `${base.y}px`, width: `${base.w}px`, height: `${base.h}px` });
          }
        }
        const m = magnet({ x: base.x + dx, y: base.y + dy, w: base.w, h: base.h }, p.others, p.desk);
        // Kept as far on the desktop as the stored place will be (geometry.ts reachable), so it lands where let go.
        at = {
          x: Math.min(Math.max(GRAB - base.w, m.x), Math.max(GRAB - base.w, p.desk.w - GRAB)),
          y: Math.min(Math.max(0, m.y), p.desk.h - TITLE_H),
        };
        const s = snapAt(ev.clientX - box.left, ev.clientY - box.top, p.desk);
        if (s !== snap) {
          snap = s;
          p.onSnapPreview(s);
        }
        node.style.transform = `translate3d(${at.x - base.x}px, ${at.y - base.y}px, 0)`;
      },
      () => {
        if (!started) return;
        Object.assign(node.style, { left: `${at.x}px`, top: `${at.y}px`, transform: "" });
        delete node.dataset.drag;
        if (snap) p.onSnapPreview(null);
        p.onGeometry({ ...base, x: at.x, y: at.y }, snap);
      },
    );
  };

  const startResize = (e: ReactPointerEvent<HTMLElement>, edge: Edge) => {
    const node = ref.current;
    if (e.button !== 0 || !node) return;
    e.preventDefault();
    e.stopPropagation();
    capture(e);
    const sx = e.clientX;
    const sy = e.clientY;
    const base = p.rect;
    const minW = Math.min(MIN_W, p.desk.w);
    const minH = Math.min(MIN_H, p.desk.h);
    let r = base;
    node.dataset.drag = "resize";
    follow(
      (ev) => {
        const dx = ev.clientX - sx;
        const dy = ev.clientY - sy;
        let { x, y, w, h } = base;
        if (edge.includes("e")) w = Math.min(Math.max(minW, base.w + dx), p.desk.w - base.x);
        if (edge.includes("s")) h = Math.min(Math.max(minH, base.h + dy), p.desk.h - base.y);
        if (edge.includes("w")) {
          x = Math.max(0, Math.min(base.x + dx, base.x + base.w - minW));
          w = base.x + base.w - x;
        }
        if (edge.includes("n")) {
          y = Math.max(0, Math.min(base.y + dy, base.y + base.h - minH));
          h = base.y + base.h - y;
        }
        r = { x, y, w, h };
        Object.assign(node.style, { left: `${x}px`, top: `${y}px`, width: `${w}px`, height: `${h}px` });
      },
      () => {
        delete node.dataset.drag;
        // A press that only trembled resized nothing: the window stays snapped, and isn't one put by hand.
        if (r.x !== base.x || r.y !== base.y || r.w !== base.w || r.h !== base.h) p.onGeometry(r, null);
      },
    );
  };

  return (
    <article
      ref={ref}
      aria-label={p.label}
      className={p.full ? "win win-full" : "win"}
      data-full={p.full || undefined}
      data-phone={phone || undefined}
      data-front={onDesk ? p.front : undefined}
      data-attention={p.attention || undefined}
      data-flash={p.flash || undefined}
      onPointerDownCapture={() => p.onRaise(false)}
    >
      <header
        className="win-title"
        onPointerDown={startMove}
        // A click on the title gives its terminal the keyboard. The press itself can't: it holds off text selection
        // for the drag, which keeps focus where it was.
        onClick={(e) => {
          if (isBarEvent(e)) p.onRaise(true);
        }}
        onDoubleClick={(e) => {
          if (onDesk && isBarEvent(e)) p.onToggleMax();
        }}
      >
        {phone && (
          <button type="button" className="win-back" onClick={p.onBack} aria-label={backName} title={backName}>
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M15 6l-6 6 6 6" />
            </svg>
          </button>
        )}
        <div className="win-heading">
          {p.heading}
          {p.attention && (
            <span className="badge" data-badge title="Needs you" aria-hidden>
              !
            </span>
          )}
          {p.full && !phone && p.reason && (
            <span className="win-why" role="note" aria-label="Why it needs you" title={p.reason}>
              {p.reason}
            </span>
          )}
        </div>
        {onDesk && (
          <button
            type="button"
            className="win-btn"
            onClick={p.onMinimize}
            aria-label={`Minimize ${p.label}`}
            title="Minimize to the taskbar"
          >
            _
          </button>
        )}
        {onDesk && (
          <button
            type="button"
            className="win-btn"
            onClick={p.onToggleMax}
            aria-label={p.max ? `Restore ${p.label}` : `Maximize ${p.label}`}
            title={p.max ? "Restore" : "Maximize (or double-click the title)"}
          >
            {p.max ? "❐" : "□"}
          </button>
        )}
        {phone ? null : p.full ? (
          <button type="button" onClick={p.onExitFull} aria-label="Exit full window, back to the desktop">
            Exit full window
          </button>
        ) : (
          <button type="button" className="win-btn" onClick={p.onFull} aria-label={`${p.label} full window`} title="Full window">
            ⤢
          </button>
        )}
        {p.onClose && (
          <button type="button" className={WINDOW_CLOSE} onClick={p.onClose} aria-label={`Close ${p.label}`} title="Close (the tmux window stays)">
            <CloseIcon />
          </button>
        )}
        {p.closeButton}
      </header>
      <div className="win-body">{p.children}</div>
      {onDesk &&
        !p.max &&
        EDGES.map((edge) => (
          <div key={edge} className="win-rz" data-edge={edge} aria-hidden onPointerDown={(e) => startResize(e, edge)} />
        ))}
    </article>
  );
}
