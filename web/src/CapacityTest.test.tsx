import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { CapacityTest, SetupStep, Worker } from "./api";
import { loginPoll } from "./SignIn";
import { state, worker, workers } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";

const GB = 1024 ** 3;
const readiness = { status: "ready", os: "linux", arch: "amd64", cpus: 8, memory: 16 * GB, checked: "2026-12-18T12:00:00Z" } as const;
const steps = (more: Partial<Record<SetupStep["step"], Partial<SetupStep>>> = {}): SetupStep[] =>
  (["connect", "repos", "tools", "github", "accounts", "capacity"] as const).map((step) => ({ step, state: "done", ...more[step] }));
const box = (more: Partial<Worker> = {}): Worker =>
  worker({ alias: "box", sessionsAtOnce: 1, implementersAtOnce: 5, setup: steps(), readiness, ...more });

const round = (copies: number, passed = true) => ({ copies, seconds: 60 + copies, memoryUsed: copies * GB, memoryTotal: 16 * GB, passed });
const ended = (more: Partial<CapacityTest>): CapacityTest => ({ phase: "done", repo: "acme/web", command: "make test", rounds: [], ...more });

function fake(w: Worker, test?: CapacityTest) {
  const api = installFakeApi(state({ accounts: [] }));
  api.workers = workers({
    workers: [w],
    repos: [
      { name: "acme/mac-only", whereJobsRun: "mac" },
      { name: "acme/web", whereJobsRun: "workers-first" },
    ],
  });
  api.readiness.box = readiness;
  if (test) api.capacity.box = test;
  return api;
}

