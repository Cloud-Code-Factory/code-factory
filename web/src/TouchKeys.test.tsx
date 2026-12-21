import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { JobTerminal } from "./Terminal";
import { resetTerminals, sockets, terms } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";

// Typing into a live terminal from a phone: on a touch screen, a key bar with the keys a phone's keyboard
// lacks, and a compose box whose text goes to the session on Send.

// sent is what the terminal's socket has sent since the last call, decoded.
function sent(): string[] {
  const { socket } = sockets[0]!;
  const out = socket.sent.filter((d) => typeof d !== "string").map((d) => new TextDecoder().decode(d as Uint8Array));
  socket.sent.length = 0;
  return out;
}

const keys = () => screen.getByRole("toolbar", { name: "Terminal keys" });
const compose = () => screen.getByRole("textbox", { name: "Type to the terminal" });
const send = () => screen.getByRole("button", { name: "Send" });

beforeEach(() => resetTerminals());

describe("the terminal on a touch screen", () => {
  beforeEach(() => {
    screenWidth(390, "coarse");
    render(<JobTerminal jobId="j1" name="widgets-spec-1" />);
  });

  it("sends each key's bytes as if typed", () => {
    const bytes: Record<string, string> = {
      Esc: "\x1b",
      Tab: "\t",
      "Shift+Tab": "\x1b[Z",
      "Ctrl+C": "\x03",
      Up: "\x1b[A",
      Down: "\x1b[B",
      Left: "\x1b[D",
      Right: "\x1b[C",
    };
    for (const [name, want] of Object.entries(bytes)) {
      fireEvent.click(within(keys()).getByRole("button", { name }));
      expect(sent(), name).toEqual([want]);
    }
  });

  it("has a new-line key last in the bar, and no Enter key", () => {
    const buttons = within(keys()).getAllByRole("button");
    expect(buttons.at(-1)).toHaveAccessibleName("Shift+Enter");
    expect(buttons.at(-1)).toHaveTextContent("⇧⏎");
    expect(within(keys()).queryByRole("button", { name: "Enter" })).not.toBeInTheDocument();
  });

  it("sends Shift+Enter to the session when the compose box doesn't have focus", () => {
    fireEvent.click(within(keys()).getByRole("button", { name: "Shift+Enter" }));
    expect(sent()).toEqual(["\x1b\r"]);
  });

  it("puts a line break in the compose box at the caret when it has focus, sending nothing", () => {
    const box = compose() as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: "ab" } });
    box.focus();
    box.setSelectionRange(1, 1);
    fireEvent.click(within(keys()).getByRole("button", { name: "Shift+Enter" }));
    expect(box).toHaveValue("a\nb");
    expect(box.selectionStart).toBe(2);
    expect(box.selectionEnd).toBe(2);
    expect(box).toHaveFocus();
    expect(sent()).toEqual([]);
  });

  it("replaces the compose box's selection with the line break", () => {
    const box = compose() as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: "axyb" } });
    box.focus();
    box.setSelectionRange(1, 3);
    fireEvent.click(within(keys()).getByRole("button", { name: "Shift+Enter" }));
    expect(box).toHaveValue("a\nb");
    expect(box.selectionStart).toBe(2);
  });

  it("sends the two lines made with the new-line key as a bracketed paste, then Enter", () => {
    terms[0]!.modes.bracketedPasteMode = true;
    const box = compose() as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: "ab" } });
    box.focus();
    box.setSelectionRange(1, 1);
    fireEvent.click(within(keys()).getByRole("button", { name: "Shift+Enter" }));
    fireEvent.click(send());
    expect(sent()).toEqual(["\x1b[200~a\rb\x1b[201~\r"]);
  });

  it("sends the arrows as application cursor keys once the app asks for them", () => {
    terms[0]!.modes.applicationCursorKeysMode = true;
    for (const [name, want] of [
      ["Up", "\x1bOA"],
      ["Down", "\x1bOB"],
      ["Right", "\x1bOC"],
      ["Left", "\x1bOD"],
    ]) {
      fireEvent.click(within(keys()).getByRole("button", { name }));
      expect(sent(), name).toEqual([want]);
    }
  });

  it("leaves the keyboard where it was when a key is tapped", () => {
    compose().focus();
    for (const b of [...within(keys()).getAllByRole("button"), send()]) {
      // a prevented mousedown is what keeps focus from moving to the button
      expect(fireEvent.mouseDown(b), b.textContent ?? "").toBe(false);
    }
    expect(compose()).toHaveFocus();
  });

  it("sends the compose box's text followed by Enter, and clears it", () => {
    fireEvent.change(compose(), { target: { value: "yes, go ahead" } });
    fireEvent.click(send());
    expect(sent()).toEqual(["yes, go ahead\r"]);
    expect(compose()).toHaveValue("");
  });

  it("keeps the compose box's text when the connection is down, so nothing typed is lost", () => {
    sockets[0]!.socket.readyState = 3; // closed
    fireEvent.change(compose(), { target: { value: "yes, go ahead" } });
    fireEvent.click(send());
    expect(sent()).toEqual([]);
    expect(compose()).toHaveValue("yes, go ahead");
  });

  it("sends Enter on its own for an empty Send", () => {
    fireEvent.click(send());
    expect(sent()).toEqual(["\r"]);
  });

  it("sends on the keyboard's Enter too", () => {
    fireEvent.change(compose(), { target: { value: "ls" } });
    fireEvent.keyDown(compose(), { key: "Enter" });
    expect(sent()).toEqual(["ls\r"]);
    expect(compose()).toHaveValue("");
  });

  it("sends text with newlines as a bracketed paste when the app asked for it", () => {
    terms[0]!.modes.bracketedPasteMode = true;
    fireEvent.change(compose(), { target: { value: "one\ntwo" } });
    fireEvent.click(send());
    expect(sent()).toEqual(["\x1b[200~one\rtwo\x1b[201~\r"]);
  });

  it("sends text with newlines as lines when the app didn't ask for bracketed paste", () => {
    fireEvent.change(compose(), { target: { value: "one\ntwo" } });
    fireEvent.click(send());
    expect(sent()).toEqual(["one\rtwo\r"]);
  });

  it("turns autocorrect, autocapitalize and spellcheck off in xterm's own input", () => {
    const el = terms[0]!.textarea!;
    expect(el).toHaveAttribute("autocorrect", "off");
    expect(el).toHaveAttribute("autocapitalize", "off");
    expect(el).toHaveAttribute("spellcheck", "false");
  });

  it("keeps the keyboard's autocorrect and suggestions in the compose box", () => {
    expect(compose()).toHaveAttribute("autocorrect", "on");
    expect(compose()).toHaveAttribute("spellcheck", "true");
    expect(compose()).toHaveAttribute("autocapitalize", "off");
  });
});

describe("the terminal with a mouse", () => {
  it("has no key bar or compose box", () => {
    screenWidth(1400, "fine");
    render(<JobTerminal jobId="j1" name="widgets-spec-1" />);
    expect(screen.getByRole("region", { name: "Terminal: widgets-spec-1" })).toBeInTheDocument();
    expect(screen.queryByRole("toolbar", { name: "Terminal keys" })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Type to the terminal" })).not.toBeInTheDocument();
  });
});
