import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo as repoOf } from "./test/builders";

const repo: RepoState = repoOf("acme/widgets", {
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  auto: false,
  sessionsAtOnce: 2,
  slotsHeld: 1,
  pauses: [],
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

async function panel() {
  return screen.findByRole("region", { name: "acme/widgets" });
}

describe("Auto", () => {
  it("shows a repo's Auto switch, off, with its sessions at once and the slots in use", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByRole("checkbox", { name: "Auto" })).not.toBeChecked();
    expect(
      within(p).getByText("1 of 2 sessions at once in use"),
    ).toBeInTheDocument();
  });

  it("turns Auto on and off", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("checkbox", { name: "Auto" }));
    expect(
      await within(p).findByRole("checkbox", { name: "Auto" }),
    ).toBeChecked();
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/auto",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", on: true },
    });
    await screen.findByRole("checkbox", { name: "Auto", checked: true });
    fireEvent.click(within(p).getByRole("checkbox", { name: "Auto" }));
    expect(
      await within(p).findByRole("checkbox", { name: "Auto", checked: false }),
    ).toBeInTheDocument();
  });

  it("shows a failed-jobs pause as a warning icon with Resume Auto beside it, which lifts the pause", async () => {
    const api = installFakeApi({
      repos: [
        {
          ...repo,
          auto: true,
          pauses: [
            {
              kind: "failed-jobs",
              reason: "2 failed jobs in a row: widgets-spec-3 (sign-in check)",
              since: "2026-12-17T12:00:00Z",
            },
          ],
        },
      ],
    });
    openLink();
    render(<App />);
    const p = await panel();
    // The pause is a live region, so it is announced; its icon is named with the reason.
    const status = within(p).getByRole("status");
    expect(
      within(status).getByRole("button", {
        name: "Auto paused: 2 failed jobs in a row: widgets-spec-3 (sign-in check)",
      }),
    ).toBeInTheDocument();
    expect(within(p).queryByText(/2 failed jobs in a row/)).not.toBeInTheDocument();
    fireEvent.click(within(p).getByRole("button", { name: "Resume Auto" }));
    await screen.findByText("1 of 2 sessions at once in use");
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/auto",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", on: true },
    });
    await waitFor(() =>
      expect(within(p).queryByRole("button", { name: /Auto paused/ })).not.toBeInTheDocument(),
    );
  });
});

describe("an Auto pause's icon", () => {
  const capped =
    "the default account's weekly window is at 72% (the cap is 70%; it resets Dec 19 14:00)";
  const paused = (pauses: RepoState["pauses"]) => {
    installFakeApi({ repos: [{ ...repo, auto: true, pauses }] });
    openLink();
    render(<App />);
  };
  const icon = async () =>
    within(await panel()).getByRole("button", { name: /^Auto paused: / });

  it("shows only the icon on the Auto row for a usage-cap pause: the reason waits for hover, focus or a tap", async () => {
    paused([{ kind: "usage-cap", reason: capped, since: "2026-12-17T12:00:00Z" }]);
    const i = await icon();
    expect(i).toHaveAccessibleName(`Auto paused: ${capped}`);
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    expect(within(await panel()).queryByText(/weekly window/)).not.toBeInTheDocument();
    expect(within(await panel()).queryByRole("button", { name: "Resume Auto" })).not.toBeInTheDocument();
  });

  it("opens on hover and closes when the pointer leaves", async () => {
    paused([{ kind: "usage-cap", reason: capped, since: "2026-12-17T12:00:00Z" }]);
    const i = await icon();
    fireEvent.pointerEnter(i);
    expect(screen.getByRole("tooltip")).toHaveTextContent(`Auto paused: ${capped}`);
    fireEvent.pointerLeave(i);
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
  });

  it("opens on keyboard focus with every pause's reason, and Escape closes it", async () => {
    paused([
      { kind: "usage-cap", reason: capped, since: "2026-12-17T12:00:00Z" },
      { kind: "login", reason: "the work account's login ended", since: "2026-12-17T12:00:00Z" },
    ]);
    const i = await icon();
    expect(i).toHaveAccessibleName(`Auto paused: ${capped}; the work account's login ended`);
    fireEvent.focus(i);
    const tip = screen.getByRole("tooltip");
    expect(tip).toHaveTextContent(`Auto paused: ${capped}`);
    expect(tip).toHaveTextContent("Auto paused: the work account's login ended");
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
  });

  it("toggles on a tap, and a tap elsewhere closes it", async () => {
    paused([{ kind: "usage-cap", reason: capped, since: "2026-12-17T12:00:00Z" }]);
    const i = await icon();
    fireEvent.click(i);
    expect(screen.getByRole("tooltip")).toHaveTextContent(`Auto paused: ${capped}`);
    fireEvent.click(i);
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    fireEvent.click(i);
    fireEvent.pointerDown(document.body);
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
  });
});

