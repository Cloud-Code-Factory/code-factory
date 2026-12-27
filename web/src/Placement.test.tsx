import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Machine, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { jobRows } from "./test/views";
import { repo as repoOf } from "./test/builders";

// Placement: Start by hand's machine choice, and the repo's Where jobs run setting.

const repo: RepoState = repoOf("acme/widgets", {
  folder: "/code/widgets",
  account: "",
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  auto: false,
  sessionsAtOnce: 2,
  slotsHeld: 0,
  pauses: [],
  merge: "ask",
  whereJobsRun: "workers-first",
  machines: [
    { worker: "", sessionsAtOnce: 0, slotsHeld: 1 },
    { worker: "mini", sessionsAtOnce: 2, slotsHeld: 0, pick: true },
    { worker: "linux", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", menuWhy: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true },
  ],
});

const OFF = "this repo may not run on workers";

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

async function panel() {
  return screen.findByRole("region", { name: "acme/widgets" });
}

describe("Start by hand's machine", () => {
  it("defaults to Auto's pick, lists every machine, and says why one can't take the job", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const machine = within(await panel()).getByRole("combobox", { name: "By hand on" });
    expect(machine).toHaveDisplayValue("Auto's pick: mini");
    const options = within(machine).getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Auto's pick: mini", "The Mac", "mini", "linux: it is unreachable"]);
    expect(options[3]).toBeDisabled();
    expect(options[1]).not.toBeDisabled();
  });

  it("starts the job on the machine picked", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.change(within(p).getByRole("combobox", { name: "By hand on" }), { target: { value: "" } });
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "" } });
  });

  it("can be set back to Auto's pick, and picking a machine saves nothing", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    const machine = within(p).getByRole("combobox", { name: "By hand on" });
    fireEvent.change(machine, { target: { value: "" } });
    expect(machine).toHaveDisplayValue("The Mac");
    fireEvent.change(machine, { target: { value: "?" } });
    expect(machine).toHaveDisplayValue("Auto's pick: mini");
    expect(api.calls.filter((c) => c.method === "POST")).toEqual([]);
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    await jobRows();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "mini" } });
  });

  it("sits on a row with Shell and Claude", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    const row = within(p).getByRole("combobox", { name: "By hand on" }).closest("p")!;
    expect(row).toContainElement(within(p).getByRole("button", { name: "Open a shell in acme/widgets" }));
    expect(row).toContainElement(within(p).getByRole("button", { name: "Open Claude in acme/widgets" }));
    expect(within(p).queryByText("Open terminal:")).toBeNull();
  });

  it("starts on Auto's pick when left alone", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "mini" } });
  });

  it("offers no choice without workers", async () => {
    const api = installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", neverUseWorkers: true, machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).queryByRole("combobox", { name: "By hand on" })).toBeNull();
    expect(within(p).queryByRole("button", { name: "About By hand on" })).toBeNull();
    expect(within(p).queryByRole("combobox", { name: "Auto runs on" })).toBeNull();
    expect(within(p).getByText("Open terminal:")).toBeInTheDocument();
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3 } });
  });
});

describe("By hand on's ? icon", () => {
  const one =
    "Where a job you start runs, and where Shell, Claude, Start triage, Review and Review & fix open. " +
    "Auto doesn't follow it, and a machine you pick is kept until you reload the page. " +
    "The job uses the account's own sign-in on that machine.";

  async function icon() {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    return within(await panel()).getByRole("button", { name: "About By hand on" });
  }
  const closed = () => {
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    expect(screen.queryByText(/Where a job you start runs/)).not.toBeInTheDocument();
  };

  it("sits beside the menu and keeps the hint out of sight until it is opened", async () => {
    const i = await icon();
    const machine = within(await panel()).getByRole("combobox", { name: "By hand on" });
    expect(machine.closest("p")).toContainElement(i);
    expect(i).toHaveAttribute("aria-expanded", "false");
    closed();
  });

  it("opens on hover, tied to the button, and closes when the pointer leaves", async () => {
    const i = await icon();
    fireEvent.pointerEnter(i);
    expect(screen.getByRole("tooltip").textContent).toBe(one);
    expect(i).toHaveAccessibleDescription(one);
    expect(i).toHaveAttribute("aria-expanded", "true");
    fireEvent.pointerLeave(i);
    closed();
  });

  it("opens on keyboard focus, and blur or Escape closes it", async () => {
    const i = await icon();
    fireEvent.focus(i);
    expect(screen.getByRole("tooltip")).toBeInTheDocument();
    fireEvent.blur(i);
    closed();
    fireEvent.focus(i);
    expect(screen.getByRole("tooltip")).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });
    closed();
  });

  it("toggles on a tap, and a press outside closes it", async () => {
    const i = await icon();
    fireEvent.click(i);
    expect(screen.getByRole("tooltip")).toBeInTheDocument();
    fireEvent.click(i);
    closed();
    fireEvent.click(i);
    expect(screen.getByRole("tooltip")).toBeInTheDocument();
    fireEvent.pointerDown(document.body);
    closed();
  });
});

