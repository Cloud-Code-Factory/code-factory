import { beforeEach, describe, expect, it } from "vitest";
import { behindFull, goFull, putListBehind } from "./hash";

// The phone's history around a window's full-window route: the list behind a window opened from it, once.

const fromList = () => (window.history.state as { fromList?: boolean } | null)?.fromList === true;

describe("hash routes on a phone", () => {
  beforeEach(() => window.history.replaceState(null, "", "/#/"));

  it("marks a window opened from the list, whose Back is the list", () => {
    const before = window.history.length;
    goFull("j1", "windows");
    expect(window.location.hash).toBe("#/job/j1");
    expect(window.history.length).toBe(before + 1);
    expect(fromList()).toBe(true);
  });

  it("doesn't mark the entry when the window is already full window: no entry was added, Back would leave", () => {
    window.history.replaceState(null, "", "/#/job/j1");
    const before = window.history.length;
    goFull("j1", "windows");
    expect(window.location.hash).toBe("#/job/j1");
    expect(window.history.length).toBe(before);
    expect(fromList()).toBe(false);
  });

  it("puts the list behind a window's route once, however often it runs (StrictMode runs an initializer twice)", () => {
    window.history.replaceState(null, "", "/#/job/j1");
    const before = window.history.length;
    putListBehind();
    putListBehind();
    expect(window.location.hash).toBe("#/job/j1");
    expect(window.history.length).toBe(before + 1);
    expect(fromList()).toBe(true);
  });

  it("says which tab is behind a window: Overview for one opened there, until the page loads again", () => {
    goFull("j1", "overview");
    expect(fromList()).toBe(true);
    expect(behindFull()).toBe("overview");
    goFull("j2");
    expect(behindFull()).toBe("windows");
    goFull("j1", "overview");
    const before = window.history.length;
    putListBehind();
    expect(window.history.length).toBe(before);
    expect(fromList()).toBe(true);
    expect(behindFull()).toBe("windows");
  });

  it("puts nothing behind the list itself", () => {
    const before = window.history.length;
    putListBehind();
    expect(window.history.length).toBe(before);
    expect(window.location.hash).toBe("#/");
  });
});
