import { act, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { jobWindow, unownedWindow } from "./JobWindow";
import { JobTerminal } from "./Terminal";
import { blankWindow } from "./Terminals";
import { job, terminal } from "./test/builders";
import { sockets, terms } from "./test/fakeTerminal";

// A shell's terminal says what a copy (tmux's, arriving as OSC 52) came to: how much reached the clipboard, or that the
// browser refused it. Claude Code says so itself in its own windows, so those show nothing.
const b64 = (s: string) => btoa(String.fromCharCode(...new TextEncoder().encode(s)));
const REFUSED = "Couldn't copy: the browser refused";

function clipboard(writeText: ((t: string) => Promise<void>) | null) {
  vi.stubGlobal("navigator", {
    ...navigator,
    clipboard: writeText ? { writeText, readText: async () => "secret" } : undefined,
  });
}

// press is a click in the terminal, which lets one copy through.
function press(term = terms[0]!) {
  act(() => {
    term.textarea!.dispatchEvent(new Event("pointerdown", { bubbles: true }));
    term.textarea!.dispatchEvent(new Event("pointerup", { bubbles: true }));
  });
}

// send is an OSC 52 arriving, asked for or not; copy is a drag let go and what tmux then copies.
const send = (data: string) => act(async () => void (await terms[0]!.osc(52, data)));
async function copy(text: string) {
  press();
  await send(`;${b64(text)}`);
}

const shell = <JobTerminal jobId="blank:t1" blankTerminal="t1" name="shell" copyNotice />;
const notice = () => screen.queryByText(/Copied|Couldn't copy/);

beforeEach(() => {
  vi.useFakeTimers();
  clipboard(vi.fn(async () => {}));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("a shell's copy notice", () => {
  it.each([
    ["ls -la", "Copied 6 characters to clipboard"],
    ["x", "Copied 1 character to clipboard"],
    ["one\ntwo\n", "Copied 8 characters to clipboard"],
    ["cafe\u0301", "Copied 4 characters to clipboard"], // the accent a combining mark of its own
    ["ok 👩‍👩‍👧", "Copied 4 characters to clipboard"], // one emoji, made of five code points
    ["🎉", "Copied 1 character to clipboard"],
  ])("counts %j as the user sees it", async (text, says) => {
    render(shell);
    await copy(text);
    expect(notice()).toHaveTextContent(says);
  });

  it("still says so, counting code points, in a browser without Intl.Segmenter", async () => {
    vi.stubGlobal("Intl", { Collator: Intl.Collator, DateTimeFormat: Intl.DateTimeFormat, NumberFormat: Intl.NumberFormat });
    render(shell);
    await copy("ok 🎉");
    expect(notice()).toHaveTextContent("Copied 4 characters to clipboard");
  });

  it("is turned on or off without rebuilding the terminal", () => {
    const page = render(<JobTerminal jobId="blank:t1" blankTerminal="t1" name="shell" />);
    page.rerender(shell);
    expect(terms).toHaveLength(1);
    expect(sockets).toHaveLength(1);
  });

  it("says so only once the browser has written it", async () => {
    let written = () => {};
    clipboard(() => new Promise((resolve) => (written = resolve)));
    render(shell);
    press();
    let done: unknown;
    act(() => void (done = terms[0]!.osc(52, `;${b64("hello")}`)));
    await act(async () => {});
    expect(notice()).toBeNull();
    await act(async () => {
      written();
      await done;
    });
    expect(notice()).toHaveTextContent("Copied 5 characters to clipboard");
  });

  it("says the browser refused a write, or has no clipboard, and that nothing was copied", async () => {
    clipboard(async () => Promise.reject(new DOMException("Document is not focused.", "NotAllowedError")));
    const { unmount } = render(shell);
    await copy("hello");
    expect(notice()).toHaveTextContent(REFUSED);
    unmount();

    terms.length = 0;
    clipboard(null);
    render(shell);
    await copy("hello");
    expect(notice()).toHaveTextContent(REFUSED);
  });

  it("says nothing of a copy that isn't attempted, or a clipboard read", async () => {
    render(shell);
    await send(`;${b64("unasked")}`);
    press();
    await send(";"); // empty
    await send(";not base64!");
    await send("c;?");
    expect(notice()).toBeNull();

    await copy("mine");
    act(() => void vi.advanceTimersByTime(2_500));
    await send(`;${b64("a second for the same click")}`);
    expect(notice()).toBeNull();
  });

  it("goes away by itself, a second copy starting its time again", async () => {
    render(shell);
    await copy("one");
    act(() => void vi.advanceTimersByTime(1_500));
    await copy("three");
    expect(notice()).toHaveTextContent("Copied 5 characters to clipboard");
    act(() => void vi.advanceTimersByTime(1_500));
    expect(notice()).toHaveTextContent("Copied 5 characters to clipboard");
    act(() => void vi.advanceTimersByTime(1_000));
    expect(notice()).toBeNull();
  });

  it("leaves no timer running when the terminal closes, a write still on its way included", async () => {
    let written = () => {};
    const { unmount } = render(shell);
    const before = vi.getTimerCount();
    await copy("hello");
    expect(vi.getTimerCount()).toBe(before + 1);
    clipboard(() => new Promise((resolve) => (written = resolve)));
    press();
    const done = terms[0]!.osc(52, `;${b64("later")}`);
    unmount();
    written();
    await done;
    expect(vi.getTimerCount()).toBe(0);
  });

  // The live region is there before its text, as a screen reader needs to announce it.
  it("is announced politely, and leaves the keyboard with the terminal", async () => {
    const { container } = render(shell);
    const region = container.querySelector('[aria-live="polite"]');
    expect(region).toBeEmptyDOMElement();
    terms[0]!.textarea!.focus();
    await copy("hello");
    expect(region).toContainElement(notice());
    expect(terms[0]!.textarea).toHaveFocus();
  });
});

describe("which terminals show the copy notice", () => {
  const p = { focusTick: 0, fullScreen: false, onFocused: () => {}, onEnded: () => {}, onProblem: () => {}, onChange: async () => {} };
  const windows: [string, ReactNode, boolean][] = [
    ["a blank shell", blankWindow(terminal({ id: "t1", kind: "shell" }), p).content, true],
    ["a tmux window Code Factory doesn't own", unownedWindow({ id: "@7", name: "notes", dead: false }, p).content, true],
    ["a blank Claude", blankWindow(terminal({ id: "t2", kind: "claude" }), p).content, false],
    ["a triage terminal", blankWindow(terminal({ id: "t3", kind: "claude", issue: 9 }), p).content, false],
    ["a job", jobWindow(job(), p).content, false],
  ];
  it.each(windows)("%s", async (_name, content, shows) => {
    const writeText = vi.fn(async () => {});
    clipboard(writeText);
    render(content);
    expect(sockets).toHaveLength(1);
    await copy("hello");
    expect(writeText.mock.calls).toEqual([["hello"]]);
    if (shows) expect(notice()).toHaveTextContent("Copied 5 characters to clipboard");
    else expect(notice()).toBeNull();
  });
});
