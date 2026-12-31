import { useLayoutEffect } from "react";
import type { Display } from "../generated/server";

export type Theme = NonNullable<Display["theme"]>;

const KEY = "code-factory.display-theme";

// useTheme shows the page light or dark as the Mac's answers say (palette.css has data-theme's colours), or as its device
// is. An answer without a theme keeps the last one. That is stored too, so the page has it before the first answer.
export function useTheme(answered: Theme | undefined) {
  useLayoutEffect(() => show(stored()), []);
  useLayoutEffect(() => {
    if (!answered) return;
    show(answered);
    try {
      window.localStorage.setItem(KEY, answered);
    } catch {
      // Storage is off: the page has it until it is loaded again.
    }
  }, [answered]);
}

function show(theme: Theme | null) {
  if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
  else if (theme) delete document.documentElement.dataset.theme;
}

function stored(): Theme | null {
  try {
    return window.localStorage.getItem(KEY) as Theme | null;
  } catch {
    return null;
  }
}
