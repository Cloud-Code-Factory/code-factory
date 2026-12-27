import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { doubleSpace } from "./doubleSpace";
import { JobTerminal } from "./Terminal";
import { resetTerminals, sockets, terms } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";

// Two quick spaces typed into a Claude terminal on a touch screen type a full stop.

const PERIOD = "\x7f. ";

describe("doubleSpace", () => {
  let clock = 0;
  let spaces = doubleSpace(() => clock);
  // type sends each piece 100ms apart and returns what the last became.
  const type = (...pieces: string[]) =>
    pieces.reduce((_, p) => {
      clock += 100;
      return spaces.typed(p);
    }, "");
  beforeEach(() => {
    clock = 0;
    spaces = doubleSpace(() => clock);
  });

  it("makes a full stop of the second space after a word", () => {
    expect(type("h", "i", " ")).toBe(" ");
    expect(type(" ")).toBe(PERIOD);
  });

  it("does so after a word that came whole, a letter with an accent, and a closing bracket or quote", () => {
    for (const word of ["hello ", "é ", "(two) ", 'said "so" ']) expect(type("\r", word, " "), word).toBe(PERIOD);
  });

  it("makes one full stop, however many spaces follow", () => {
    type("hi", " ", " ");
    expect(type(" ")).toBe(" ");
    expect(type(" ")).toBe(" ");
  });

  it("leaves slow spaces as they are", () => {
    type("hi", " ");
    clock += 1000;
    expect(type(" ")).toBe(" ");
  });

  it("leaves spaces that follow no word: at the start, after punctuation, or after a key that may move the cursor", () => {
    for (const before of ["", "hi.", "hi,", "hi\r", "\x1b[D"]) {
      spaces.reset();
      expect(type(before, " ", " "), JSON.stringify(before)).toBe(" ");
    }
  });

  it("follows backspaces", () => {
    expect(type("hi.", "\x7f", " ", " ")).toBe(PERIOD);
    expect(type("\r", "a", "\x7f", " ", " ")).toBe(" ");
  });
});

describe("two quick spaces in the terminal", () => {
  const sent = () => sockets[0]!.socket.sent.filter((d) => typeof d !== "string").map((d) => new TextDecoder().decode(d as Uint8Array));
  const type = (...keys: string[]) => keys.forEach((k) => terms[0]!.onDataFn!(k));
  beforeEach(() => resetTerminals());

  it("type a full stop in a Claude terminal on a touch screen", () => {
    screenWidth(390, "coarse");
    render(<JobTerminal target={{ kind: "job", id: "j1" }} name="widgets-spec-1" claude />);
    type("a", " ", " ");
    expect(sent()).toEqual(["a", " ", PERIOD]);
  });

  it("stay spaces once a key in the key bar came between", () => {
    screenWidth(390, "coarse");
    render(<JobTerminal target={{ kind: "job", id: "j1" }} name="widgets-spec-1" claude />);
    type("a", " ");
    fireEvent.click(screen.getByRole("button", { name: "Left" }));
    type(" ");
    expect(sent()).toEqual(["a", " ", "\x1b[D", " "]);
  });

  it("stay spaces in a shell, and with a mouse and keyboard", () => {
    for (const [pointer, claude] of [["coarse", false], ["fine", true]] as const) {
      resetTerminals();
      screenWidth(390, pointer);
      const { unmount } = render(<JobTerminal target={{ kind: "job", id: "j1" }} name="widgets" claude={claude} />);
      type("a", " ", " ");
      expect(sent(), pointer).toEqual(["a", " ", " "]);
      unmount();
    }
  });
});
