// Home's two demos: the line and the thread. Each is a drawing of one job going through steps 0 to LAST_STEP. The page
// is built showing the last one, merged, and that is what stays without JavaScript or with reduced motion on.
// This moves the drawing between steps; CSS does the rest, from what `show` sets on it.
export const LAST_STEP = 5;
export const STEP_MS = 2300;
export const HOLD_MS = 3600; // how long a looping demo stays on the last step

// How much of a demo must be on screen before it starts by itself.
const START_RATIO = 0.25;

export function startDemo(root: HTMLElement, { loop }: { loop: boolean }): void {
  const button = root.querySelector<HTMLElement>("button")!;
  const label = root.querySelector<HTMLElement>("[data-toggle]")!;
  const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");
  let step = LAST_STEP;
  let playing = !reducedMotion.matches;
  let started = false;
  let onScreen = false;
  let timer: ReturnType<typeof setTimeout> | undefined;

  function show(next: number): void {
    step = next;
    root.dataset.step = String(step);
    root.style.setProperty("--step", String(step));
    // A part of the drawing names the steps it belongs to: data-steps="0 1 2".
    for (const part of root.querySelectorAll<HTMLElement>("[data-steps]")) {
      part.classList.toggle("off", !part.dataset.steps!.split(" ").includes(String(step)));
    }
  }

  // Sets the button's label, and the timer for the next step when the demo is to run.
  function schedule(): void {
    clearTimeout(timer);
    label.textContent = playing ? "Pause" : "Play";
    if (playing && started && onScreen) timer = setTimeout(advance, step === LAST_STEP ? HOLD_MS : STEP_MS);
  }

  function advance(): void {
    show(step === LAST_STEP ? 0 : step + 1);
    if (step === LAST_STEP && !loop) playing = false;
    schedule();
  }

  button.addEventListener("click", () => {
    playing = !playing;
    if (playing) {
      started = true;
      if (step === LAST_STEP) show(0);
    }
    schedule();
  });

  reducedMotion.addEventListener("change", () => {
    if (!reducedMotion.matches) return;
    playing = false;
    show(LAST_STEP);
    schedule();
  });

  new IntersectionObserver(
    (entries) => {
      const { isIntersecting, intersectionRatio } = entries[entries.length - 1];
      onScreen = isIntersecting;
      if (intersectionRatio >= START_RATIO) started = true;
      schedule();
    },
    { threshold: [0, START_RATIO] },
  ).observe(root);

  if (playing) show(0);
  schedule();
}
