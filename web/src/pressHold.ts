import { useEffect, useRef, useState } from "react";

// How long after a release the value stays: a tap's click can come some time after it (a tablet waits to see whether
// it's a double tap), and a double-click's second press must land where the first did (macOS and Windows allow 500 ms).
const AFTER_RELEASE_MS = 500;

// How long a terminal's selection keeps the value: time to copy it, but one left there mustn't keep it for good.
const SELECTION_MS = 30_000;

// What a terminal says when a selection of its own is made (true) or gone (false): see terminalSelection.
const SELECTION = "terminal-selection";

// terminalSelection says a terminal's own (xterm's) selection was made or is gone. xterm drops it when the terminal's
// size changes, so what would resize terminals waits for it (useHeldWhilePressed).
export const terminalSelection = (made: boolean) => window.dispatchEvent(new CustomEvent(SELECTION, { detail: made }));

// useHeldWhilePressed is value, kept as it was from the moment a pointer goes down anywhere on the page until it's
// released (its click, or double-click, included) or cancelled: for what moves the page as it changes, which mustn't
// move under a press, a drag or a text selection. A press that selected text in a terminal keeps it until that
// selection is gone, the next press (but not a right-click, to copy it) or SELECTION_MS, so there is time to copy it.
export function useHeldWhilePressed<T>(value: T): T {
  const held = useRef(false);
  const shown = useRef(value);
  const [, again] = useState(0);
  useEffect(() => {
    let timer: number | undefined;
    let isDown = false;
    let selected = false; // the latest press selected text in a terminal
    // Listened for on the window, capturing: before a window's own handler raises it, and whoever stops the event.
    const down = (e: PointerEvent) => {
      if (selected && (e.button === 2 || e.ctrlKey)) return;
      window.clearTimeout(timer);
      isDown = true;
      selected = false;
      held.current = true;
    };
    const letGo = (after: number) => {
      window.clearTimeout(timer);
      if (!held.current) return;
      timer = window.setTimeout(() => {
        // Pressed all the while (a long selecting drag): its release lets go.
        if (isDown) return;
        selected = false;
        held.current = false;
        again((n) => n + 1);
      }, after);
    };
    const up = () => {
      isDown = false;
      letGo(selected ? SELECTION_MS : AFTER_RELEASE_MS);
    };
    const cancel = () => {
      isDown = false;
      if (!selected) letGo(0);
    };
    // A release can go missing (a context menu, another app): the pointer then moves with no button down.
    const move = (e: PointerEvent) => {
      if (isDown && e.pointerType === "mouse" && e.buttons === 0) cancel();
    };
    // xterm says so on the mouse's release, which comes after the pointer's.
    const selection = (e: Event) => {
      const was = selected;
      selected = held.current && (e as CustomEvent<boolean>).detail;
      if (selected) letGo(SELECTION_MS);
      else if (was && !isDown) letGo(0);
    };
    const on = { capture: true };
    window.addEventListener("pointerdown", down, on);
    window.addEventListener("pointerup", up, on);
    window.addEventListener("pointercancel", cancel, on);
    window.addEventListener("pointermove", move, on);
    window.addEventListener("blur", cancel);
    window.addEventListener(SELECTION, selection);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("pointerdown", down, on);
      window.removeEventListener("pointerup", up, on);
      window.removeEventListener("pointercancel", cancel, on);
      window.removeEventListener("pointermove", move, on);
      window.removeEventListener("blur", cancel);
      window.removeEventListener(SELECTION, selection);
    };
  }, []);
  if (!held.current) shown.current = value;
  return shown.current;
}
