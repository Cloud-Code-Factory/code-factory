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
    await openPi();
    const s = await section();
    expect(within(s).getByRole("link", { name: "Learn more about the wall display" })).toHaveAttribute("href", "https://codefactory.cloud/docs/wall-display/");
    expect(posts(api, "/api/worker/display/check")).toEqual([]); // only on a click
    fireEvent.click(within(s).getByRole("button", { name: /^Set up/ }));
    const missing = await within(s).findByRole("list", { name: "Missing" });
    expect(within(missing).getAllByRole("listitem").map((l) => l.textContent)).toEqual(["There is no display link yet. Create one. Open Remote access", "No screen is connected. Connect one."]);
    expect(within(s).queryByRole("button", { name: "Run these commands" })).not.toBeInTheDocument();
  });

  it("shows the commands and who can read the token, and runs them by their plan on a second click", async () => {
    const api = fake(pi());
    await openPi();
    const s = await section();
    fireEvent.click(within(s).getByRole("button", { name: /^Set up/ }));
    expect(within(await within(s).findByRole("list", { name: "Commands to run" })).getAllByRole("listitem").map((l) => l.textContent)).toEqual(["Write the page: write page.html", "Open it: open it"]);
    expect(s).toHaveTextContent("Sessions on pi can read the display token");
    expect(s).toHaveTextContent("also of repos not allowed on workers");
    expect(within(s).getByRole("list", { name: "Warnings" })).toHaveTextContent("Its screen goes blank after a while.");
    expect(posts(api, "/api/worker/display")).toEqual([]);
    fireEvent.click(within(s).getByRole("button", { name: "Run these commands" }));
    expect(await within(s).findByText("Setting up the wall display on pi…")).toBeVisible();
    expect(posts(api, "/api/worker/display")).toEqual([{ alias: "pi", plan: "p1", choice: "set-up", theme: "device" }]);

    setTo(api, "set-up");
    api.displayRuns.pi = { ...api.displayRuns.pi!, phase: "done" };
    expect(await within(s).findByText(/^Its browser is open\. It last read what it shows at /)).toBeVisible();
    expect(within(s).getByRole("button", { name: /^Repair/ })).toBeVisible();
  });

  it("is set up light or dark, as chosen before the commands run", async () => {
    const api = fake(pi());
    await openPi();
    const s = await section();
    expect(within(s).queryByLabelText("Light or dark")).not.toBeInTheDocument();
    fireEvent.click(within(s).getByRole("button", { name: /^Set up/ }));
    const theme = await within(s).findByLabelText("Light or dark");
    expect(theme).toHaveDisplayValue("Match the device");
    expect(within(theme).getAllByRole("option").map((o) => o.textContent)).toEqual(["Match the device", "Light", "Dark"]);
    fireEvent.change(theme, { target: { value: "dark" } });
    fireEvent.click(within(s).getByRole("button", { name: "Run these commands" }));
    await waitFor(() => expect(posts(api, "/api/worker/display")).toEqual([{ alias: "pi", plan: "p1", choice: "set-up", theme: "dark" }]));
    expect(posts(api, "/api/worker/display/theme")).toEqual([]);
  });

  it("starts from matching the device again once the display was removed", async () => {
    const api = fake(pi());
    await openPi();
    const s = await section();
    const setUp = async () => {
      fireEvent.click(await within(s).findByRole("button", { name: /^Set up/ }));
      return within(s).findByLabelText("Light or dark");
    };
    const run = async (now: Worker["wallDisplay"]) => {
      fireEvent.click(await within(s).findByRole("button", { name: "Run these commands" }));
      await within(s).findByRole("button", { name: "Cancel" });
      setTo(api, now);
      api.displayRuns.pi = { ...api.displayRuns.pi!, phase: "done" };
    };
    fireEvent.change(await setUp(), { target: { value: "dark" } });
    await run("set-up");
    fireEvent.click(await within(s).findByRole("button", { name: /^Remove/ }));
    await run(undefined);
    expect(await setUp()).toHaveDisplayValue("Match the device");
  });

  it("follows a setup whose theme couldn't be saved, and says so", async () => {
    const api = fake(pi());
    api.displayUnsaved = "The choice of light or dark wasn't saved: the disk is full";
    await openPi();
    const s = await section();
    fireEvent.click(within(s).getByRole("button", { name: /^Set up/ }));
    fireEvent.click(await within(s).findByRole("button", { name: "Run these commands" }));
    expect(await within(s).findByText(/the disk is full/)).toBeVisible();
    expect(within(s).getByText("Setting up the wall display on pi…")).toBeVisible();
    expect(within(s).getByRole("button", { name: "Cancel" })).toBeEnabled();
  });

  it("changes a set-up display's theme at once, running nothing, says when it can't, and leaves it out of a Repair", async () => {
    const api = fake(pi({ wallDisplay: "set-up", wallDisplayTheme: "light" }));
    await openPi();
    const s = await section();
    const theme = within(s).getByLabelText("Light or dark");
    expect(theme).toHaveDisplayValue("Light");
    fireEvent.change(theme, { target: { value: "dark" } });
    await waitFor(() => expect(theme).toBeEnabled());
    expect(theme).toHaveDisplayValue("Dark");
    expect(posts(api, "/api/worker/display/theme")).toEqual([{ alias: "pi", theme: "dark" }]);
    expect(posts(api, "/api/worker/display")).toEqual([]);

    api.fail = { status: 500, error: "the config can't be written" };
    fireEvent.change(theme, { target: { value: "device" } });
    expect(await within(s).findByText("the config can't be written")).toBeVisible();
    expect(theme).toHaveDisplayValue("Dark");
    api.fail = undefined;

    fireEvent.click(within(s).getByRole("button", { name: /^Repair/ }));
    fireEvent.click(await within(s).findByRole("button", { name: "Run these commands" }));
    await waitFor(() => expect(posts(api, "/api/worker/display")).toEqual([{ alias: "pi", plan: "p1", choice: "set-up" }]));
  });

  it("reads the workers once when a run ends, however slow that is, and shows the end after it", async () => {
    const api = fake(pi());
    api.displayRuns.pi = { choice: "set-up", phase: "running", runs: [] };
    await openPi();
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
    expect(await within(s).findByText(/^Its browser is open\./)).toBeVisible();
    expect(gets(api, "/api/workers")).toBe(before + 1);
  });

  it("keeps saying why a Cancel was refused until the operator acts again, but a failed read only until one works", async () => {
    const api = fake(pi());
    api.displayRuns.pi = { choice: "set-up", phase: "running", runs: [] };
    await openPi();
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
    await openPi();
    expect(await within(await section()).findByRole("alert")).toHaveTextContent("the change to the wall display was canceled");
  });

  it("is removed on a second click, after its commands were shown", async () => {
    const api = fake(pi({ wallDisplay: "set-up" }));
    await openPi();
    const s = await section();
    fireEvent.click(within(s).getByRole("button", { name: /^Remove/ }));
    const ask = await within(s).findByRole("group", { name: "Remove the wall display from pi" });
    expect(posts(api, "/api/worker/display")).toEqual([]);
    fireEvent.click(within(ask).getByRole("button", { name: "Run these commands" }));
    await waitFor(() => expect(posts(api, "/api/worker/display")).toEqual([{ alias: "pi", plan: "remove", choice: "remove" }]));
    setTo(api, undefined);
    api.displayRuns.pi = { ...api.displayRuns.pi!, phase: "done" };
    expect(await within(s).findByRole("button", { name: /^Set up/ })).toBeVisible();
  });

  it("is offered to go first when its worker is removed, which works without it too", async () => {
    const api = fake(pi({ wallDisplay: "set-up" }));
    const row = await openPi();
    const press = () => fireEvent.click(within(within(row).getByRole("group", { name: "Controls for pi" })).getByRole("button", { name: "Remove" }));
    press();
    expect(within(row).queryByRole("alertdialog")).not.toBeInTheDocument(); // this question is the only one
    fireEvent.click(within(row).getByRole("button", { name: "Remove the wall display first" }));
    expect(await within(await section()).findByRole("group", { name: "Remove the wall display from pi" })).toBeVisible();
    expect(posts(api, "/api/worker/remove")).toEqual([]);
    // Asked for once: the section shown again after the setup checklist doesn't open it again.
    fireEvent.click(within(row).getByRole("button", { name: "Open the setup checklist" }));
    fireEvent.click(within(row).getByRole("button", { name: "Close the setup checklist" }));
    await within(await section()).findByText(/^Its browser is open/);
    expect(within(await section()).queryByRole("group", { name: "Remove the wall display from pi" })).not.toBeInTheDocument();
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

  it("is on no Mac, no cloud worker, and no remote device's page", async () => {
    for (const [w, canEdit] of [[pi({ readiness: { ...readiness, os: "darwin" } }), true], [pi({ cloud: true }), true], [pi(), false]] as const) {
      const api = fake(w);
      api.workers = { ...api.workers, canEdit };
      await openPi();
      expect(screen.queryByRole("region", { name: "Wall display on pi" })).not.toBeInTheDocument();
      cleanup();
    }
  });
});
