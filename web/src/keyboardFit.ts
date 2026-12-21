import { type RefObject, useEffect } from "react";

// useKeyboardFit keeps an element that fills a phone's screen (a modal, a window full screen) within the visual
// viewport: iOS Safari lays the on-screen keyboard over the page rather than shrinking it, so 100dvh runs on under the
// keyboard. While on, it sets --vv-height and --vv-top on the element, which the phone layout (console.css) sizes it
// by, and scrolls a focused field (not a terminal's own input) back into view as the keyboard opens. A terminal inside refits its rows to the new
// height by itself (Terminal.tsx). Where there is no visualViewport the CSS falls back to the dynamic viewport.
export function useKeyboardFit(ref: RefObject<HTMLElement | null>, on: boolean): void {
  useEffect(() => {
    const el = ref.current;
    const vv = window.visualViewport;
    if (!on || !el || !vv) return;
    const fit = () => {
      el.style.setProperty("--vv-height", `${vv.height}px`);
      el.style.setProperty("--vv-top", `${vv.offsetTop}px`);
      const focused = document.activeElement;
      if (focused instanceof HTMLElement && focused !== el && el.contains(focused) && focused.matches("input, select, textarea:not(.xterm-helper-textarea)")) {
        focused.scrollIntoView?.({ block: "nearest" });
      }
    };
    fit();
    vv.addEventListener("resize", fit);
    vv.addEventListener("scroll", fit);
    return () => {
      vv.removeEventListener("resize", fit);
      vv.removeEventListener("scroll", fit);
      el.style.removeProperty("--vv-height");
      el.style.removeProperty("--vv-top");
    };
  }, [ref, on]);
}
