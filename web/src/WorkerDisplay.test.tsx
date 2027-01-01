import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { DisplayCheck, Worker } from "./api";
import { followPoll } from "./follow";
import { state, worker, workers } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";

const readiness = { status: "ready", os: "linux", arch: "arm64", cpus: 4, checked: "2026-12-18T12:00:00Z" } as const;
const pi = (more: Partial<Worker> = {}): Worker => worker({ alias: "pi", readiness, ...more });
const good: DisplayCheck = {
  missing: [],
  warnings: [{ kind: "blanking", text: "Its screen goes blank after a while.", fix: "Turn off Screen Blanking." }],
  address: "http://mac.local:7391/display",
  plan: { id: "p1", commands: [{ tools: ["Write the page"], command: "write page.html", displayToken: true }, { tools: ["Open it"], command: "open it" }] },
};

function fake(w: Worker) {
  const api = installFakeApi(state({ accounts: [] }));
  api.workers = workers({ workers: [w] });
  api.readiness.pi = readiness;
  api.displayChecks.pi = good;
  api.displayStates.pi = { browser: "open", lastRead: "2026-12-18T12:00:00Z" };
  return api;
}

async function openPi() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/workers`);
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: /^pi/ }));
  return screen.getByRole("listitem", { name: "pi" });
}

// openTab opens Settings at Wall display, with pi chosen to be set up when pick is given.
async function openTab(pick?: "pick") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/wall-display`);
  render(<App />);
  await screen.findByRole("region", { name: "Set up on a worker" });
  if (pick) fireEvent.change(screen.getByLabelText("Worker"), { target: { value: "pi" } });
}

const having = () => screen.findByRole("region", { name: "Workers with a wall display" });
const section = () => screen.findByRole("region", { name: "Wall display on pi" });
const posts = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "POST" && c.path === path).map((c) => c.body);
const gets = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "GET" && c.path === path).length;
const setTo = (api: FakeApi, wallDisplay: Worker["wallDisplay"]) => (api.workers = { ...api.workers, workers: [pi({ wallDisplay })] });

beforeEach(() => {
  window.localStorage.clear();
  followPoll.ms = 10;
});

