import { act } from "@testing-library/react";
import { vi } from "vitest";

// screenWidth makes the page's media queries answer as a screen this wide would, and returns a function that changes
// the width after, as rotating a tablet or resizing the browser does. pointer is what (pointer: coarse) and
// (pointer: fine) answer to: a mouse (fine) unless the test says a touch screen (coarse).
export function screenWidth(width: number, pointer: "fine" | "coarse" = "fine"): (next: number) => void {
  let w = width;
  const listeners = new Set<() => void>();
  const matches = (q: string) => {
    const p = /pointer:\s*(coarse|fine)/.exec(q);
    if (p) return p[1] === pointer;
    const min = /min-width:\s*(\d+)px/.exec(q);
    const max = /max-width:\s*(\d+)px/.exec(q);
    return (!min || w >= Number(min[1])) && (!max || w <= Number(max[1]));
  };
  vi.stubGlobal("matchMedia", (q: string) => ({
    media: q,
    get matches() {
      return matches(q);
    },
    addEventListener: (_: string, f: () => void) => listeners.add(f),
    removeEventListener: (_: string, f: () => void) => listeners.delete(f),
    addListener: (f: () => void) => listeners.add(f),
    removeListener: (f: () => void) => listeners.delete(f),
  }));
  return (next: number) => {
    w = next;
    act(() => listeners.forEach((f) => f()));
  };
}