describe("Where jobs run", () => {
  it("is a setting of the repo, offered once there are workers", async () => {
    const off: RepoState = {
      ...repo,
      whereJobsRun: "mac",
      neverUseWorkers: true,
      machines: [
        { worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
        { worker: "mini", sessionsAtOnce: 2, slotsHeld: 0, why: OFF, menuWhy: OFF, startWhy: OFF, terminalWhy: OFF, menuDisabled: true },
      ],
    };
    const api = installFakeApi({ repos: [off] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const where = within(form).getByRole("combobox", { name: "Where jobs run" });
    expect(where).toHaveValue("mac");
    const never = within(form).getByRole("checkbox", { name: /^Never use workers/ });
    expect(never).toBeChecked();
    const why = " (Never use workers is on)";
    const options = () => within(where).getAllByRole("option") as HTMLOptionElement[];
    expect(options().map((o) => o.textContent)).toEqual(["The Mac only", `Workers first, then the Mac${why}`, `Workers only${why}`]);
    expect(options().map((o) => o.disabled)).toEqual([false, true, true]);
    fireEvent.click(never);
    expect(options().map((o) => o.textContent)).toEqual(["The Mac only", "Workers first, then the Mac", "Workers only"]);
    expect(options().map((o) => o.disabled)).toEqual([false, false, false]);
    fireEvent.change(where, { target: { value: "workers-only" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(api.calls).toContainEqual(
      expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ name: "acme/widgets", whereJobsRun: "workers-only", neverUseWorkers: false }) }),
    );
  });

  it("goes back to The Mac only when Never use workers is turned on", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.click(within(form).getByRole("checkbox", { name: /^Never use workers/ }));
    expect(within(form).getByRole("combobox", { name: "Where jobs run" })).toHaveValue("mac");
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.calls).toContainEqual(
      expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ whereJobsRun: "mac", neverUseWorkers: true }) }),
    ));
  });

  it("Never use workers keeps every worker out of By hand on, where no terminal opens either, and off the card's choices", async () => {
    installFakeApi({
      repos: [
        {
          ...repo,
          whereJobsRun: "mac",
          neverUseWorkers: true,
          machines: [
            { worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
            { worker: "mini", sessionsAtOnce: 2, slotsHeld: 0, why: OFF, menuWhy: OFF, startWhy: OFF, terminalWhy: OFF, menuDisabled: true },
          ],
        },
      ],
    });
    openLink();
    render(<App />);
    const machine = within(await panel()).getByRole("combobox", { name: "By hand on" });
    expect(machine).toHaveDisplayValue("Auto's pick: The Mac");
    const options = within(machine).getAllByRole("option");
    expect(options[1]).not.toBeDisabled();
    expect(options[2]).toBeDisabled();
    expect(options[2]).toHaveTextContent(`mini: ${OFF}`);
    const where = within(await panel()).getByRole("combobox", { name: "Auto runs on" });
    expect(within(where).getAllByRole("option").map((o) => (o as HTMLOptionElement).disabled)).toEqual([false, true, true]);
  });

  it("isn't offered without workers", async () => {
    installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", neverUseWorkers: true, machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("combobox", { name: "Where jobs run" })).toBeNull();
  });
});

