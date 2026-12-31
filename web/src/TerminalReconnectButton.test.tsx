import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { WindowFrame } from "./desktop/WindowFrame";
import { JobTerminal } from "./Terminal";
import type { TerminalTarget } from "./terminalTarget";
import { job, repo } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { access, type FakeSocket, fit, frames, resetTerminals, sizeTheDesk, sockets, terms } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";

// The reconnect button of a window's title bar (#358): there while the window's terminal is disconnected and connecting
// again can help, it makes the terminal try at once.
const NAME = "Reconnect the terminal";
const jobTarget: TerminalTarget = { kind: "job", id: "j1" };
const nothing = () => {};
const rect = { x: 0, y: 0, w: 600, h: 400 };

const close = (s: FakeSocket, code: number, reason?: string) => act(() => s.onclose?.({ code, reason }));
const draw = (s: FakeSocket, text = "screen") => act(() => s.onmessage?.({ data: new TextEncoder().encode(text).buffer }));
const last = () => sockets.at(-1)!.socket;

beforeEach(resetTerminals);
afterEach(() => vi.useRealTimers());

describe("a disconnected terminal's reconnect button", () => {
  beforeEach(() => vi.useFakeTimers());

  const open = (target: TerminalTarget = jobTarget) =>
    render(
      <WindowFrame
        label="w" heading="w" rect={rect} normal={rect} snapped={false} z={1} max={false} full={false} front desk={{ w: 1200, h: 800 }} others={[]}
        onRaise={nothing} onGeometry={nothing} onSnapPreview={nothing} onToggleMax={nothing} onMinimize={nothing} onFull={nothing} onExitFull={nothing}
      >
        <JobTerminal target={target} name="w" />
      </WindowFrame>,
    );
  const button = () => screen.queryByRole("button", { name: NAME });
  const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
  const click = async () => {
    fireEvent.click(button()!);
    await pass(0);
  };
  const expectBusy = () => {
    expect(button()).toHaveAttribute("aria-busy", "true");
    expect(button()).toHaveAttribute("aria-disabled", "true");
  };
  const expectReady = () => {
    expect(button()).toBeInTheDocument();
    expect(button()).not.toHaveAttribute("aria-busy");
    expect(button()).not.toHaveAttribute("aria-disabled");
  };

  it.each([
    ["the connection was lost", 1006],
    ["the worker can't be reached", 4002],
    ["the terminal couldn't be set up", 4001],
  ])("is in the title bar when %s, and goes once the screen is back", async (_, code) => {
    const { container } = open();
    expect(button()).not.toBeInTheDocument(); // connecting for the first time
    draw(last());
    expect(button()).not.toBeInTheDocument();
    close(last(), code);
    expectReady();
    expect(container.querySelector(".win-title")).toContainElement(button());
    expect(button()).toHaveAttribute("title", NAME);

    await click();
    expect(sockets).toHaveLength(2);
    expect(sockets[1]!.job).toBe("j1");
    expect(screen.getByRole("status")).toBeInTheDocument(); // until the screen is back
    expectBusy();
    draw(last(), "back");
    expect(button()).not.toBeInTheDocument();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(terms).toHaveLength(1);
    act(() => terms[0]!.onDataFn?.("y"));
    expect(last().sent.at(-1)).toEqual(new TextEncoder().encode("y"));
    await pass(60_000);
    expect(sockets).toHaveLength(2);
  });

  it.each([["the session ended", 4000], ["this device's access ended", 4003]])("isn't there when %s", (_, code) => {
    open();
    draw(last());
    close(last(), code);
    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(button()).not.toBeInTheDocument();
  });

  it("isn't there for a first run, as each connection starts a new claude", () => {
    open({ kind: "first-run", worker: "box", dir: "~/.claude" });
    close(last(), 4001);
    expect(screen.getByRole("status")).toHaveTextContent("close it to try again");
    expect(button()).not.toBeInTheDocument();
  });

  it("starts the retry wait over, and the wait it overtook opens nothing", async () => {
    open();
    close(last(), 1006);
    await pass(2000);
    close(last(), 1006);
    await pass(4000);
    close(last(), 1006); // the wait is 8 seconds now
    await pass(1000);
    await click();
    expect(sockets).toHaveLength(4);
    await pass(20_000);
    expect(sockets).toHaveLength(4);
    close(last(), 1006);
    expectReady();
    await pass(1999);
    expect(sockets).toHaveLength(4);
    await pass(1);
    expect(sockets).toHaveLength(5);
    expectBusy(); // a try it makes by itself too
  });

  it("opens nothing more when clicked during a try, one still asking about access included", async () => {
    open();
    close(last(), 1006);
    fireEvent.click(button()!);
    expectBusy();
    fireEvent.click(button()!);
    await pass(0);
    expect(sockets).toHaveLength(2);
    expect(access.asked).toBe(1);
    await click();
    expect(sockets).toHaveLength(2);
    expect(last().closed).toBe(false);
  });

  it("is there again, with the reason, when the try fails", async () => {
    open();
    close(last(), 4001, "no pty");
    expect(screen.getByRole("status")).toHaveTextContent(
      "The terminal couldn't connect (no pty): use Reconnect the terminal, in the window's title bar, to try again.",
    );
    await click();
    close(last(), 4001, "still no pty");
    expect(screen.getByRole("status")).toHaveTextContent("(still no pty)");
    expectReady();
    await pass(60_000); // a failed setup isn't tried again by itself
    expect(sockets).toHaveLength(2);
    await click();
    expect(sockets).toHaveLength(3);
  });

  it("goes when the try finds that this device's access has ended", async () => {
    open();
    close(last(), 4001);
    access.ended = true;
    await click();
    expect(sockets).toHaveLength(1);
    expect(screen.getByRole("status")).toHaveTextContent("This device's access has ended");
    expect(button()).not.toBeInTheDocument();
  });

  it("takes the window's size, as a terminal opened by hand does", async () => {
    open();
    draw(last());
    close(last(), 1006);
    fit.propose = () => ({ cols: 90, rows: 20 });
    await click();
    expect(sockets.map(({ cols, rows, background }) => ({ cols, rows, background }))).toEqual([
      { cols: 100, rows: 30, background: true },
      { cols: 90, rows: 20, background: false },
    ]);
  });

  it("names the tmux server a window was on, so that another server's window is refused", async () => {
    open({ kind: "window", id: "@3" });
    act(() => last().onmessage?.({ data: '{"type":"server","server":"41"}' }));
    close(last(), 4001);
    await click();
    expect(sockets[1]!.url).toBe("/api/term?window=@3&server=41&cols=100&rows=30");
  });

  it("keeps the keyboard during a try that fails, and hands it to the terminal once connected", async () => {
    open();
    close(last(), 1006);
    button()!.focus();
    await click();
    expect(button()).toHaveFocus();
    close(last(), 1006);
    expect(button()).toHaveFocus();
    await click();
    draw(last());
    expect(terms[0]!.textarea).toHaveFocus();
  });

  it("leaves the keyboard where it is when the button hasn't got it", async () => {
    open();
    close(last(), 1006);
    await click();
    draw(last());
    expect(terms[0]!.focused).toBe(0);
  });
});