async function openBox() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/workers`);
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: /^box/ }));
  return screen.getByRole("listitem", { name: "box" });
}

const posts = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "POST" && c.path === path).map((c) => c.body);
const section = () => screen.findByRole("region", { name: "Capacity test on box" });

beforeEach(() => {
  window.localStorage.clear();
  loginPoll.ms = 10;
});

describe("Test capacity", () => {
  it("runs a repo's command, shows each number of copies as it goes, and saves what it suggests only on a click", async () => {
    const api = fake(box());
    await openBox();
    fireEvent.click(within(await section()).getByRole("button", { name: /^Test capacity/ }));
    const form = await screen.findByRole("form", { name: "Test the capacity of box" });
    expect(form).toHaveTextContent("Optional.");
    expect(form).toHaveTextContent("takes none until it ends");
    // Only repos whose jobs may run on workers.
    expect(within(form).getAllByRole("option").map((o) => o.textContent)).toEqual(["acme/web"]);
    fireEvent.change(within(form).getByLabelText("Build or test command"), { target: { value: "make test" } });
    fireEvent.click(within(form).getByRole("button", { name: "Start the test" }));
    expect(await screen.findByText("Cloning acme/web on box…")).toBeVisible();
    expect(posts(api, "/api/worker/capacity")).toEqual([{ alias: "box", repo: "acme/web", command: "make test" }]);

    api.capacity.box = { phase: "running", rounds: [round(1), { ...round(2, false), seconds: 5.25 }] };
    expect(await screen.findByText("Running 2 copies at once…")).toBeVisible();
    const rows = () => within(screen.getByRole("table")).getAllByRole("row").slice(1).map((r) => Array.from(r.children).map((c) => c.textContent));
    expect(rows()).toEqual([
      ["1", "1 min 1 s", "1.0 GB of 16 GB", "Passed"],
      ["2", "5.3 s", "2.0 GB of 16 GB", "Running"],
    ]);

    api.capacity.box = ended({ rounds: [round(1), round(2), round(3, false)], stopped: "memory", suggested: { sessions: 1, implementers: 2 } });
    expect(await screen.findByText("It stopped at 3 copies: too little memory was left available.")).toBeVisible();
    expect(rows()[2]![3]).toBe("Stopped");
    expect(await section()).toHaveTextContent("The test suggests 1 session, 2 implementers at once.");
    expect(posts(api, "/api/worker")).toEqual([]);
    fireEvent.click(screen.getByRole("button", { name: "Use these numbers" }));
    await waitFor(() => expect(screen.queryByText(/The test suggests/)).not.toBeInTheDocument());
    expect(posts(api, "/api/worker")).toEqual([{ alias: "box", sessionsAtOnce: 1, implementersAtOnce: 2 }]);
    expect(screen.getByLabelText("Implementers at once for box")).toHaveValue(2);
  });

  it("ignores a suggestion with nothing saved", async () => {
    const api = fake(box(), ended({ rounds: [round(1)], stopped: "slow", suggested: { sessions: 1, implementers: 1 } }));
    await openBox();
    fireEvent.click(await screen.findByRole("button", { name: "Ignore" }));
    await waitFor(() => expect(screen.queryByText(/The test suggests/)).not.toBeInTheDocument());
    expect(posts(api, "/api/worker/capacity/dismiss")).toEqual([{ alias: "box" }]);
    expect(posts(api, "/api/worker")).toEqual([]);
    expect(within(await section()).getByRole("button", { name: /^Test capacity/ })).toHaveFocus();
  });

  it("shows the output of a command that fails, and blames memory for neither way it can", async () => {
    fake(box(), ended({ stopped: "failed", exitCode: 2, output: "no rule to make target\n" }));
    await openBox();
    expect(await screen.findByText("The command fails on its own on box, with exit code 2, so nothing is suggested.")).toBeVisible();
    expect(screen.getByLabelText("Output")).toHaveTextContent("no rule to make target");
    expect(screen.queryByRole("button", { name: "Use these numbers" })).not.toBeInTheDocument();
    cleanup();

    fake(box(), ended({ stopped: "failed", exitCode: 1, output: "address in use", rounds: [round(1), round(2, false)], suggested: { sessions: 1, implementers: 1 } }));
    await openBox();
    const said = await screen.findByText(/^The command failed only with 2 copies at once, and passed with 1 copy\./);
    expect(said).not.toHaveTextContent(/memory/i);
    expect(screen.getByLabelText("Output")).toHaveTextContent("address in use");
    expect(screen.getByRole("button", { name: "Use these numbers" })).toBeVisible();
    cleanup();

    fake(box(), ended({ stopped: "failed", exitCode: 137, rounds: [round(1), round(2, false)], suggested: { sessions: 1, implementers: 1 } }));
    await openBox();
    expect(await screen.findByText(/^A copy was killed, with exit code 137, at 2 copies at once\. box may have run out of memory/)).toBeVisible();
  });

  it("cancels a test, taken on again when Settings opens", async () => {
    const api = fake(box(), { phase: "warming", repo: "acme/web", rounds: [] });
    await openBox();
    expect(await screen.findByText("Running the command once first, which isn't counted…")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Cancel the test" }));
    expect(await screen.findByText("The test was canceled.")).toBeVisible();
    expect(posts(api, "/api/worker/capacity/cancel")).toEqual([{ alias: "box" }]);
  });

  it("says why the server refused one, and that a repo or a sign-in is missing", async () => {
    const api = fake(box());
    api.workerRefusal = refusals.capacityTestInUse;
    await openBox();
    fireEvent.click(within(await section()).getByRole("button", { name: /^Test capacity/ }));
    fireEvent.change(screen.getByLabelText("Build or test command"), { target: { value: "make" } });
    fireEvent.click(screen.getByRole("button", { name: "Start the test" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("worker box is in use");
    cleanup();

    fake(box({ setup: steps({ github: { state: "needs-you" } }) }));
    await openBox();
    fireEvent.click(within(await section()).getByRole("button", { name: /^Test capacity/ }));
    expect(await section()).toHaveTextContent("isn't signed in to GitHub there yet");
    expect(screen.queryByRole("button", { name: "Start the test" })).not.toBeInTheDocument();
  });

  it("is in the setup's Capacity step, and offered on no cloud worker or Fly Sprite", async () => {
    fake(box({ settingUp: true, canFinish: true, setup: steps() }));
    let row = await openBox();
    const step = within(row).getByRole("listitem", { name: "Capacity" });
    fireEvent.click(within(step).getByRole("button", { name: /^Capacity/ }));
    expect(within(step).getByRole("button", { name: /^Test capacity/ })).toBeVisible();
    expect(within(row).getByRole("button", { name: "Finish" })).toBeVisible(); // it can be skipped
    for (const more of [{ cloud: true }, { readiness: { ...readiness, sprite: true } }]) {
      cleanup();
      const api = fake(box(more));
      row = await openBox();
      expect(within(row).getByLabelText("Sessions at once for box")).toBeVisible();
      expect(within(row).queryByRole("button", { name: /^Test capacity/ })).not.toBeInTheDocument();
      expect(api.calls.filter((c) => c.path.startsWith("/api/worker/capacity"))).toEqual([]);
    }
  });
});