describe("Auto's row on the card", () => {
  const mac: Machine = { worker: "", sessionsAtOnce: 0, slotsHeld: 0 };
  const mini: Machine = { worker: "mini", sessionsAtOnce: 1, slotsHeld: 0 };
  const full = "its 1 session at once is in use";
  const card = async (more: Partial<RepoState>) => {
    const api = installFakeApi({ repos: [{ ...repo, auto: true, ...more }] });
    openLink();
    render(<App />);
    return { api, p: await panel() };
  };

  it("shows Where jobs run and saves it, as the repo's settings then show", async () => {
    const { api, p } = await card({});
    const where = within(p).getByRole("combobox", { name: "Auto runs on" });
    expect(where).toHaveValue("workers-first");
    fireEvent.change(where, { target: { value: "workers-only" } });
    await waitFor(() => expect(where).not.toHaveAttribute("aria-busy"));
    expect(where).toHaveValue("workers-only");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/repo", token: FAKE_TOKEN, body: { name: "acme/widgets", whereJobsRun: "workers-only" } });
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).getByRole("combobox", { name: "Where jobs run" })).toHaveValue("workers-only");
  });

  it("goes back to the saved choice when the server refuses the new one", async () => {
    const { api, p } = await card({});
    api.repoRefusal = refusals.editRepoNeverUseWorkers;
    const where = within(p).getByRole("combobox", { name: "Auto runs on" });
    fireEvent.change(where, { target: { value: "mac" } });
    await waitFor(() => expect(where).not.toHaveAttribute("aria-busy"));
    expect(where).toHaveValue("workers-first");
  });

  it.each<[string, Partial<RepoState>, string]>([
    ["its pick", { machines: [mac, { ...mini, pick: true }] }, "next job: mini"],
    ["the Mac, and why no worker", { machines: [{ ...mac, pick: true }, { ...mini, why: full }] }, `next job: The Mac (mini: ${full})`],
    ["the Mac alone, on The Mac only", { whereJobsRun: "mac", machines: [{ ...mac, pick: true }, { ...mini, why: "Auto starts this repo's jobs on the Mac only" }] }, "next job: The Mac"],
    [
      "that none can, with each one's why",
      { machines: [{ ...mac, why: "its memory pressure is critical" }, { ...mini, why: full }] },
      `next job: no machine can take it (The Mac: its memory pressure is critical; mini: ${full})`,
    ],
    [
      "only the Mac's why, on The Mac only",
      { whereJobsRun: "mac", machines: [{ ...mac, why: "its memory pressure is critical" }, { ...mini, why: full }] },
      "next job: no machine can take it (The Mac: its memory pressure is critical)",
    ],
  ])("says where Auto's next job would go: %s", async (_, more, want) => {
    const { p } = await card(more);
    expect(within(p).getByText(/^next job/)).toHaveTextContent(new RegExp(`^${want.replace(/[()]/g, "\\$&")}$`));
  });

  it.each<[string, Partial<RepoState>]>([
    ["with Auto off", { auto: false }],
    ["without workers", { machines: [{ ...mac, pick: true }] }],
    ["while Waiting for a worker says it", { whereJobsRun: "workers-only", machines: [mac, { ...mini, why: full }], waitingForWorker: "Waiting for a worker: mini" }],
    [
      "while Waiting for a worker says the pick refused its start",
      { whereJobsRun: "workers-only", machines: [mac, { ...mini, pick: true }], waitingForWorker: "Waiting for a worker: mini can't reach GitHub" },
    ],
  ])("says nothing of the next job %s", async (_, more) => {
    const { p } = await card(more);
    expect(within(p).queryByText(/next job/)).toBeNull();
  });

  it("follows the pick for by hand's default, not the machine picked by hand", async () => {
    const { p } = await card({ machines: [mac, { ...mini, pick: true }] });
    fireEvent.change(within(p).getByRole("combobox", { name: "By hand on" }), { target: { value: "" } });
    expect(within(p).getByText("next job: mini")).toBeInTheDocument();
  });

  it("lets a worker be picked by hand on The Mac only, with Never use workers off", async () => {
    const { api, p } = await card({
      whereJobsRun: "mac",
      neverUseWorkers: false,
      machines: [{ ...mac, pick: true }, { ...mini, why: "Auto starts this repo's jobs on the Mac only" }],
    });
    const by = within(p).getByRole("combobox", { name: "By hand on" });
    expect(within(by).getAllByRole("option").map((o) => o.textContent)).toEqual(["Auto's pick: The Mac", "The Mac", "mini"]);
    fireEvent.change(by, { target: { value: "mini" } });
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    await jobRows();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "mini" } });
  });
});

