// Runs before every test file.
import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach, beforeEach, vi } from "vitest";
import { forgetSections } from "../QueueSections";
import { resetTerminals } from "./fakeTerminal";

// The terminal and its connections are stand-ins in every test file.
vi.mock("@xterm/xterm", async () => {
  const { FakeTerm } = await import("./fakeTerminal");
  return { Terminal: FakeTerm };
});
vi.mock("@xterm/addon-fit", async () => {
  const { FakeFit } = await import("./fakeTerminal");
  return { FitAddon: FakeFit };
});
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("../socket", async () => {
  const fake = await import("./fakeTerminal");
  return {
    openTerminalSocket: fake.openFakeSocket,
    openWindowSocket: fake.openFakeWindowSocket,
    openBlankSocket: fake.openFakeBlankSocket,
    openFirstRunSocket: fake.openFakeFirstRunSocket,
    terminalAccessEnded: fake.fakeAccessEnded,
  };
});

// jsdom has no <dialog> methods: enough of them for Modal.
const dialog = HTMLDialogElement.prototype;
if (typeof dialog.showModal !== "function") {
  dialog.showModal = function (this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };
}
if (typeof dialog.close !== "function") {
  dialog.close = function (this: HTMLDialogElement) {
    if (!this.hasAttribute("open")) return;
    this.removeAttribute("open");
    this.dispatchEvent(new Event("close"));
  };
}

// Terminals show at once, as they do after a page's first: TerminalLoading.test.tsx is what tests the first. Imported
// here, not above, so the live terminal gets the test file's own mocks.
beforeEach(async () => {
  resetTerminals();
  const { loadTerminal } = await import("../loadTerminal");
  await loadTerminal();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  window.localStorage.clear();
  forgetSections();
  window.history.replaceState(null, "", "/");
});