describe("in the console", () => {
  beforeEach(() => {
    window.localStorage.clear();
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    sizeTheDesk(1200, 800);
    installFakeApi({ repos: [repo("acme/widgets")], jobs: [job({ id: "j1", numbers: [1] }), job({ id: "j2", numbers: [2] })] });
  });
  const socketsOf = (id: string) => sockets.filter((s) => s.job === id);

  it("reconnects only the clicked window's terminal", async () => {
    render(<App />);
    const one = await screen.findByRole("article", { name: "widgets-spec-1" });
    const two = await screen.findByRole("article", { name: "widgets-spec-2" });
    await waitFor(() => expect(sockets).toHaveLength(2));
    for (const s of [...sockets]) close(s.socket, 4001);
    fireEvent.click(within(one).getByRole("button", { name: NAME }));
    await waitFor(() => expect(socketsOf("j1")).toHaveLength(2));
    draw(last());
    expect(within(one).queryByRole("button", { name: NAME })).not.toBeInTheDocument();
    expect(within(two).getByRole("button", { name: NAME })).not.toHaveAttribute("aria-busy");
    expect(socketsOf("j2")).toHaveLength(1);
    expect(frames(socketsOf("j2")[0]!.socket)).toEqual([]);
  });

  it("is in a phone's full-screen window too", async () => {
    screenWidth(390);
    render(<App />);
    fireEvent.click(await screen.findByRole("tab", { name: /Windows/ }));
    fireEvent.click(within(screen.getByRole("main")).getByRole("button", { name: /widgets-spec-1/ }));
    const win = await screen.findByRole("article", { name: "widgets-spec-1" });
    await waitFor(() => expect(socketsOf("j1")).toHaveLength(1));
    close(last(), 1006);
    const button = within(win.querySelector<HTMLElement>("header.win-title")!).getByRole("button", { name: NAME });
    fireEvent.click(button);
    await waitFor(() => expect(socketsOf("j1")).toHaveLength(2));
  });
});
