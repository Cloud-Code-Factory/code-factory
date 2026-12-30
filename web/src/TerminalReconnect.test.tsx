import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { JobTerminal } from "./Terminal";
import { access, type FakeSocket, frames, sockets, terms } from "./test/fakeTerminal";

// A live terminal whose connection is lost connects again by itself (#76): with a growing wait, only while the page is
// in view, and at once when the page comes back.
describe("a terminal whose connection was lost", () => {
  let visibility: "visible" | "hidden" = "visible";
  const onEnded = vi.fn();

  beforeEach(() => {
    vi.useFakeTimers();
    visibility = "visible";
    onEnded.mockReset();
    vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibility);
  });
  afterEach(() => vi.useRealTimers());

  const open = () => render(<JobTerminal target={{ kind: "job", id: "j1" }} name="widgets-spec-3" onEnded={onEnded} />);
  const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
  const last = () => sockets.at(-1)!.socket;
  const close = (code: number, s: FakeSocket = last()) => act(() => s.onclose?.({ code }));
  const draw = (text: string, s: FakeSocket = last()) => act(() => s.onmessage?.({ data: new TextEncoder().encode(text).buffer }));
  const show = async (state: "visible" | "hidden") => {
    visibility = state;
    act(() => document.dispatchEvent(new Event("visibilitychange")));
    await pass(0);
  };
  const online = async () => {
    act(() => window.dispatchEvent(new Event("online")));
    await pass(0);
  };
  const pings = (s: FakeSocket) => frames(s).filter((m) => m.type === "ping").length;
  const typed = (s: FakeSocket) => s.sent.filter((d) => typeof d !== "string").map((d) => new TextDecoder().decode(d as Uint8Array));
  const LOST = "The connection was lost: connecting again…";

  it("connects again on the same screen, waiting 2 seconds and doubling up to 30, until the screen is back", async () => {
    open();
    draw("first");
    close(1006);
    expect(screen.getByRole("status")).toHaveTextContent(LOST);
    for (const [i, wait] of [2, 4, 8, 16, 30, 30].entries()) {
      await pass(wait * 1000 - 1);
      expect(sockets).toHaveLength(i + 1);
      await pass(1);
      expect(sockets).toHaveLength(i + 2);
      expect(screen.getByRole("status")).toHaveTextContent(LOST);
      if (i < 5) close(1006);
    }
    draw("back again");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(terms).toHaveLength(1);
    expect(terms[0]!.written).toEqual(["first", "back again"]);
    expect(onEnded).not.toHaveBeenCalled();
    close(1006); // the wait starts over
    await pass(2000);
    expect(sockets).toHaveLength(8);
  });

  for (const [name, code] of [["lost connection", 1006], ["worker that can't be reached", 4002]] as const) {
    it(`makes no attempts while the page is hidden, then one at once (${name})`, async () => {
      open();
      close(code);
      await pass(2000);
      close(code); // the wait is 4 seconds now
      await show("hidden");
      await pass(120_000);
      await online();
      expect(sockets).toHaveLength(2);

      visibility = "visible";
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
        window.dispatchEvent(new Event("online"));
        document.dispatchEvent(new Event("visibilitychange"));
      });
      await pass(0);
      expect(sockets).toHaveLength(3);
      close(code); // and the wait started over
      await pass(2000);
      expect(sockets).toHaveLength(4);
      draw("back");
      await pass(60_000);
      expect(sockets).toHaveLength(4);
    });

    it(`connects at once when the browser is back online (${name})`, async () => {
      open();
      close(code);
      await online();
      expect(sockets).toHaveLength(2);
      draw("back");
      await pass(60_000); // the wait it overtook opens nothing
      expect(sockets).toHaveLength(2);
    });
  }

  it("opens nothing when the page was hidden while it asked about access", async () => {
    open();
    close(1006);
    act(() => window.dispatchEvent(new Event("online")));
    visibility = "hidden";
    await pass(60_000);
    expect(sockets).toHaveLength(1);
  });

  for (const back of ["back in view", "back online"]) {
    const wake = back === "back online" ? online : () => show("visible");

    it(`keeps a socket that answers once the page is ${back}`, async () => {
      open();
      draw("screen");
      await wake();
      expect(pings(sockets[0]!.socket)).toBe(1);
      await pass(4000);
      act(() => sockets[0]!.socket.onmessage?.({ data: '{"type":"pong"}' }));
      await pass(60_000);
      expect(sockets).toHaveLength(1);
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
    });

    it(`replaces a socket that doesn't answer once the page is ${back}, and ignores its late events`, async () => {
      open();
      draw("screen");
      await wake();
      await wake();
      await pass(5000);
      expect(sockets).toHaveLength(2);
      const dead = sockets[0]!.socket;
      expect(dead.closed).toBe(true);
      expect(screen.getByRole("status")).toHaveTextContent(LOST);

      draw("late", dead);
      close(1006, dead);
      close(4000, dead);
      expect(onEnded).not.toHaveBeenCalled();
      expect(screen.getByRole("status")).toHaveTextContent(LOST);
      draw("back");
      expect(terms[0]!.written).toEqual(["screen", "back"]);
      await pass(60_000);
      expect(sockets).toHaveLength(2);
    });
  }

  it("replaces a socket still connecting when the page is back, once it has had time to open", async () => {
    open();
    last().readyState = 0;
    await show("visible");
    expect(last().sent).toEqual([]);
    await pass(14_000);
    expect(sockets).toHaveLength(1);
    await pass(1000);
    expect(sockets).toHaveLength(2);
  });

  it("gives up a socket that opened but never sends its screen, woken meanwhile or not", async () => {
    open();
    last().readyState = 0;
    await pass(20_000);
    await show("visible");
    last().readyState = 1;
    act(() => last().onopen?.());
    act(() => last().onmessage?.({ data: '{"type":"server","server":"41"}' })); // no screen yet
    await pass(29_000);
    expect(sockets).toHaveLength(1);
    await pass(1000);
    expect(sockets[0]!.socket.closed).toBe(true);
    expect(screen.getByRole("status")).toHaveTextContent(LOST);
    await pass(2000);
    expect(sockets).toHaveLength(2);
  });

  it("names the tmux server a window was on when it connects again", async () => {
    render(<JobTerminal target={{ kind: "window", id: "@3", worker: "mini" }} name="by-hand" />);
    act(() => last().onmessage?.({ data: '{"type":"server","server":"41"}' }));
    close(1006);
    await pass(2000);
    expect(sockets.map((s) => s.url)).toEqual([
      "/api/term?window=@3&worker=mini&cols=100&rows=30&background=1",
      "/api/term?window=@3&worker=mini&server=41&cols=100&rows=30&background=1",
    ]);
  });

  it("gives a socket that opened but hasn't drawn yet the longer time too", async () => {
    open();
    draw("first");
    close(1006);
    await pass(2000);
    await online(); // open, while the server still attaches
    await pass(14_000);
    expect(sockets).toHaveLength(2);
    draw("back");
    await pass(60_000);
    expect(sockets).toHaveLength(2);
  });

  it("gives up a socket that never opens, and tries again after the wait", async () => {
    open();
    close(1006);
    await pass(2000);
    last().readyState = 0;
    await pass(29_999);
    expect(last().closed).toBe(false);
    await pass(1);
    expect(sockets[1]!.socket.closed).toBe(true);
    expect(screen.getByRole("status")).toHaveTextContent(LOST);
    await pass(3999);
    expect(sockets).toHaveLength(2);
    await pass(1);
    expect(sockets).toHaveLength(3);
  });

  it("keeps your place in the history when xterm answers tmux on connecting again, until you type", async () => {
    const { container } = open();
    draw("first");
    const el = container.querySelector(".terminal-screen")!;
    const touch = (type: string, y: number) =>
      act(() => {
        const e = new Event(type, { bubbles: true, cancelable: true });
        Object.assign(e, { touches: type === "touchend" ? [] : [{ clientX: 0, clientY: y }] });
        el.dispatchEvent(e);
      });
    touch("touchstart", 0);
    touch("touchmove", 100);
    touch("touchend", 100);
    expect(frames(last()).some((m) => m.type === "scroll")).toBe(true);
    close(1006);
    await pass(2000);
    draw("back");
    const replies = ["\x1b[?1;2c", "\x1b[>0;276;0c", "\x1bP>|xterm.js(6.0.0)\x1b\\", "\x1b]11;rgb:0000/0000/0000\x1b\\"];
    for (const d of replies) act(() => terms[0]!.onDataFn?.(d));
    expect(typed(last())).toEqual(replies);
    expect(frames(last())).toEqual([]);
    act(() => terms[0]!.onDataFn?.("y"));
    expect(frames(last())).toEqual([{ type: "leave" }]);
  });

  const mode = (on: boolean) => act(() => last().onmessage?.({ data: JSON.stringify({ type: "mode", in_mode: on }) }));
  const backToLive = () => screen.queryByRole("button", { name: "Back to live" });

  it.each([
    ["the session ends", 4000, "The session has ended."],
    ["the connection is lost", 1006, LOST],
    ["the worker can't be reached", 4002, "The worker can't be reached"],
    ["the terminal couldn't be set up", 4001, "The terminal couldn't connect"],
    ["this device's access ended", 4003, "This device's access has ended"],
  ])("drops Back to live when %s", (_, code, says) => {
    open();
    draw("history");
    mode(true);
    expect(backToLive()).toBeInTheDocument();
    close(code);
    expect(screen.getByRole("status")).toHaveTextContent(says);
    expect(backToLive()).not.toBeInTheDocument();
  });

  it("says when the worker refused the connection, and why, and connects again", async () => {
    open();
    act(() => last().onclose?.({ code: 4002, reason: "the worker refused the connection (rate_limited)" }));
    expect(screen.getByRole("status")).toHaveTextContent(
      "The worker refused the connection (rate_limited): the terminal keeps trying to connect.",
    );
    await pass(2000);
    draw("back");
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  it("shows Back to live again once the terminal is back and still in copy mode", async () => {
    open();
    draw("history");
    mode(true);
    close(1006);
    await pass(2000);
    mode(true); // said before the screen: it isn't back yet
    expect(backToLive()).not.toBeInTheDocument();
    draw("history");
    fireEvent.click(backToLive()!);
    expect(frames(last())).toEqual([{ type: "leave" }]);

    close(1006);
    await pass(2000);
    draw("live"); // no longer in copy mode, or a worker's, which doesn't say
    expect(backToLive()).not.toBeInTheDocument();
    mode(true);
    expect(backToLive()).toBeInTheDocument();
  });

  it("types straight into the session once the server says copy mode is over", () => {
    const { container, rerender } = open();
    const el = container.querySelector(".terminal-screen")!;
    fireEvent.touchStart(el, { touches: [{ clientX: 0, clientY: 0 }] });
    fireEvent.touchMove(el, { touches: [{ clientX: 0, clientY: 100 }] });
    fireEvent.touchEnd(el, { touches: [] });
    mode(true);
    mode(false);
    last().sent.length = 0;
    act(() => terms[0]!.onDataFn?.("y"));
    expect(frames(last())).toEqual([]);
    expect(typed(last())).toEqual(["y"]);

    mode(true); // another terminal in its place isn't in copy mode
    rerender(<JobTerminal target={{ kind: "job", id: "j2" }} name="widgets-spec-4" />);
    expect(backToLive()).not.toBeInTheDocument();
  });

  it("keeps nothing of the terminal another one takes the place of", () => {
    const { container, rerender } = open();
    draw("history");
    const el = container.querySelector(".terminal-screen")!;
    fireEvent.touchStart(el, { touches: [{ clientX: 0, clientY: 0 }] });
    fireEvent.touchMove(el, { touches: [{ clientX: 0, clientY: 100 }] });
    fireEvent.touchEnd(el, { touches: [] });
    expect(frames(last()).some((m) => m.type === "scroll")).toBe(true);
    close(4000);
    expect(screen.getByRole("status")).toHaveTextContent("The session has ended.");

    rerender(<JobTerminal target={{ kind: "job", id: "j2" }} name="widgets-spec-4" />);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    act(() => terms.at(-1)!.onDataFn?.("y"));
    expect(frames(last()).filter((m) => m.type === "leave")).toEqual([]);
    expect(typed(last())).toEqual(["y"]);
  });

  it("takes the size before anything else once a full screen terminal is back in view", async () => {
    render(<JobTerminal target={{ kind: "job", id: "j1" }} name="widgets-spec-3" fullScreen />);
    draw("screen");
    last().sent.length = 0;
    await show("hidden");
    await show("visible");
    expect(frames(last())).toEqual([{ type: "resize", cols: 100, rows: 30 }, { type: "ping" }]);
    act(() => last().onmessage?.({ data: '{"type":"pong"}' })); // heard from: no longer in use here
    await show("hidden");
    close(1006);
    await show("visible");
    expect(sockets.map((s) => s.background)).toEqual([false, false]);
  });

  it("sends its size once open when it was resized while connecting", async () => {
    open();
    close(1006);
    await pass(2000);
    const s = last();
    s.readyState = 0;
    act(() => terms[0]!.resize(90, 20));
    expect(frames(s)).toEqual([]);
    s.readyState = 1;
    act(() => s.onopen?.());
    expect(frames(s)).toEqual([{ type: "resize", cols: 90, rows: 20, background: true }]);
  });

  it("reports a session that ended meanwhile as one that ends while connected", async () => {
    open();
    close(1006);
    await pass(2000);
    close(4000);
    expect(screen.getByRole("status")).toHaveTextContent("The session has ended.");
    expect(onEnded).toHaveBeenCalledTimes(1);
    await online();
    await pass(60_000);
    expect(sockets).toHaveLength(2);
  });

  it("says this device's access ended meanwhile, and stops trying", async () => {
    open();
    close(1006);
    access.ended = true;
    await pass(2000);
    expect(screen.getByRole("status")).toHaveTextContent("This device's access has ended");
    expect(onEnded).not.toHaveBeenCalled();
    await online();
    await show("visible");
    await pass(60_000);
    expect(sockets).toHaveLength(1);
    expect(access.asked).toBe(1);
  });

  it.each([4000, 4001, 4003])("doesn't connect again after %i, whatever wakes the page", async (code) => {
    open();
    close(code);
    await pass(60_000);
    await online();
    await show("visible");
    await pass(60_000);
    expect(sockets).toHaveLength(1);
  });

  it("drops what is typed until the screen is back", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: true, addEventListener() {}, removeEventListener() {} }));
    open();
    close(1006);
    act(() => terms[0]!.onDataFn?.("while lost"));
    // The compose box stays, with what you wrote in it.
    const compose = screen.getByRole("textbox", { name: "Type to the terminal" });
    fireEvent.change(compose, { target: { value: "a draft" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(compose).toHaveValue("a draft");
    await pass(2000);
    act(() => terms[0]!.onDataFn?.("before the screen"));
    draw("back");
    await pass(60_000);
    expect(sockets.flatMap((s) => typed(s.socket))).toEqual([]);
    act(() => terms[0]!.onDataFn?.("y"));
    expect(typed(last())).toEqual(["y"]);
    expect(compose).toHaveValue("a draft");
  });

  it("opens no socket once unmounted, in any state", async () => {
    const states: Record<string, () => Promise<void> | void> = {
      waiting: () => close(1006),
      "waiting for the worker": () => close(4002),
      "asking about access": () => {
        close(1006);
        act(() => window.dispatchEvent(new Event("online")));
      },
      "checking its socket": () => show("visible"),
      "disconnected while hidden": async () => {
        await show("hidden");
        close(1006);
      },
    };
    for (const [name, reach] of Object.entries(states)) {
      visibility = "visible";
      const { unmount } = open();
      await reach();
      const s = last();
      const n = sockets.length;
      unmount();
      close(1006, s);
      await show("visible");
      await online();
      await pass(60_000);
      expect(sockets, name).toHaveLength(n);
    }
  });
});
