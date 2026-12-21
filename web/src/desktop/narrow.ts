import { useSyncExternalStore } from "react";

// The desktop takes a screen wider than this (console.css's laptop width). Narrower, a phone or a tablet in portrait,
// the console is a list of windows, each opened full screen, beside a Repos tab.
export const NARROW = "(max-width: 900px)";

// isNarrow says whether the screen is narrow now. Without media queries it's wide.
export function isNarrow(): boolean {
  return window.matchMedia?.(NARROW).matches ?? false;
}

// useNarrow says whether the screen is narrow, following it as it changes: a tablet rotated, a browser resized.
export function useNarrow(): boolean {
  return useSyncExternalStore((changed) => {
    const mq = window.matchMedia?.(NARROW);
    mq?.addEventListener("change", changed);
    return () => mq?.removeEventListener("change", changed);
  }, isNarrow);
}
