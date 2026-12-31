import { act, createEvent, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { JobTerminal } from "./Terminal";
import type { TerminalTarget } from "./terminalTarget";
import { sockets, terms } from "./test/fakeTerminal";

// What a terminal is connected to is one target, of four kinds: each kind's address, as the browser is given it, and
// what else depends on the kind. TerminalImages.test.tsx tests where an image goes.

const job: TerminalTarget = { kind: "job", id: "j1" };
const blank: TerminalTarget = { kind: "blank", id: "t1" };
const macWindow: TerminalTarget = { kind: "window", id: "@3" };
const workerWindow: TerminalTarget = { kind: "window", id: "@3", worker: "mini" };
const firstRun: TerminalTarget = { kind: "first-run", worker: "box", dir: "~/.claude-ci" };

const kinds: [string, TerminalTarget, string, Record<string, string>][] = [
  ["a job's", job, "/api/term", { job: "j1" }],
  ["a blank terminal's", blank, "/api/term", { terminal: "t1" }],
  ["a tmux window's on the Mac", macWindow, "/api/term", { window: "@3" }],
  ["a tmux window's on a worker", workerWindow, "/api/term", { window: "@3", worker: "mini" }],
  ["a first run's", firstRun, "/api/term/first-run", { worker: "box", configDir: "~/.claude-ci" }],
];

const opened = () => sockets.map((s) => new URL(s.address));
const queryOf = (url: URL) => Object.fromEntries(url.searchParams);

afterEach(() => vi.useRealTimers());

describe("the address of a terminal", () => {
  it.each(kinds)("is %s, with the size it asks for", (_, target, path, query) => {
    render(<JobTerminal target={target} name="t" focusTick={1} />);
    expect(opened()).toHaveLength(1);
    const url = opened()[0]!;
    expect(url.protocol).toBe("ws:");
    expect(url.host).toBe(window.location.host);
    expect(url.pathname).toBe(path);
    expect(queryOf(url)).toEqual({ ...query, cols: "100", rows: "30" });
  });

  it("says when the page opened it by itself", () => {
    render(<JobTerminal target={job} name="t" />);
    expect(queryOf(opened()[0]!)).toEqual({ job: "j1", cols: "100", rows: "30", background: "1" });
  });

  it.each([
    ["on the Mac", macWindow, { window: "@3" }],
    ["on a worker", workerWindow, { window: "@3", worker: "mini" }],
  ])("names the tmux server of a window %s once it connects again", async (_, target, query) => {
    vi.useFakeTimers();
    render(<JobTerminal target={target} name="t" />);
    act(() => sockets[0]!.socket.onmessage?.({ data: '{"type":"server","server":"41"}' }));
    act(() => sockets[0]!.socket.onclose?.({ code: 1006 }));
    await act(async () => void (await vi.advanceTimersByTimeAsync(2000)));
    expect(opened().map(queryOf)).toEqual([
      { ...query, cols: "100", rows: "30", background: "1" },
      { ...query, server: "41", cols: "100", rows: "30", background: "1" },
    ]);
  });
});

describe("a target handed over again", () => {
  it.each(kinds)("keeps the socket and screen when it is equal: %s", (_, target) => {
    const { rerender } = render(<JobTerminal target={target} name="t" />);
    rerender(<JobTerminal target={{ ...target }} name="t" />);
    rerender(<JobTerminal target={{ ...target }} name="renamed" focusTick={1} fullScreen />);
    expect(screen.getByRole("region", { name: "Terminal: renamed" })).toBeInTheDocument();
    expect(sockets).toHaveLength(1);
    expect(sockets[0]!.socket.closed).toBe(false);
    expect(terms).toHaveLength(1);
    expect(terms[0]!.disposed).toBe(false);
  });

  it("opens the other terminal when it means another one, the same id of another kind included", () => {
    const targets: TerminalTarget[] = [
      { kind: "job", id: "@3" },
      { kind: "blank", id: "@3" },
      macWindow,
      workerWindow,
      firstRun,
      { ...firstRun, dir: "~/.claude" },
    ];
    const { rerender } = render(<JobTerminal target={targets[0]!} name="t" />);
    for (const target of targets.slice(1)) rerender(<JobTerminal target={target} name="t" />);
    expect(new Set(sockets.map((s) => s.address)).size).toBe(targets.length);
    expect(sockets.map((s) => s.socket.closed)).toEqual([true, true, true, true, true, false]);
    expect(terms.map((t) => t.disposed)).toEqual([true, true, true, true, true, false]);
  });
});

it.each(kinds)("says what to do when it couldn't be set up: %s", (_, target) => {
  render(<JobTerminal target={target} name="t" />);
  act(() => sockets[0]!.socket.onclose?.({ code: 4001, reason: "no pty" }));
  const what = target.kind === "first-run" ? "close it to try again" : "use Reconnect the terminal, in the window's title bar, to try again";
  expect(screen.getByRole("status")).toHaveTextContent(`The terminal couldn't connect (no pty): ${what}.`);
});

it.each(kinds)("takes a pasted image only in a window code-factory opened: %s", (_, target) => {
  render(<JobTerminal target={target} name="t" claude />);
  const el = terms[0]!.textarea!;
  // Not an image the page adds, so nothing is sent: whether the page took the paste from xterm is what is asked.
  const e = createEvent.paste(el, { clipboardData: { files: [new File(["x"], "a.pdf")], types: ["Files"], getData: () => "" } });
  fireEvent(el, e);
  expect(e.defaultPrevented).toBe(target.kind === "job" || target.kind === "blank");
});

// Checked by the compiler (make test-web's typecheck), which fails if any line below stops being an error.
it("lets only the four kinds be written", () => {
  const wrong: TerminalTarget[] = [
    // @ts-expect-error a job has no worker of its own to name
    { kind: "job", id: "j1", worker: "mini" },
    // @ts-expect-error a blank terminal isn't a first run
    { kind: "blank", id: "t1", dir: "~/.claude" },
    // @ts-expect-error a tmux window needs its id
    { kind: "window", worker: "mini" },
    // @ts-expect-error a first run needs the account's config folder
    { kind: "first-run", worker: "box" },
    // @ts-expect-error there is no fifth kind
    { kind: "pane", id: "%1" },
  ];
  expect(wrong).toHaveLength(5);
});