describe("the global Pause", () => {
  const pausedHover =
    "Paused: nothing starts by itself. Running jobs carry on. Resume starting.";

  it("is a Pause icon whose hover says what it does, with no Paused tag", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const header = screen.getByRole("banner");
    const pause = await within(header).findByRole("button", {
      name: "Pause all starting",
    });
    expect(pause).toHaveClass("icon-button");
    expect(pause).toHaveAttribute(
      "title",
      "Pause all starting: nothing new starts by itself, in any repo. Running jobs carry on.",
    );
    expect(pause.querySelector("svg[aria-hidden='true']")).not.toBeNull();
    expect(pause).toHaveTextContent("");
    expect(within(header).queryByText("Paused")).not.toBeInTheDocument();
  });

  it("pauses all starting, shows a Play icon and the Paused tag, and resumes", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const header = screen.getByRole("banner");
    fireEvent.click(
      await within(header).findByRole("button", { name: "Pause all starting" }),
    );
    const resume = await within(header).findByRole("button", {
      name: "Resume starting",
    });
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/pause",
      token: FAKE_TOKEN,
      body: { on: true },
    });
    expect(resume).toHaveClass("icon-button");
    expect(resume).toHaveAttribute("title", pausedHover);
    expect(resume.querySelector("svg[aria-hidden='true']")).not.toBeNull();
    const tag = within(header).getByText("Paused");
    expect(tag).toHaveAttribute("role", "status");
    expect(tag).toHaveClass("paused-tag");

    fireEvent.click(resume);
    expect(
      await within(header).findByRole("button", { name: "Pause all starting" }),
    ).toBeInTheDocument();
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/pause",
      token: FAKE_TOKEN,
      body: { on: false },
    });
    expect(within(header).queryByText("Paused")).not.toBeInTheDocument();
    expect(
      within(header).queryByRole("button", { name: "Resume starting" }),
    ).not.toBeInTheDocument();
  });
});

