import { act, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { JobTerminal } from "./Terminal";
import { type FakeTerm, terms } from "./test/fakeTerminal";

// The font the console serves for a prompt's icons (fonts/symbols.css). jsdom loads no fonts, so document.fonts is a
// stand-in that a test tells what the browser would; Build.test.ts tests the @font-face itself.
describe("the terminal's icon font", () => {
  let fonts: EventTarget;
  beforeEach(() => {
    fonts = new EventTarget();
    Object.defineProperty(document, "fonts", { value: fonts, configurable: true });
  });
  afterEach(() => {
    Reflect.deleteProperty(document, "fonts");
  });
  const show = () => render(<JobTerminal target={{ kind: "job", id: "j1" }} name="widgets-spec-3" />);
  const families = (list: unknown) => String(list).split(", ");
  // changes is each fontFamily the terminal is given from now on that differs from the one it has: xterm measures and
  // draws again at those, and ignores the same one.
  const changes = (term: FakeTerm) => {
    const seen: string[] = [];
    let now = term.options.fontFamily as string;
    Object.defineProperty(term.options, "fontFamily", {
      get: () => now,
      set: (v: string) => {
        if (v !== now) seen.push(v);
        now = v;
      },
    });
    return seen;
  };

  it("comes after the Nerd Fonts a device may have, and before its ordinary fonts", () => {
    show();
    const list = families(terms[0]!.options.fontFamily);
    const served = list.indexOf('"Code Factory Symbols"');
    expect(served).toBeGreaterThan(0);
    expect(list.slice(0, served).every((f) => / (Nerd Font Mono|NF)"$/.test(f))).toBe(true);
    expect(list.slice(served + 1)).toEqual(["ui-monospace", "SFMono-Regular", "Menlo", "Consolas", "monospace"]);
  });

  it("has the terminal measure and draw again once it has loaded, ending with the same fonts", () => {
    show();
    const before = terms[0]!.options.fontFamily;
    const seen = changes(terms[0]!);
    act(() => void fonts.dispatchEvent(new Event("loadingdone")));
    expect(seen.length).toBeGreaterThan(0);
    expect(terms[0]!.options.fontFamily).toBe(before);
  });

  it("leaves a terminal closed before it loaded alone", () => {
    const { unmount } = show();
    const seen = changes(terms[0]!);
    unmount();
    expect(terms[0]!.disposed).toBe(true);
    act(() => void fonts.dispatchEvent(new Event("loadingdone")));
    expect(seen).toEqual([]);
  });

  it("changes nothing when it fails to load", () => {
    show();
    const seen = changes(terms[0]!);
    act(() => void fonts.dispatchEvent(new Event("loadingerror")));
    expect(seen).toEqual([]);
    expect(terms[0]!.disposed).toBe(false);
  });
});
