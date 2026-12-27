import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { jobRow, showView } from "./test/views";
import { job, repo, terminal } from "./test/builders";

// The buttons of the Terminals view's rows: icons but for Merge and the nothing-to-build ones, in one order, in a group
// of their own beside the name. What jsdom can't show, where they land, is in ConsoleLayout.test.ts and checked by eye.

const working = job({ id: "j1", numbers: [1], canMerge: true });
const nothing = job({ id: "j2", numbers: [2], status: "nothing-to-build", nothingToBuild: true, built: [2] });
const failed = job({ id: "j3", numbers: [3], status: "failed", live: false, error: "tests failed", worker: "mini" });
const shell = terminal({ id: "t1" });

function show() {
  const api = installFakeApi({ repos: [repo("acme/widgets")], jobs: [working, nothing, failed], terminals: [shell] });
  render(<App />);
  return api;
}

const terminalRow = async () => within(within(await showView("Terminals")).getByRole("list", { name: "Terminals" })).getByRole("listitem");

// names is the accessible name of each button in the row, in order.
const names = (row: HTMLElement) => within(row).getAllByRole("button").map((b) => b.getAttribute("aria-label"));

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("the buttons of a row in the Terminals view", () => {
  it("come in one order, the one that ends the row last, each naming its row", async () => {
    show();
    expect(names(await jobRow(working.name))).toEqual([`Show window ${working.name}`, `Merge ${working.name}`, `Stop ${working.name}`]);
    expect(names(await jobRow(nothing.name))).toEqual([`Show window ${nothing.name}`, `Close #2 and end ${nothing.name}`, `End job ${nothing.name}`]);
    expect(names(await jobRow(failed.name))).toEqual([`Dismiss ${failed.name}`]);
    expect(names(await terminalRow())).toEqual([`Show window ${shell.name}`, `Close ${shell.name}`]);
  });

  it("are icons with a tooltip, but for Merge, Close #n and End job, which keep their words", async () => {
    show();
    const icon = (row: HTMLElement, action: string, name: string) => {
      const button = within(row).getByRole("button", { name: `${action} ${name}` });
      expect(button).toHaveClass("icon-button");
      expect(button).toHaveAttribute("title", action);
      expect(button).toHaveTextContent("");
      expect(button.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    };
    const live = await jobRow(working.name);
    icon(live, "Show window", working.name);
    icon(live, "Stop", working.name);
    icon(await jobRow(failed.name), "Dismiss", failed.name);
    icon(await terminalRow(), "Show window", shell.name);
    icon(await terminalRow(), "Close", shell.name);
    expect(within(live).getByRole("button", { name: `Merge ${working.name}` })).toHaveTextContent("Merge");
    const none = await jobRow(nothing.name);
    expect(within(none).getByRole("button", { name: /^Close #2/ })).toHaveTextContent("Close #2");
    expect(within(none).getByRole("button", { name: /^End job/ })).toHaveTextContent("End job");
  });

  it("sit beside the name, whose tooltip has it in full, with the rest of the row below them", async () => {
    show();
    for (const [row, name, below] of [
      [await jobRow(failed.name), failed.name, ["on mini", "#3", "failed", "tests failed"]],
      [await terminalRow(), shell.name, ["shell"]],
    ] as const) {
      const [head, rest] = [...row.children] as HTMLElement[];
      expect(within(head!).getByText(name)).toHaveAttribute("title", name);
      expect(within(head!).getAllByRole("button")).toHaveLength(within(row).getAllByRole("button").length);
      for (const text of below) expect(rest).toHaveTextContent(text);
    }
  });

  it.each([
    ["/api/stop", working.name, "Stop", "Stopping…"],
    ["/api/dismiss", failed.name, "Dismiss", "Dismissing…"],
    ["/api/terminal/close", shell.name, "Close", "Closing…"],
  ])("%s: keeps its icon while its call runs, with %s's %s saying %s in its tooltip", async (path, name, action, busy) => {
    const api = show();
    let release = () => {};
    api.hold[path] = new Promise<void>((done) => {
      release = done;
    });
    const button = within(await showView("Terminals")).getByRole("button", { name: `${action} ${name}` });
    fireEvent.click(button);
    expect(button).toBeDisabled();
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(button).toHaveAttribute("title", busy);
    expect(button.querySelector("svg")).toBeInTheDocument();
    expect(button).toHaveTextContent("");
    await act(async () => release());
  });
});

describe("the same buttons elsewhere", () => {
  it("keep their words in a window's title bar", async () => {
    show();
    const stop = within(await screen.findByRole("article", { name: working.name })).getByRole("button", { name: `Stop ${working.name}` });
    const close = within(await screen.findByRole("article", { name: shell.name })).getByRole("button", { name: `Close ${shell.name}` });
    expect(stop).toHaveTextContent("Stop");
    expect(close).toHaveTextContent("Close");
    for (const b of [stop, close]) expect(b).not.toHaveClass("icon-button");
  });

  it("keep their words in a phone's Finished list", async () => {
    screenWidth(390);
    show();
    fireEvent.click(await screen.findByRole("tab", { name: /Windows/ }));
    const dismiss = within(screen.getByRole("region", { name: "Finished" })).getByRole("button", { name: `Dismiss ${failed.name}` });
    expect(dismiss).toHaveTextContent("Dismiss");
    expect(dismiss).not.toHaveClass("icon-button");
  });
});