describe("the memory pause", () => {
  const line =
    "Auto paused: the Mac's memory pressure is critical. Running jobs carry on.";

  it("says so once, in the header, while it is on, and not under each repo", async () => {
    installFakeApi({
      repos: [
        { ...repo, auto: true },
        { ...repo, name: "acme/gadgets", auto: true },
      ],
      memoryPaused: true,
    });
    openLink();
    render(<App />);
    const header = screen.getByRole("banner");
    expect(await within(header).findByText(line)).toBeInTheDocument();
    expect(screen.getAllByText(/memory pressure is critical/)).toHaveLength(1);
    expect(within(await panel()).queryByText(/memory/)).not.toBeInTheDocument();
    // Pause all starting still works beside it.
    expect(
      within(header).getByRole("button", { name: "Pause all starting" }),
    ).toBeInTheDocument();
  });

  it("names the machines it is on while the others carry on", async () => {
    installFakeApi({
      repos: [{ ...repo, auto: true }],
      memoryPaused: false,
      memoryPausedOn: ["", "cf-linux"],
    });
    openLink();
    render(<App />);
    const header = screen.getByRole("banner");
    expect(
      await within(header).findByText(
        "Auto places nothing new on the Mac and cf-linux: their memory pressure is critical. Jobs go to the other machines; running jobs carry on.",
      ),
    ).toBeInTheDocument();
  });

  it("says so for one worker", async () => {
    installFakeApi({
      repos: [{ ...repo, auto: true }],
      memoryPaused: false,
      memoryPausedOn: ["cf-linux"],
    });
    openLink();
    render(<App />);
    expect(
      await within(screen.getByRole("banner")).findByText(
        "Auto places nothing new on cf-linux: its memory pressure is critical. Jobs go to the other machines; running jobs carry on.",
      ),
    ).toBeInTheDocument();
  });

  it("says every machine when the workers are paused too", async () => {
    installFakeApi({
      repos: [{ ...repo, auto: true }],
      memoryPaused: true,
      memoryPausedOn: ["", "cf-linux"],
    });
    openLink();
    render(<App />);
    expect(
      await within(screen.getByRole("banner")).findByText(
        "Auto paused: every machine's memory pressure is critical. Running jobs carry on.",
      ),
    ).toBeInTheDocument();
  });

  it("says nothing while it is off", async () => {
    installFakeApi({ repos: [{ ...repo, auto: true }], memoryPaused: false });
    openLink();
    render(<App />);
    await panel();
    expect(
      screen.queryByText(/memory pressure is critical/),
    ).not.toBeInTheDocument();
  });
});

