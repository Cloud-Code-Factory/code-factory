// The home page's demos (src/demo.ts): what plays, when, and what the Pause/Play button does. The page's own HTML is in
// home.test.ts; how the demos look is checked in a browser.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { HOLD_MS, LAST_STEP, startDemo, STEP_MS } from "../src/demo";

let intersect: (visible: boolean, ratio?: number) => void;
let reduced: boolean;
let setReduced: (on: boolean) => void;

beforeEach(() => {
  vi.useFakeTimers();
  reduced = false;
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(callback: (entries: unknown[]) => void) {
        intersect = (isIntersecting, intersectionRatio = isIntersecting ? 1 : 0) => callback([{ isIntersecting, intersectionRatio }]);
      }
      observe() {}
    },
  );
  vi.stubGlobal("matchMedia", () => ({
    get matches() {
      return reduced;
    },
    addEventListener: (_: string, changed: () => void) => {
      setReduced = (on) => {
        reduced = on;
        changed();
      };
    },
  }));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

// A demo as the page is built: showing the last step, the merged one.
function demo(loop: boolean) {
  document.body.innerHTML = `
    <section data-step="5">
      <b data-steps="0 1 2" class="off">#224</b><b data-steps="3 4 5">PR #231</b>
      <button><span data-toggle>Play</span></button>
    </section>`;
  const root = document.querySelector<HTMLElement>("section")!;
  startDemo(root, { loop });
  return {
    root,
    step: () => Number(root.dataset.step),
    label: () => root.querySelector("[data-toggle]")!.textContent,
    click: () => root.querySelector("button")!.click(),
    shown: () => [...root.querySelectorAll("[data-steps]:not(.off)")].map((el) => el.textContent),
  };
}

describe("a demo", () => {
  it("starts at the first step, and plays only once it's on screen", () => {
    const d = demo(true);
    expect(d.step()).toBe(0);
    vi.advanceTimersByTime(STEP_MS * 3);
    expect(d.step()).toBe(0);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS);
    expect(d.step()).toBe(1);
  });

  it("waits until a good part of it is on screen before it starts", () => {
    const d = demo(false);
    intersect(true, 0.05);
    vi.advanceTimersByTime(STEP_MS * 2);
    expect(d.step()).toBe(0);
    intersect(true, 0.3);
    vi.advanceTimersByTime(STEP_MS);
    expect(d.step()).toBe(1);
  });

  it("shows each step's parts and hides the others'", () => {
    const d = demo(true);
    expect(d.shown()).toEqual(["#224"]);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS * 3);
    expect(d.shown()).toEqual(["PR #231"]);
  });

  it("stops off screen, and carries on from there when it's back", () => {
    const d = demo(true);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS * 2);
    intersect(false);
    vi.advanceTimersByTime(STEP_MS * 5);
    expect(d.step()).toBe(2);
    expect(vi.getTimerCount()).toBe(0);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS);
    expect(d.step()).toBe(3);
  });

  it("pauses and plays with its button", () => {
    const d = demo(true);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS);
    expect(d.label()).toBe("Pause");
    d.click();
    expect(d.label()).toBe("Play");
    vi.advanceTimersByTime(STEP_MS * 5);
    expect(d.step()).toBe(1);
    d.click();
    expect(d.label()).toBe("Pause");
    vi.advanceTimersByTime(STEP_MS);
    expect(d.step()).toBe(2);
  });

  it("stays paused when it's scrolled away and back", () => {
    const d = demo(true);
    intersect(true);
    d.click();
    intersect(false);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS * 3);
    expect(d.step()).toBe(0);
  });

  it("loops, holding the last step longer, when it's a looping one", () => {
    const d = demo(true);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS * LAST_STEP);
    expect(d.step()).toBe(LAST_STEP);
    vi.advanceTimersByTime(HOLD_MS - 1);
    expect(d.step()).toBe(LAST_STEP);
    vi.advanceTimersByTime(1);
    expect(d.step()).toBe(0);
    expect(d.label()).toBe("Pause");
  });

  it("otherwise plays once, and Play then runs it again from the start", () => {
    const d = demo(false);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS * LAST_STEP);
    expect(d.step()).toBe(LAST_STEP);
    expect(d.label()).toBe("Play");
    vi.advanceTimersByTime(HOLD_MS * 3);
    intersect(false);
    intersect(true);
    vi.advanceTimersByTime(HOLD_MS * 3);
    expect(d.step()).toBe(LAST_STEP);
    d.click();
    expect(d.step()).toBe(0);
    vi.advanceTimersByTime(STEP_MS);
    expect(d.step()).toBe(1);
  });
});

describe("a demo with reduced motion on", () => {
  it.each([true, false])("shows the merged state and doesn't play by itself (loop: %s), but plays when asked", (loop) => {
    reduced = true;
    const d = demo(loop);
    intersect(true);
    vi.advanceTimersByTime(HOLD_MS * 3);
    expect(d.step()).toBe(LAST_STEP);
    expect(d.shown()).toEqual(["PR #231"]);
    expect(d.label()).toBe("Play");
    d.click();
    vi.advanceTimersByTime(STEP_MS);
    expect(d.step()).toBe(1);
  });

  it("goes to the merged state when it's turned on while the demo plays", () => {
    const d = demo(true);
    intersect(true);
    vi.advanceTimersByTime(STEP_MS);
    setReduced(true);
    vi.advanceTimersByTime(HOLD_MS * 3);
    expect(d.step()).toBe(LAST_STEP);
    expect(d.label()).toBe("Play");
  });
});
