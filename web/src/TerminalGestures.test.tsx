import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { JobTerminal } from "./Terminal";
import { type FakeTerm, fit, frames, sockets, terms } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";

// Reading a live terminal on a phone: a swipe scrolls tmux's history, Back to live leaves it, a pinch changes the
// font size. xterm.js is the shared stand-in (test/fakeTerminal.ts), whose fit addon here sizes it from its font, as
// the real one does.
const fitByFont = (t: FakeTerm) => {
  const fontSize = t.options.fontSize ?? 12;
  return { cols: Math.floor(1200 / fontSize), rows: Math.floor(360 / fontSize) };
};

const screenEl = () => document.querySelector(".terminal-screen") as HTMLElement;
const touch = (x: number, y: number) => ({ clientX: x, clientY: y });

describe("a live terminal on a touch screen", () => {
  beforeEach(() => {
    fit.propose = fitByFont;
    window.localStorage.clear();
  });

  it("scrolls tmux's history with a swipe: down to go back, up to come forward", () => {
    render(<JobTerminal jobId="j1" name="widgets-spec-3" />);
    const el = screenEl();
    // The font is 12px, so a line is about 14px: a 100px swipe down is 7 lines back, sent as the finger moves.
    fireEvent.touchStart(el, { touches: [touch(50, 100)] });
    fireEvent.touchMove(el, { touches: [touch(50, 150)] });
    fireEvent.touchMove(el, { touches: [touch(50, 200)] });
    fireEvent.touchEnd(el, { touches: [] });
    const back = frames(sockets[0]!.socket).filter((f) => f.type === "scroll");
    expect(back.length).toBeGreaterThan(1);
    expect(back.every((f) => (f.lines as number) > 0)).toBe(true);
    expect(back.reduce((n, f) => n + (f.lines as number), 0)).toBe(7);

    sockets[0]!.socket.sent.length = 0;
    fireEvent.touchStart(el, { touches: [touch(50, 200)] });
    fireEvent.touchMove(el, { touches: [touch(50, 130)] });
    fireEvent.touchEnd(el, { touches: [] });
    const forward = frames(sockets[0]!.socket).filter((f) => f.type === "scroll");
    expect(forward.reduce((n, f) => n + (f.lines as number), 0)).toBe(-5);
  });

  it("doesn't scroll for a tap, which still focuses the terminal", () => {
    render(<JobTerminal jobId="j1" name="widgets-spec-3" />);
    const el = screenEl();
    fireEvent.touchStart(el, { touches: [touch(50, 100)] });
    fireEvent.touchMove(el, { touches: [touch(51, 103)] });
    const end = fireEvent.touchEnd(el, { touches: [] });
    expect(end).toBe(true); // not prevented: the tap's click reaches the terminal, which takes the keyboard
    expect(frames(sockets[0]!.socket).filter((f) => f.type === "scroll")).toEqual([]);

    // A swipe's end is prevented, so it doesn't open the keyboard.
    fireEvent.touchStart(el, { touches: [touch(50, 100)] });
    fireEvent.touchMove(el, { touches: [touch(50, 160)] });
    expect(fireEvent.touchEnd(el, { touches: [] })).toBe(false);
  });

  it("shows Back to live while in copy mode, which leaves it", () => {
    render(<JobTerminal jobId="j1" name="widgets-spec-3" />);
    const s = sockets[0]!.socket;
    expect(screen.queryByRole("button", { name: "Back to live" })).not.toBeInTheDocument();
    act(() => s.onmessage?.({ data: JSON.stringify({ type: "mode", in_mode: true }) }));
    fireEvent.click(screen.getByRole("button", { name: "Back to live" }));
    expect(frames(s)).toContainEqual({ type: "leave" });
    act(() => s.onmessage?.({ data: JSON.stringify({ type: "mode", in_mode: false }) }));
    expect(screen.queryByRole("button", { name: "Back to live" })).not.toBeInTheDocument();
  });

  it("leaves copy mode before what the compose box sends", () => {
    screenWidth(390, "coarse");
    try {
      render(<JobTerminal jobId="j1" name="widgets-spec-3" />);
      const s = sockets[0]!.socket;
      act(() => s.onmessage?.({ data: JSON.stringify({ type: "mode", in_mode: true }) }));
      fireEvent.change(screen.getByRole("textbox", { name: "Type to the terminal" }), { target: { value: "yes" } });
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
      const leave = s.sent.findIndex((d) => d === JSON.stringify({ type: "leave" }));
      const text = s.sent.findIndex((d) => typeof d !== "string");
      expect(leave).toBeGreaterThanOrEqual(0);
      expect(text).toBeGreaterThan(leave);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("changes the font size with a pinch, refits, sends the new size and remembers it", () => {
    const { unmount } = render(<JobTerminal jobId="j1" name="widgets-spec-3" />);
    const el = screenEl();
    const t = terms[0]!;
    expect(t.options.fontSize).toBe(12);
    const before = fit.fits;
    fireEvent.touchStart(el, { touches: [touch(100, 100), touch(200, 100)] });
    fireEvent.touchMove(el, { touches: [touch(75, 100), touch(225, 100)] }); // fingers 1.5 times as far apart
    fireEvent.touchEnd(el, { touches: [] });
    expect(t.options.fontSize).toBe(18);
    expect(fit.fits).toBeGreaterThan(before);
    expect(frames(sockets[0]!.socket)).toContainEqual({ type: "resize", cols: 66, rows: 20, background: true });
    expect(frames(sockets[0]!.socket).filter((f) => f.type === "scroll")).toEqual([]); // a pinch doesn't scroll
    unmount();

    // Every terminal on this device starts at the size kept.
    render(<JobTerminal jobId="j2" name="widgets-spec-4" />);
    expect(terms[1]!.options.fontSize).toBe(18);

    // Within bounds: a wide pinch stops at 20px, a narrow one at 8px.
    const el2 = screenEl();
    fireEvent.touchStart(el2, { touches: [touch(100, 100), touch(110, 100)] });
    fireEvent.touchMove(el2, { touches: [touch(0, 100), touch(400, 100)] });
    fireEvent.touchEnd(el2, { touches: [] });
    expect(terms[1]!.options.fontSize).toBe(20);
    fireEvent.touchStart(el2, { touches: [touch(0, 100), touch(400, 100)] });
    fireEvent.touchMove(el2, { touches: [touch(199, 100), touch(201, 100)] });
    fireEvent.touchEnd(el2, { touches: [] });
    expect(terms[1]!.options.fontSize).toBe(8);
  });
});
