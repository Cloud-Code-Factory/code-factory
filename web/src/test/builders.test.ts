import { describe, expect, it } from "vitest";
import { account, job, passkey, remote, repo, state, terminal, worker, workerMachine } from "./builders";

describe("the test builders", () => {
  it("build a working job whose number and name follow from its id", () => {
    expect(job()).toEqual({
      id: "j1",
      repo: "acme/widgets",
      kind: "spec",
      numbers: [1],
      name: "widgets-spec-1",
      title: "widgets-spec-1",
      account: "",
      status: "working",
      failed: false,
      live: true,
      waitsOnYou: false,
      canMerge: false,
      canResume: false,
      started: "2026-12-17T12:00:00Z",
    });
    expect(job({ id: "j7", repo: "acme/gears", kind: "issues" })).toMatchObject({ numbers: [7], name: "gears-issues-7" });
  });

  it("build a job that ended, failed or waits on you from its status and waiting, unless told otherwise", () => {
    expect(job({ status: "failed" })).toMatchObject({ failed: true, live: false });
    expect(job({ status: "merged" })).toMatchObject({ failed: false, live: false });
    expect(job({ status: "stopped", live: true })).toMatchObject({ live: true });
    expect(job({ waiting: "a permission prompt" }).waitsOnYou).toBe(true);
  });

  it("build a repo, a state, an account and a terminal with the overrides given", () => {
    expect(repo("acme/gears", { auto: true })).toMatchObject({ name: "acme/gears", folder: "/code/gears", auto: true, queue: [] });
    expect(state({ repos: [repo("acme/widgets")] })).toMatchObject({ jobs: [], needsYou: [], unknownWindows: [], repos: [{ name: "acme/widgets" }] });
    expect(account({ name: "work" })).toMatchObject({ name: "work", loggedIn: true, usageCap: 70 });
    expect(terminal({ id: "t3", kind: "claude" }).name).toBe("widgets-claude-t3");
  });

  it("fill in every field the server always sends, as it sends them when there is nothing to say", () => {
    expect(repo("acme/widgets")).toMatchObject({
      sessionsAtOnce: 1, issuesPerGroup: 5, onlyAssignedToMe: false, skipLabels: [], merge: "ask", autoRunsOn: ["mac"], neverUseWorkers: true, workerTools: [], workerToolInstalls: {},
      labels: { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage", human: "ready-for-human", waiting: "waiting" },
      held: [], skipped: [], queueReading: false, missingLabels: [], triage: [], human: [], waiting: [], machines: [],
    });
    expect(state()).toMatchObject({
      config: { status: "loaded" }, terminals: [], paused: false, autoHeld: false, accounts: [], canChooseFolder: false,
      guideSeen: true, update: { newer: false, upgrade: { state: "idle" } }, remote: { internet: false, push: false },
    });
    expect(account()).toMatchObject({ name: "", loggedIn: true, usageCap: 70 });
    expect(remote({ level: "LAN" })).toEqual({ level: "LAN", cloudAvailable: true, remote: false, terminal: true, internet: false, push: false });
    expect(worker({ alias: "mini" })).toEqual({ alias: "mini", sessionsAtOnce: 1, implementersAtOnce: 5, jobs: [], setup: [] });
    expect(workerMachine()).toMatchObject({ worker: "gpu-box", sampled: "2026-12-17T12:00:00Z" });
    expect(passkey({ approved: false })).toMatchObject({ id: "pk1", approved: false, current: true, push: [] });
  });
});