describe("A worker's wall display", () => {
  it("names what is missing with its fix, and offers nothing to run", async () => {
    const api = fake(pi());
    api.displayChecks.pi = { missing: [{ kind: "token", text: "There is no display link yet.", fix: "Create one." }, { kind: "screen", text: "No screen is connected.", fix: "Connect one." }], warnings: [] };
    await openTab("pick");
    const s = await section();
    expect(posts(api, "/api/worker/display/check")).toEqual([]); // only on a click
    fireEvent.click(within(s).getByRole("button", { name: /^Set up/ }));
    const missing = await within(s).findByRole("list", { name: "Missing" });
    expect(within(missing).getAllByRole("listitem").map((l) => l.textContent)).toEqual(["There is no display link yet. Create one.", "No screen is connected. Connect one."]);
    expect(within(s).queryByRole("button", { name: "Run these commands" })).not.toBeInTheDocument();
  });

  it("keeps a first setup under way listed, with Cancel, when another worker is picked", async () => {
    const api = fake(pi());
    api.workers = { ...api.workers, workers: [pi(), { ...pi(), alias: "shelf" }] };
    await openTab("pick");
    const s = await section();
    fireEvent.click(within(s).getByRole("button", { name: /^Set up/ }));
    fireEvent.click(await within(s).findByRole("button", { name: "Run these commands" }));
    await within(s).findByText("Setting up the wall display on pi…");
    fireEvent.change(screen.getByLabelText("Worker"), { target: { value: "shelf" } });
    expect(await screen.findByRole("region", { name: "Wall display on shelf" })).toBeVisible();
    expect(within(await section()).getByText("Setting up the wall display on pi…")).toBeVisible();
    expect(within(await section()).getByRole("button", { name: "Cancel" })).toBeVisible();
  });

  it("shows the commands and who can read the token, and runs them by their plan on a second click", async () => {
    const api = fake(pi());
    await openTab("pick");
    const s = await section();
    fireEvent.click(within(s).getByRole("button", { name: /^Set up/ }));
    expect(within(await within(s).findByRole("list", { name: "Commands to run" })).getAllByRole("listitem").map((l) => l.textContent)).toEqual(["Write the page: write page.html", "Open it: open it"]);
    expect(s).toHaveTextContent("Sessions on pi can read the display token");
    expect(s).toHaveTextContent("also of repos not allowed on workers");
    expect(within(s).getByRole("list", { name: "Warnings" })).toHaveTextContent("Its screen goes blank after a while.");
    expect(posts(api, "/api/worker/display")).toEqual([]);
    fireEvent.click(within(s).getByRole("button", { name: "Run these commands" }));
    expect(await within(s).findByText("Setting up the wall display on pi…")).toBeVisible();
    expect(posts(api, "/api/worker/display")).toEqual([{ alias: "pi", plan: "p1", choice: "set-up" }]);

    setTo(api, "set-up");
    api.displayRuns.pi = { ...api.displayRuns.pi!, phase: "done" };
    // It is listed with the workers that have one now, and no longer offered.
    expect(await within(await having()).findByText(/^Its browser is open\. It last read what it shows at /)).toBeVisible();
    expect(within(await section()).getByRole("button", { name: /^Repair/ })).toBeVisible();
    expect(screen.queryByLabelText("Worker")).not.toBeInTheDocument();
  });

  it("reads the workers once when a run ends, however slow that is, and shows the end after it", async () => {
    const api = fake(pi());
    api.displayRuns.pi = { choice: "set-up", phase: "running", runs: [] };
    await openTab();
    const s = await section();
    expect(await within(s).findByText("Setting up the wall display on pi…")).toBeVisible();
    const before = gets(api, "/api/workers");
    let answer = () => {};
    api.holdWorkers = new Promise((resolve) => (answer = resolve));
    setTo(api, "set-up");
    api.displayRuns.pi = { ...api.displayRuns.pi!, phase: "done" };
    await waitFor(() => expect(gets(api, "/api/workers")).toBe(before + 1));
    await act(() => new Promise((resolve) => setTimeout(resolve, 20 * followPoll.ms)));
    expect(gets(api, "/api/workers")).toBe(before + 1);
    expect(within(s).getByText("Setting up the wall display on pi…")).toBeVisible();
    answer();
    expect(await within(await having()).findByText(/^Its browser is open\./)).toBeVisible();
    expect(gets(api, "/api/workers")).toBe(before + 1);
  });

  it("keeps saying why a Cancel was refused until the operator acts again, but a failed read only until one works", async () => {
    const api = fake(pi());
    api.displayRuns.pi = { choice: "set-up", phase: "running", runs: [] };
    await openTab();
    const s = await section();
    await within(s).findByText("Setting up the wall display on pi…");
    api.fail = { status: 502, error: "the connection dropped" };
    expect(await within(s).findByRole("alert")).toHaveTextContent("the connection dropped");
    api.fail = undefined;
    await waitFor(() => expect(within(s).queryByRole("alert")).not.toBeInTheDocument());
    expect(within(s).getByText("Setting up the wall display on pi…")).toBeInTheDocument();
    api.fail = { status: 409, error: "not now" };
    fireEvent.click(within(s).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(within(s).getByRole("button", { name: "Cancel" })).toBeEnabled());
    api.fail = undefined;
    const refused = gets(api, "/api/worker/display");
    await waitFor(() => expect(gets(api, "/api/worker/display")).toBeGreaterThan(refused + 3));
    expect(within(s).getByRole("alert")).toHaveTextContent("not now");
    fireEvent.click(within(s).getByRole("button", { name: "Cancel" }));
    expect(within(s).queryByText("not now")).not.toBeInTheDocument();
    expect(await within(s).findByRole("alert")).toHaveTextContent("the change to the wall display was canceled");
    // Still said when Settings opens again.
    cleanup();
    await openTab();
    expect(await within(await section()).findByRole("alert")).toHaveTextContent("the change to the wall display was canceled");
  });

  it("is removed on a second click, after its commands were shown", async () => {
    const api = fake(pi({ wallDisplay: "set-up" }));
    await openTab();
    const s = await section();
    fireEvent.click(within(s).getByRole("button", { name: /^Remove/ }));
    const ask = await within(s).findByRole("group", { name: "Remove the wall display from pi" });
    expect(posts(api, "/api/worker/display")).toEqual([]);
    fireEvent.click(within(ask).getByRole("button", { name: "Run these commands" }));
    await waitFor(() => expect(posts(api, "/api/worker/display")).toEqual([{ alias: "pi", plan: "remove", choice: "remove" }]));
    setTo(api, undefined);
    api.displayRuns.pi = { ...api.displayRuns.pi!, phase: "done" };
    expect(await screen.findByRole("option", { name: "pi" })).toBeInTheDocument(); // to be set up again
    await waitFor(() => expect(screen.queryByRole("region", { name: "Wall display on pi" })).not.toBeInTheDocument());
  });

  it("is offered to go first when its worker is removed, which works without it too", async () => {
    const api = fake(pi({ wallDisplay: "set-up" }));
    const row = await openPi();
    const press = () => fireEvent.click(within(within(row).getByRole("group", { name: "Controls for pi" })).getByRole("button", { name: "Remove" }));
    press();
    expect(within(row).queryByRole("alertdialog")).not.toBeInTheDocument(); // this question is the only one
    fireEvent.click(within(row).getByRole("button", { name: "Remove the wall display first" }));
    expect(window.location.hash).toBe("#/settings/wall-display");
    expect(await within(await section()).findByRole("group", { name: "Remove the wall display from pi" })).toBeVisible();
    expect(within(await section()).getByRole("heading", { name: "pi" })).toHaveFocus();
    expect(posts(api, "/api/worker/remove")).toEqual([]);
    // Asked for once: with those commands put aside, another look at the tab doesn't open them again.
    fireEvent.click(within(await section()).getByRole("button", { name: /^Repair/ }));
    await within(await section()).findByRole("group", { name: "A wall display on pi" });
    fireEvent.click(screen.getByRole("tab", { name: "Workers" }));
    fireEvent.click(screen.getByRole("tab", { name: "Wall display" }));
    await within(await section()).findByText(/^Its browser is open/);
    expect(within(await section()).queryByRole("group", { name: "Remove the wall display from pi" })).not.toBeInTheDocument();
    // Asked again, on a tab that is there already.
    fireEvent.click(screen.getByRole("tab", { name: "Workers" }));
    press();
    fireEvent.click(within(row).getByRole("button", { name: "Remove the wall display first" }));
    expect(await within(await section()).findByRole("group", { name: "Remove the wall display from pi" })).toBeVisible();
    expect(within(await section()).getByRole("heading", { name: "pi" })).toHaveFocus();
    fireEvent.click(screen.getByRole("tab", { name: "Workers" }));
    press();
    fireEvent.click(within(row).getByRole("button", { name: "Remove only the worker" }));
    expect(await screen.findByText("Removed pi.")).toBeVisible();
    expect(posts(api, "/api/worker/remove")).toEqual([{ alias: "pi" }]);
  });

  it("closes the question about removing its worker when it goes, and opens no other", async () => {
    const api = fake(pi({ wallDisplay: "set-up" }));
    const row = await openPi();
    const controls = within(within(row).getByRole("group", { name: "Controls for pi" }));
    fireEvent.click(controls.getByRole("button", { name: "Remove" }));
    expect(within(row).getByRole("button", { name: "Remove only the worker" })).toBeVisible();
    setTo(api, undefined);
    fireEvent.click(controls.getByRole("button", { name: "Check again" })); // reads the workers again
    await waitFor(() => expect(within(row).queryByRole("button", { name: "Remove only the worker" })).not.toBeInTheDocument());
    expect(within(row).queryByRole("alertdialog")).not.toBeInTheDocument();
    fireEvent.click(controls.getByRole("button", { name: "Remove" }));
    expect(within(row).getByRole("alertdialog", { name: "Remove pi?" })).toBeVisible();
  });

  it("is in its worker's details as a line and a link, on no Mac, no cloud worker, and no remote device's page", async () => {
    for (const [wallDisplay, line] of [["old-link", "It has a wall display. Open Wall display"], [undefined, "It has no wall display. Open Wall display"]] as const) {
      fake(pi({ wallDisplay }));
      const link = within(await openPi()).getByRole("link", { name: "Open Wall display" });
      expect(link.parentElement).toHaveTextContent(line);
      expect(screen.queryByRole("button", { name: /wall display|Check the display/ })).not.toBeInTheDocument();
      fireEvent.click(link);
      expect(await screen.findByRole("region", { name: "Wall display" })).toBeVisible();
      cleanup();
    }
    for (const [w, canEdit] of [[pi({ readiness: { ...readiness, os: "darwin" } }), true], [pi({ cloud: true }), true], [pi(), false]] as const) {
      const api = fake(w);
      api.workers = { ...api.workers, canEdit };
      await openPi();
      expect(screen.queryByRole("link", { name: "Open Wall display" })).not.toBeInTheDocument();
      cleanup();
    }
  });
});