describe("A repo on workers only", () => {
  const mac = { worker: "", sessionsAtOnce: 0, slotsHeld: 0, why: "Auto starts this repo's jobs on workers only" };
  const down = { worker: "linux", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", menuWhy: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true };
  const full = { worker: "mini", sessionsAtOnce: 1, slotsHeld: 1, why: "its 1 session at once is in use", menuWhy: "its 1 session at once is in use", startWhy: "its 1 session at once is in use" };
  const only = (more: Partial<RepoState>): RepoState => ({ ...repo, whereJobsRun: "workers-only", ...more });

  it("says its jobs wait for a worker, and shows a worker rather than the Mac; the Mac still starts one by hand", async () => {
    const waiting = "Waiting for a worker: linux is unreachable; mini's 1 session at once is in use";
    const api = installFakeApi({ repos: [only({ auto: true, machines: [mac, down, full], waitingForWorker: waiting })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByText(waiting)).toHaveAttribute("role", "status");
    const machine = within(p).getByRole("combobox", { name: "By hand on" });
    expect(machine).toHaveDisplayValue("Auto's pick: none now, so linux: it is unreachable");
    expect(within(p).getByRole("button", { name: "Start #3" })).toBeDisabled();
    expect(within(machine).getAllByRole("option")[1]).not.toBeDisabled();
    fireEvent.change(machine, { target: { value: "" } });
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "" } });
  });

  it("disables Start, with the reason, while its one worker is being set up", async () => {
    const why = "it is being set up: press Finish in Settings › Workers once it is ready";
    installFakeApi({ repos: [only({ machines: [mac, { worker: "box", sessionsAtOnce: 1, slotsHeld: 0, why, startWhy: why, terminalWhy: why, menuDisabled: true }] })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByRole("combobox", { name: "By hand on" })).toHaveDisplayValue("Auto's pick: none now, so box");
    const start = within(p).getByRole("button", { name: "Start #3" });
    expect(start).toBeDisabled();
    expect(start).toHaveAttribute("title", why);
  });

  it("with no workers, says nothing can start and starts by hand only once the Mac is picked", async () => {
    const api = installFakeApi({ repos: [only({ machines: [mac], waitingForWorker: "Nothing can start: there are no workers." })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByText(/^Nothing can start/)).toBeInTheDocument();
    const machine = within(p).getByRole("combobox", { name: "By hand on" });
    expect(machine).toHaveDisplayValue("No worker: terminals open on the Mac");
    const start = within(p).getByRole("button", { name: "Start #3" });
    expect(start).toBeDisabled();
    expect(start).toHaveAttribute("title", expect.stringContaining("pick The Mac under By hand on"));
    fireEvent.change(machine, { target: { value: "" } });
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "" } });
  });

  it("keeps its setting, still shown, once the last worker is removed", async () => {
    installFakeApi({ repos: [only({ machines: [mac] })] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).getByRole("combobox", { name: "Where jobs run" })).toHaveValue("workers-only");
  });
});

describe("the buttons of a repo's card on the machine picked", () => {
  const free = { worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true };
  const mini = { worker: "mini", sessionsAtOnce: 1, slotsHeld: 0 };

  // on is the card's Start and terminal buttons with m picked, or shown when the menu disables it.
  async function on(m: Machine, more: Partial<RepoState> = {}) {
    installFakeApi({
      repos: [
        {
          ...repo,
          whereJobsRun: "workers-only",
          machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, why: "Auto starts this repo's jobs on workers only" }, m],
          triage: [{ number: 9, title: "Newer bug" }],
          pullRequests: [{ number: 52, title: "Fix gears", author: "dana", branch: "gears" }],
          ...more,
        },
      ],
    });
    openLink();
    render(<App />);
    const p = within(await panel());
    fireEvent.click(p.getByRole("button", { name: "Triage (1)" }));
    fireEvent.click(p.getByRole("button", { name: "Open pull requests (1)" }));
    const named = (name: string) => p.getByRole("button", { name });
    return {
      machine: p.getByRole("combobox", { name: "By hand on" }),
      start: named("Start #3"),
      terminals: ["Open a shell in acme/widgets", "Open Claude in acme/widgets", "Start triage #9", "Review #52", "Review & fix #52"].map(named),
    };
  }

  it.each(["it is being set up: press Finish in Settings › Workers once it is ready", "it is running a capacity test, and takes jobs again once that ends"])(
    "disables them all, with the reason, where no terminal opens: %s",
    async (why) => {
      const { machine, start, terminals } = await on({ ...mini, why, startWhy: why, terminalWhy: why, menuDisabled: true });
      expect(machine).toHaveDisplayValue(/^Auto's pick: none now, so mini/);
      for (const b of [start, ...terminals]) {
        expect(b).toBeDisabled();
        expect(b).toHaveAttribute("title", why);
      }
    },
  );

  it("disables only Start on a worker last seen unreachable, which the menu shows but doesn't offer", async () => {
    const why = "it is unreachable";
    const { machine, start, terminals } = await on({ ...mini, why, menuWhy: why, startWhy: why, menuDisabled: true });
    expect(machine).toHaveDisplayValue(/^Auto's pick: none now, so mini/);
    expect(within(machine).getByRole("option", { name: `mini: ${why}` })).toBeDisabled();
    expect(start).toBeDisabled();
    expect(start).toHaveAttribute("title", why);
    for (const b of terminals) expect(b).toBeEnabled();
  });

  it("disables only Start on a machine whose slots are all held", async () => {
    const why = "its 1 session at once is in use";
    const { start, terminals } = await on({ ...mini, slotsHeld: 1, why, startWhy: why });
    expect(start).toBeDisabled();
    expect(start).toHaveAttribute("title", why);
    for (const b of terminals) expect(b).toBeEnabled();
  });

  it("disables nothing for a reason that only keeps Auto off", async () => {
    const { start, terminals } = await on({ ...mini, why: "it isn't ready: it needs gh sign-in" });
    for (const b of [start, ...terminals]) expect(b).toBeEnabled();
  });

  it("with no workers, follows the Mac for terminals", async () => {
    const why = "it is running a capacity test, and takes jobs again once that ends";
    const { machine, start, terminals } = await on(mini, { machines: [{ ...free, pick: undefined, why, startWhy: why, terminalWhy: why, menuDisabled: true }] });
    expect(machine).toHaveDisplayValue("No worker: terminals open on the Mac");
    expect(start).toBeDisabled();
    for (const b of terminals) expect(b).toHaveAttribute("title", why);
  });

  const busy = { startWhy: "its 1 session at once is in use" };
  const setup = { startWhy: "it is being set up", terminalWhy: "it is being set up", menuDisabled: true };
  it.each([
    ["the first that can take a start", [setup, busy, {}, {}], "w2"],
    ["else the first a terminal can open on", [setup, busy, busy], "w1"],
    ["else the first", [setup, setup], "w0"],
  ])("with no pick by Auto, a repo on workers only shows %s", async (_, whys, want) => {
    const machines = [{ ...free, pick: undefined }, ...whys.map((w, i) => ({ ...mini, worker: `w${i}`, ...w }))];
    expect((await on(mini, { machines })).machine).toHaveDisplayValue(`Auto's pick: none now, so ${want}`);
  });
});

describe("Commands its jobs need on a worker", () => {
  it("saves the repo's tools list as command names, and shows it again", async () => {
    const api = installFakeApi({ repos: [{ ...repo, workerTools: ["go"] }] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const tools = within(form).getByRole("textbox", { name: "Commands its jobs need on a worker" });
    expect(tools).toHaveValue("go");
    fireEvent.change(tools, { target: { value: " go, make  cargo " } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(api.calls).toContainEqual(
      expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ name: "acme/widgets", workerTools: ["go", "make", "cargo"] }) }),
    );
  });

  it("says that a worker's checklist installs what it knows on a click, and that an empty list is fine", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const hint = within(form).getByText(/beyond tmux, git, gh, node and claude/);
    expect(hint).toHaveTextContent(/only to workers that have all of them/);
    expect(hint).toHaveTextContent(/installs Go and the common ones when you click Install, Docker only if you choose it, and lists the others for you to install. docker counts only while its daemon answers/);
    expect(hint).not.toHaveTextContent(/installs nothing/);
    expect(hint).toHaveTextContent(/Leave it empty when its jobs need nothing else/);
  });

  it("isn't offered while the repo has no workers", async () => {
    installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", neverUseWorkers: true, machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("textbox", { name: "Commands its jobs need on a worker" })).not.toBeInTheDocument();
  });
});
