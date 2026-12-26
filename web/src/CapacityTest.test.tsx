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
const ended = (more: Partial<CapacityTest>): CapacityTest => ({ phase: "done", rounds: [], ...more });

function fake(w: Worker, test?: CapacityTest) {
  const api = installFakeApi(state({ accounts: [] }));
  api.workers = workers({ workers: [w] });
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
  it("starts with one click and nothing to enter, with no repo or GitHub sign-in, shows each number of copies as it goes, and saves what it suggests only on a click", async () => {
    const api = fake(box({ setup: steps({ github: { state: "needs-you" } }) }));
    await openBox();
    expect(await section()).toHaveTextContent("Optional.");
    expect(await section()).toHaveTextContent("takes none until it ends");
    expect(within(await section()).queryByRole("textbox")).not.toBeInTheDocument();
    fireEvent.click(within(await section()).getByRole("button", { name: "Test capacity" }));
    expect(await screen.findByText("Running 1 copy at once…")).toBeVisible();
    expect(posts(api, "/api/worker/capacity")).toEqual([{ alias: "box" }]);

    api.capacity.box = { phase: "running", rounds: [round(1), { ...round(2, false), seconds: 5.25 }] };
    expect(await screen.findByText("Running 2 copies at once…")).toBeVisible();
    const rows = () => within(screen.getByRole("table")).getAllByRole("row").slice(1).map((r) => Array.from(r.children).map((c) => c.textContent));
    expect(rows()).toEqual([
      ["1", "1 min 1 s", "1.0 GB of 16 GB", "Passed"],
      ["2", "5.3 s", "2.0 GB of 16 GB", "Running"],
    ]);

    api.capacity.box = ended({ rounds: [round(1), round(2)], notStarted: 3, stopped: "memory", suggested: { sessions: 1, implementers: 2 } });
    expect(await screen.findByText(/^box keeps up with 2 copies at once, each as busy as one implementer\. It stopped before 3 copies: they wouldn't have fit/)).toBeVisible();
    expect(rows()).toHaveLength(2);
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

  it("shows the output of a copy that fails, and blames neither memory nor the operator's repo", async () => {
    fake(box(), ended({ stopped: "failed", exitCode: 2, output: "no space left on device\n", rounds: [round(1, false)] }));
    await openBox();
    expect(await screen.findByText("The test's own workload failed on box, with exit code 2, so nothing is suggested. Its output says why.")).toBeVisible();
    expect(screen.getByLabelText("Output")).toHaveTextContent("no space left on device");
    expect(screen.queryByRole("button", { name: "Use these numbers" })).not.toBeInTheDocument();
    cleanup();

    fake(box(), ended({ stopped: "failed", exitCode: 1, output: "no space left on device", rounds: [round(10), round(12), round(15, false)], suggested: { sessions: 4, implementers: 3 } }));
    await openBox();
    const said = await screen.findByText(/^box keeps up with 12 copies at once.* It stopped at 15 copies: one of them failed\./);
    expect(said).not.toHaveTextContent(/memory|port|command/i);
    expect(screen.getByLabelText("Output")).toHaveTextContent("no space left on device");
    expect(screen.getByRole("button", { name: "Use these numbers" })).toBeVisible();
    cleanup();

    fake(box(), ended({ stopped: "failed", exitCode: 137, rounds: [round(1), round(2, false)], suggested: { sessions: 1, implementers: 1 } }));
    await openBox();
    expect(await screen.findByText(/A copy was killed, with exit code 137, at 2 copies at once\. box may have run out of memory/)).toBeVisible();
  });

  it("says in plain words why it ended, whatever ended it", async () => {
    const numbers = { sessions: 1, implementers: 2 };
    const two = [round(1), round(2)];
    for (const [test, said] of [
      [{ rounds: [...two, round(3, false)], stopped: "slow", suggested: numbers }, "box keeps up with 2 copies at once, each as busy as one implementer. It stopped at 3 copies: they took over 1.5 times as long as one alone."],
      [{ rounds: [...two, round(3, false)], stopped: "time", suggested: numbers }, "box keeps up with 2 copies at once, each as busy as one implementer. It ended at its time limit of 10 minutes, so box may manage more."],
      [{ rounds: [round(1)], notStarted: 2, stopped: "pressure", suggested: numbers }, "box keeps up with 1 copy, as busy as one implementer. It stopped before 2 copies: box came under memory pressure."],
      [{ notStarted: 1, stopped: "memory" }, "box has too little memory available for even one copy beside a session, so nothing is suggested."],
    ] as const) {
      fake(box(), ended(test as Partial<CapacityTest>));
      await openBox();
      expect(await screen.findByText(said)).toBeVisible();
      cleanup();
    }
  });

  it("cancels a test, taken on again when Settings opens", async () => {
    const api = fake(box(), { phase: "running", rounds: [] });
    await openBox();
    expect(await screen.findByText("Running 1 copy at once…")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Cancel the test" }));
    expect(await screen.findByText("The test was canceled.")).toBeVisible();
    expect(posts(api, "/api/worker/capacity/cancel")).toEqual([{ alias: "box" }]);
  });

  it("says why the server refused one", async () => {
    const api = fake(box());
    api.workerRefusal = refusals.capacityTestInUse;
    await openBox();
    fireEvent.click(within(await section()).getByRole("button", { name: "Test capacity" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("worker box is in use");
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