describe("the estimate", () => {
  // Local times, so the clock reads the same in any time zone.
  const now = new Date(2026, 11, 17, 13, 30);
  const at = (day: number, h: number, m: number) =>
    new Date(2026, 11, day, h, m).toISOString();
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(now);
  });
  afterEach(() => vi.useRealTimers());

  async function line(est: RepoState["estimate"]) {
    installFakeApi({ repos: [{ ...repo, auto: true, estimate: est }] });
    openLink();
    render(<App />);
    return within(await panel()).getByTestId("estimate");
  }

  it("shows the rate and the finish, and the held issues left out of it", async () => {
    const l = await line({
      rate: 4.24,
      workLeft: 9,
      held: 2,
      finish: at(17, 15, 40),
    });
    expect(l).toHaveTextContent(
      "4.2 issues/h · ~3:40 PM (in 2h 10m) · +2 held",
    );
  });

  it("adds the date to a finish that isn't today", async () => {
    const l = await line({
      rate: 1,
      workLeft: 20,
      held: 0,
      finish: at(18, 9, 5),
    });
    expect(l).toHaveTextContent("1.0 issues/h · ~Dec 18, 9:05 AM (in 19h 35m)");
    expect(l).not.toHaveTextContent("held");
  });

  it("waits for the first merge", async () => {
    const l = await line({ workLeft: 3, held: 1, why: "not-yet" });
    expect(l).toHaveTextContent("estimate after first merge · +1 held");
    expect(l).not.toHaveTextContent("issues/h");
  });

  it("keeps the rate while paused, and when the queue is empty", async () => {
    expect(
      await line({ rate: 3, workLeft: 3, held: 0, why: "paused" }),
    ).toHaveTextContent("3.0 issues/h · paused");
    cleanup();
    expect(
      await line({ rate: 3, workLeft: 0, held: 0, why: "queue-empty" }),
    ).toHaveTextContent("3.0 issues/h · queue empty");
  });

  it("shows nothing with Auto off when the server sends no estimate", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    expect(
      within(await panel()).queryByTestId("estimate"),
    ).not.toBeInTheDocument();
  });

  async function autoOffLine(est: RepoState["estimate"]) {
    installFakeApi({ repos: [{ ...repo, auto: false, estimate: est }] });
    openLink();
    render(<App />);
    return within(await panel()).getByTestId("estimate");
  }

  it("shows the typical job length over the running jobs with Auto off", async () => {
    const l = await autoOffLine({
      autoOff: true,
      jobLength: 55 * 60,
      workLeft: 2,
      held: 0,
      finish: at(17, 14, 8),
    });
    expect(l).toHaveTextContent(
      /^Auto off · jobs take ~55m · running jobs ~2:08 PM \(in 38m\)$/,
    );
  });

  it("shows a job length of an hour or more in hours and minutes", async () => {
    const l = await autoOffLine({
      autoOff: true,
      jobLength: 65 * 60 + 20,
      workLeft: 1,
      held: 0,
      finish: at(17, 14, 40),
    });
    expect(l).toHaveTextContent(/^Auto off · jobs take ~1h 5m · running jobs/);
    expect(l).not.toHaveTextContent("issues/h");
  });

  it("says why there is no finish with Auto off", async () => {
    expect(
      await autoOffLine({
        autoOff: true,
        workLeft: 2,
        held: 0,
        why: "no-history",
      }),
    ).toHaveTextContent(/^Auto off · no merged job yet$/);
    cleanup();
    expect(
      await autoOffLine({
        autoOff: true,
        jobLength: 30 * 60,
        workLeft: 0,
        held: 0,
        why: "no-jobs",
      }),
    ).toHaveTextContent(/^Auto off · jobs take ~30m · no jobs running$/);
  });

  it("counts Auto-off repos apart in the global line, which shows with every repo's Auto off", async () => {
    installFakeApi({
      repos: [repo],
      estimate: {
        rate: 2.5,
        finish: at(17, 16, 30),
        paused: 0,
        notEstimated: 0,
        autoOff: 1,
      },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      /^All repos: 2\.5 issues\/h · ~4:30 PM \(in 3h 0m\) · \+1 repo Auto off$/,
    );
    cleanup();
    installFakeApi({
      repos: [repo],
      estimate: { finish: at(17, 16, 30), paused: 0, notEstimated: 0, autoOff: 2 },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      /^All repos: ~4:30 PM \(in 3h 0m\) · \+2 repos Auto off$/,
    );
    cleanup();
    installFakeApi({
      repos: [repo],
      estimate: { paused: 0, notEstimated: 0, autoOff: 2, why: "no-jobs" },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      /^All repos: no jobs running · \+2 repos Auto off$/,
    );
  });

  it("sums the repos near the global Pause, and counts those not yet estimated", async () => {
    installFakeApi({
      repos: [repo],
      estimate: { rate: 6, finish: at(17, 16, 30), paused: 0, autoOff: 0, notEstimated: 1 },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      "All repos: 6.0 issues/h · ~4:30 PM (in 3h 0m) · +1 repo not yet estimated",
    );
  });

  it("says paused globally, and not yet when no repo has a rate", async () => {
    installFakeApi({
      repos: [repo],
      paused: true,
      estimate: { rate: 6, paused: 0, autoOff: 0, notEstimated: 2, why: "paused" },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      "All repos: 6.0 issues/h · paused · +2 repos not yet estimated",
    );
    cleanup();
    installFakeApi({
      repos: [repo],
      estimate: { paused: 0, autoOff: 0, notEstimated: 1, why: "not-yet" },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      /^All repos: estimate after first merge$/,
    );
  });

  it("counts repos paused by their own pauses, and finishes with the others", async () => {
    installFakeApi({
      repos: [repo],
      estimate: { rate: 6, finish: at(17, 16, 30), autoOff: 0, notEstimated: 0, paused: 1 },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      /^All repos: 6\.0 issues\/h · ~4:30 PM \(in 3h 0m\) · \+1 repo paused$/,
    );
    cleanup();
    installFakeApi({
      repos: [repo],
      estimate: { rate: 6, autoOff: 0, notEstimated: 0, paused: 2 },
    });
    openLink();
    render(<App />);
    expect(await screen.findByTestId("global-estimate")).toHaveTextContent(
      /^All repos: 6\.0 issues\/h · \+2 repos paused$/,
    );
  });

  it("shows no global line when no repo has Auto on", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    await panel();
    expect(screen.queryByTestId("global-estimate")).not.toBeInTheDocument();
  });
});
