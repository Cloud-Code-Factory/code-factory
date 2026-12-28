import { act } from "@testing-library/react";
import { vi } from "vitest";
import { sizeTheDesk } from "./fakeTerminal";

// fakeResizeObserver stands in for the browser's (jsdom has none): deskResized tells every observer its element
// changed size, as a browser does when the desk grows or shrinks.
export function fakeResizeObserver() {
  const observers = new Set<() => void>();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      private cb: () => void;
      constructor(cb: () => void) {
        this.cb = () => cb();
      }
      observe() {
        observers.add(this.cb);
      }
      unobserve() {
        observers.delete(this.cb);
      }
      disconnect() {
        observers.delete(this.cb);
      }
    },
  );
  // also, when given, happens in the same render as the resize.
  return (width: number, height: number, also?: () => void) => {
    sizeTheDesk(width, height);
    act(() => {
      also?.();
      observers.forEach((f) => f());
    });
  };
}
