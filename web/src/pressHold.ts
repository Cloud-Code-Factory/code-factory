import { useEffect, useRef, useState } from "react";

// A tap's click can come some time after its release (a tablet waits to see whether it's a double tap).
const TAP_CLICK_MS = 350;

// useHeldWhilePressed is value, kept as it was from the moment a pointer goes down anywhere on the page until it's
// released (its click included) or cancelled: for what moves the page as it changes, which mustn't move under a press,
// a drag or a text selection.
export function useHeldWhilePressed<T>(value: T): T {
  const pressed = useRef(false);
  const shown = useRef(value);
  const [, again] = useState(0);
  useEffect(() => {
    let timer: number | undefined;
    // Listened for on the window, capturing: before a window's own handler raises it, and whoever stops the event.
    const down = () => {
      window.clearTimeout(timer);
      pressed.current = true;
    };
    const letGo = (after: number) => {
      if (!pressed.current) return;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        pressed.current = false;
        again((n) => n + 1);
      }, after);
    };
    const up = (e: PointerEvent) => letGo(e.pointerType === "touch" ? TAP_CLICK_MS : 0);
    const cancel = () => letGo(0);
    // A release can go missing (a context menu, another app): the pointer then moves with no button down.
    const move = (e: PointerEvent) => {
      if (pressed.current && e.pointerType === "mouse" && e.buttons === 0) letGo(0);
    };
    const on = { capture: true };
    window.addEventListener("pointerdown", down, on);
    window.addEventListener("pointerup", up, on);
    window.addEventListener("pointercancel", cancel, on);
    window.addEventListener("pointermove", move, on);
    window.addEventListener("blur", cancel);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("pointerdown", down, on);
      window.removeEventListener("pointerup", up, on);
      window.removeEventListener("pointercancel", cancel, on);
      window.removeEventListener("pointermove", move, on);
      window.removeEventListener("blur", cancel);
    };
  }, []);
  if (!pressed.current) shown.current = value;
  return shown.current;
}
