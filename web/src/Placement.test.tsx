import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Machine, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRows } from "./test/views";
import { account as accountOf, repo as repoOf } from "./test/builders";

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
  neverUseWorkers: false,
  machines: [
    { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 1 },
    { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, pick: true },
    { worker: "linux", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true },
  ],
});

const OFF = "this repo may not run on workers (Never use workers, in its settings, is on)";
const AUTOS = "?"; // By hand on's value for Auto's pick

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

  // groups are the menu's groups by heading, each with its options; the option before them is Auto's pick.
  const groups = (menu: HTMLElement) =>
    within(menu)
      .getAllByRole("group")
      .map((g) => [g.getAttribute("label"), ...within(g).getAllByRole("option").map((o) => o.textContent)]);

  it("groups the machines under The Mac, My workers and Cloud workers, with Auto's pick first on its own", async () => {
    const forge: Machine = { worker: "forge", kind: "cloud-workers", sessionsAtOnce: 1, slotsHeld: 0, why: "your spend cap for cloud workers is reached" };
    installFakeApi({ repos: [{ ...repo, machines: [repo.machines[0]!, forge, ...repo.machines.slice(1)] }] });
    openLink();
    render(<App />);
    const machine = within(await panel()).getByRole("combobox", { name: "By hand on" });
    expect(machine).toHaveDisplayValue("Auto's pick: mini");
    expect(machine.firstElementChild).toHaveTextContent("Auto's pick: mini");
    expect(groups(machine)).toEqual([
      ["The Mac", "The Mac"],
      ["My workers", "mini", "linux: it is unreachable"],
      ["Cloud workers", "forge: your spend cap for cloud workers is reached"],
    ]);
    expect(within(machine).getByRole("option", { name: /^linux/ })).toBeDisabled();
    fireEvent.change(machine, { target: { value: "forge" } });
    expect(machine).toHaveValue("forge");
  });

  it("leaves out the heading of a kind with no machines", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const machine = within(await panel()).getByRole("combobox", { name: "By hand on" });
    expect(groups(machine).map(([heading]) => heading)).toEqual(["The Mac", "My workers"]);
  });

  it("keeps a pick as Auto's changes, goes back to Auto's pick, and never changes where Auto runs", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = within(await panel());
    const machine = p.getByRole("combobox", { name: "By hand on" });
    fireEvent.change(machine, { target: { value: "mini" } });
    expect(machine).toHaveDisplayValue("mini");
    fireEvent.change(machine, { target: { value: AUTOS } });
    expect(machine).toHaveDisplayValue("Auto's pick: mini");
    fireEvent.change(machine, { target: { value: "" } });
    expect(p.getByRole("combobox", { name: "Auto runs on" })).toHaveValue("workers-first");
    expect(api.calls.filter((c) => c.path === "/api/repo")).toEqual([]);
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

  it("starts on Auto's pick when left alone", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "mini" } });
  });

  it("offers no choice without workers", async () => {
    const api = installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).queryByRole("combobox", { name: "By hand on" })).toBeNull();
    expect(within(p).queryByRole("button", { name: "About By hand on" })).toBeNull();
    expect(within(p).queryByText(/The machine for what you start yourself/)).toBeNull();
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3 } });
  });
});

describe("the By hand on menu's ? icon", () => {
  const one =
    "The machine for what you start yourself: Shell, Claude, Start, Start triage, Review and Review & fix. Auto doesn't follow it. " +
    "A job uses the account's own sign-in on that machine: its config folder there, signed in on its own.";

  async function icon() {
    installFakeApi({ repos: [repo], accounts: [accountOf()] });
    openLink();
    render(<App />);
    return within(await panel()).getByRole("button", { name: "About By hand on" });
  }
  const closed = () => {
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    expect(screen.queryByText(/The machine for what you start yourself/)).not.toBeInTheDocument();
  };

  it("sits beside the menu, before the group of Shell and Claude, and keeps the hint out of sight until it is opened", async () => {
    const i = await icon();
    const machine = within(await panel()).getByRole("combobox", { name: "By hand on" });
    expect(machine.closest(".machine-menu")).toContainElement(i);
    const shell = within(await panel()).getByRole("button", { name: "Open a shell in acme/widgets" });
    expect(shell.parentElement).toHaveClass("terminal-buttons");
    expect(shell.parentElement).toContainElement(within(await panel()).getByRole("button", { name: "Open Claude in acme/widgets" }));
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
        { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
        { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, why: OFF, startWhy: OFF, terminalWhy: OFF, menuDisabled: true },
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
    const choices = () => within(where).getAllByRole("option").map((o) => o.textContent);
    expect(choices()).toEqual(["The Mac only", "Workers first, then the Mac: Never use workers is on", "Workers only: Never use workers is on"]);
    expect(within(where).getAllByRole("option")[2]).toBeDisabled();
    const never = within(form).getByRole("checkbox", { name: "Never use workers" });
    expect(never).toBeChecked();
    fireEvent.click(never);
    expect(choices()).toEqual(["The Mac only", "Workers first, then the Mac", "Workers only"]);
    fireEvent.change(where, { target: { value: "workers-first" } });
    fireEvent.click(never); // on again, it takes the choice back to the Mac
    expect(where).toHaveValue("mac");
    fireEvent.click(never);
    fireEvent.change(where, { target: { value: "workers-only" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(api.calls).toContainEqual(
      expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ name: "acme/widgets", whereJobsRun: "workers-only", neverUseWorkers: false }) }),
    );
  });

  it("with Never use workers on, disables every worker in By hand on, with the reason, and the card's worker choices", async () => {
    installFakeApi({
      repos: [
        {
          ...repo,
          whereJobsRun: "mac",
          neverUseWorkers: true,
          machines: [
            { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
            { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, why: OFF, startWhy: OFF, terminalWhy: OFF, menuDisabled: true },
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
    const auto = within(within(await panel()).getByRole("combobox", { name: "Auto runs on" })).getAllByRole("option");
    expect(auto.map((o) => (o as HTMLOptionElement).disabled)).toEqual([false, true, true]);
    expect(auto[1]).toHaveTextContent("Never use workers is on");
  });

  it("is on the card beside Auto too, where a change is saved at once and the settings show it", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = within(await panel());
    const where = p.getByRole("combobox", { name: "Auto runs on" });
    expect(where.closest(".auto-controls")).toContainElement(p.getByRole("checkbox", { name: "Auto" }));
    fireEvent.change(where, { target: { value: "workers-only" } });
    await waitFor(() => expect(api.calls).toContainEqual(expect.objectContaining({ path: "/api/repo", body: { name: "acme/widgets", whereJobsRun: "workers-only" } })));
    await waitFor(() => expect(where).not.toHaveAttribute("aria-busy"));
    expect(where).toHaveValue("workers-only");
    fireEvent.click(p.getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).getByRole("combobox", { name: "Where jobs run" })).toHaveValue("workers-only");
  });

  it("the Mac only, lets a worker be picked by hand while Never use workers is off, with no reason against it", async () => {
    const machines: Machine[] = [
      { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
      { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, why: "Auto starts this repo's jobs on the Mac only", whyAutoOnly: true },
    ];
    const api = installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", machines }] });
    openLink();
    render(<App />);
    const p = within(await panel());
    const machine = p.getByRole("combobox", { name: "By hand on" });
    expect(within(machine).getByRole("option", { name: "mini" })).toBeEnabled();
    fireEvent.change(machine, { target: { value: "mini" } });
    fireEvent.click(p.getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "mini" } });
  });

  it("isn't offered without workers", async () => {
    installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("combobox", { name: "Where jobs run" })).toBeNull();
    expect(within(form).queryByRole("checkbox", { name: "Never use workers" })).toBeNull();
    expect(screen.queryByRole("combobox", { name: "Auto runs on" })).toBeNull();
  });
});

describe("Auto's next job", () => {
  const mac: Machine = { worker: "", kind: "mac", sessionsAtOnce: 1, slotsHeld: 0 };
  const mini: Machine = { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0 };
  const linux: Machine = { worker: "linux", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0 };
  const full = { why: "its 1 session at once is in use", startWhy: "its 1 session at once is in use" };
  const down = { why: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true };
  const macOnly = { why: "Auto starts this repo's jobs on the Mac only", whyAutoOnly: true };
  const workersOnly = { why: "Auto starts this repo's jobs on workers only", whyAutoOnly: true };

  it.each<[string, Partial<RepoState>, string | null]>([
    ["names a worker, the first choice, and no reason", { machines: [mac, { ...mini, pick: true }, { ...linux, ...down }] }, "next job: mini"],
    ["says why it is the Mac on workers first", { machines: [{ ...mac, pick: true }, { ...mini, ...full }, { ...linux, ...down }] },
      "next job: The Mac (mini: its 1 session at once is in use; linux: it is unreachable)"],
    ["says no machine can take one", { machines: [{ ...mac, ...full }, { ...mini, ...down }] },
      "next job: no machine can take one (mini: it is unreachable; The Mac: its 1 session at once is in use)"],
    ["names the Mac, the only choice, and no worker", { whereJobsRun: "mac", machines: [{ ...mac, pick: true }, { ...mini, ...macOnly }, { ...linux, ...down }] }, "next job: The Mac"],
    ["gives only the Mac's reason on the Mac only", { whereJobsRun: "mac", machines: [{ ...mac, ...full }, { ...mini, ...macOnly }, { ...linux, ...down }] },
      "next job: no machine can take one (The Mac: its 1 session at once is in use)"],
    ["gives only the workers' on workers only", { whereJobsRun: "workers-only", machines: [{ ...mac, ...workersOnly }, { ...mini, ...full }] },
      "next job: no machine can take one (mini: its 1 session at once is in use)"],
    ["leaves it to the card's Waiting for a worker", { whereJobsRun: "workers-only", waitingForWorker: "Waiting for a worker: mini is full", machines: [{ ...mac, ...workersOnly }, { ...mini, ...full }] }, null],
    ["says nothing with Auto off", { auto: false, machines: [mac, { ...mini, pick: true }] }, null],
    ["says nothing while Auto is paused", { pauses: [{ kind: "usage-cap", reason: "over the cap", since: "2026-07-23T10:00:00Z" }], machines: [mac, { ...mini, pick: true }] }, null],
    ["says nothing without workers", { machines: [{ ...mac, pick: true }] }, null],
  ])("%s", async (_, more, want) => {
    installFakeApi({ repos: [{ ...repo, auto: true, ...more }] });
    openLink();
    render(<App />);
    const line = within(await panel()).getByText(/sessions at once in use/);
    expect(line).toHaveTextContent(want === null ? /in use$/ : `in use · ${want}`);
  });

  it("says nothing while everything is paused", async () => {
    installFakeApi({ paused: true, repos: [{ ...repo, auto: true, machines: [mac, { ...mini, pick: true }] }] });
    openLink();
    render(<App />);
    expect(within(await panel()).getByText(/sessions at once in use/)).toHaveTextContent(/in use$/);
  });
});

describe("A repo on workers only", () => {
  const mac: Machine = { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, why: "Auto starts this repo's jobs on workers only", whyAutoOnly: true };
  const down: Machine = { worker: "linux", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true };
  const full: Machine = { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 1, why: "its 1 session at once is in use", startWhy: "its 1 session at once is in use" };
  const only = (more: Partial<RepoState>): RepoState => ({ ...repo, whereJobsRun: "workers-only", ...more });

  it("says its jobs wait for a worker, and shows a worker rather than the Mac; the Mac still starts one by hand", async () => {
    const waiting = "Waiting for a worker: linux is unreachable; mini's 1 session at once is in use";
    const api = installFakeApi({ repos: [only({ auto: true, machines: [mac, down, full], waitingForWorker: waiting })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByText(waiting)).toHaveAttribute("role", "status");
    const machine = within(p).getByRole("combobox", { name: "By hand on" });
    expect(machine).toHaveDisplayValue("Auto's pick: none, so linux (it is unreachable)");
    expect(within(p).getByRole("button", { name: "Start #3" })).toBeDisabled();
    expect(within(machine).getByRole("option", { name: "The Mac" })).toBeEnabled();
    fireEvent.change(machine, { target: { value: "" } });
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "" } });
  });

  it("disables Start, with the reason, while its one worker is being set up", async () => {
    const why = "it is being set up: press Finish in Settings › Workers once it is ready";
    installFakeApi({ repos: [only({ machines: [mac, { worker: "box", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, why, startWhy: why, terminalWhy: why, menuDisabled: true }] })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByRole("combobox", { name: "By hand on" })).toHaveDisplayValue(`Auto's pick: none, so box (${why})`);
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
  const free: Machine = { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true };
  const mini: Machine = { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0 };

  // on is the card's Start and terminal buttons with m picked, or shown when the menu disables it.
  async function on(m: Machine, more: Partial<RepoState> = {}) {
    installFakeApi({
      repos: [
        {
          ...repo,
          whereJobsRun: "workers-only",
          machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, why: "Auto starts this repo's jobs on workers only" }, m],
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
      expect(machine).toHaveDisplayValue(`Auto's pick: none, so mini (${why})`);
      for (const b of [start, ...terminals]) {
        expect(b).toBeDisabled();
        expect(b).toHaveAttribute("title", why);
      }
    },
  );

  it("disables only Start on a worker last seen unreachable, which the menu shows but doesn't offer", async () => {
    const why = "it is unreachable";
    const { machine, start, terminals } = await on({ ...mini, why, startWhy: why, menuDisabled: true });
    expect(machine).toHaveDisplayValue(`Auto's pick: none, so mini (${why})`);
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
    expect((await on(mini, { machines })).machine).toHaveDisplayValue(new RegExp(`^Auto's pick: none, so ${want}`));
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

  // settings opens the settings of a repo with these fields, and its Install commands with them unless folded.
  async function settings(fields: Partial<RepoState>, folded = false) {
    const api = installFakeApi({ repos: [{ ...repo, ...fields }] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const section = () => within(form).queryByRole("button", { name: /^Install commands/ });
    if (!folded) fireEvent.click(section()!);
    const line = (tool: string) => within(form).queryByRole("button", { name: `Command for ${tool}` });
    const box = (tool: string) => within(form).queryByRole("textbox", { name: `Install command for ${tool}` });
    const list = (value: string) => fireEvent.change(within(form).getByRole("textbox", { name: "Commands its jobs need on a worker" }), { target: { value } });
    const save = async () => {
      fireEvent.click(within(form).getByRole("button", { name: "Save" }));
      await waitFor(() => expect(form).not.toBeVisible());
      return api.calls.find((c) => c.path === "/api/repo")?.body;
    };
    return { form, section, line, box, list, save };
  }
  const lacks = (...on: string[]) => ({ needsCommand: on });

  it("folds the install commands into one section, which counts and lists the tools that need one", async () => {
    const { form, section, line, box } = await settings(
      { workerTools: ["go", "make", "cf-test"], toolChecks: { have: ["make"], tools: { go: {}, make: {}, "cf-test": lacks("mini") } } },
      true,
    );
    expect(section()).toHaveAccessibleName("Install commands (1 needed)");
    expect(section()).toHaveAttribute("aria-expanded", "false");
    expect(line("cf-test")).not.toBeInTheDocument();
    fireEvent.click(section()!);
    expect(section()).toHaveAttribute("aria-expanded", "true");
    expect(within(form).getAllByRole("button", { name: /^Command for/ })).toHaveLength(1);
    expect(line("cf-test")!.closest("li")).toHaveTextContent("mini lacks it");
    expect(line("cf-test")).toHaveAttribute("aria-expanded", "false");
    expect(box("cf-test")).not.toBeInTheDocument();
    fireEvent.click(line("cf-test")!);
    expect(line("cf-test")).toHaveAttribute("aria-expanded", "true");
    fireEvent.change(box("cf-test")!, { target: { value: "get it" } });
    expect(section()).toHaveAccessibleName("Install commands");
    expect(line("cf-test")!.closest("li")).toHaveTextContent("has a command");
  });

  it("opens one line's text box and no other, and names each worker that lacks a tool", async () => {
    const tools = Array.from({ length: 10 }, (_, i) => `tool-${i}`);
    const { form, line } = await settings({
      workerTools: tools,
      toolChecks: { have: [], tools: Object.fromEntries(tools.map((t) => [t, { needsCommand: ["mini", "box"], notChecked: ["new"] }])) },
    });
    const boxes = () => within(form).queryAllByRole("textbox", { name: /^Install command for/ });
    expect(within(form).getAllByRole("button", { name: /^Command for/ })).toHaveLength(10);
    expect(boxes()).toHaveLength(0);
    fireEvent.click(line("tool-3")!);
    expect(boxes()).toHaveLength(1);
    expect(line("tool-3")!.closest("li")).toHaveTextContent("mini, box lack it, not checked yet on new");
    fireEvent.click(line("tool-5")!);
    expect(boxes()).toHaveLength(2);
  });

  it("saves what was typed in a closed line and a folded section, for the names still listed", async () => {
    const { section, line, box, list, save } = await settings({
      workerTools: ["just", "jq"],
      workerToolInstalls: { just: "get just", jq: "get jq" },
      toolChecks: { have: ["just", "jq"], tools: { just: {}, jq: {} } },
    });
    fireEvent.click(line("just")!);
    expect(box("just")).toHaveValue("get just");
    fireEvent.change(box("just")!, { target: { value: "" } });
    expect(line("just")).toBeInTheDocument();
    fireEvent.change(box("just")!, { target: { value: "get just 2" } });
    fireEvent.click(line("just")!);
    list("just cargo docker git");
    for (const tool of ["jq", "docker", "git"]) expect(line(tool)).not.toBeInTheDocument();
    expect(line("cargo")!.closest("li")).toHaveTextContent("not checked yet");
    fireEvent.click(line("cargo")!);
    fireEvent.change(box("cargo")!, { target: { value: "get rust |\n  sh" } });
    fireEvent.click(section()!);
    expect(await save()).toMatchObject({
      workerTools: ["just", "cargo", "docker", "git"],
      workerToolInstalls: { just: "get just 2", cargo: "get rust |\n  sh" },
    });
  });

  it("takes a tool named as something every object has", async () => {
    const { line, list, save } = await settings({ workerTools: ["just"], toolChecks: { have: [], tools: { just: lacks("mini") } } });
    list("just constructor");
    expect(line("constructor")!.closest("li")).toHaveTextContent("not checked yet");
    expect(await save()).toMatchObject({ workerTools: ["just", "constructor"], workerToolInstalls: {} });
  });

  it("names the repos whose commands for a tool differ, and doesn't count it", async () => {
    const { section, line } = await settings({ workerTools: ["jq"], toolChecks: { have: [], tools: { jq: { differ: ["acme/web", "acme/app"] } } } });
    expect(section()).toHaveAccessibleName("Install commands");
    expect(line("jq")!.closest("li")).toHaveTextContent("acme/web and acme/app give different commands, so none runs");
  });

  it("doesn't promise a check of a tool while the repo never uses workers", async () => {
    const { form, line } = await settings({ workerTools: ["just"], neverUseWorkers: true, toolChecks: { have: [], tools: { just: { notChecked: ["mini"] } } } });
    expect(line("just")!.closest("li")).toHaveTextContent("not checked while Never use workers is on");
    fireEvent.click(within(form).getByRole("checkbox", { name: "Never use workers" }));
    expect(line("just")!.closest("li")).toHaveTextContent("not checked yet");
  });

  it("focuses an added tool's box once, not when the section is unfolded again", async () => {
    const { form, section, box } = await settings({ workerTools: ["go"], toolChecks: { have: ["go"], tools: { go: {} } } });
    fireEvent.click(within(form).getByRole("button", { name: "Add a command for go" }));
    expect(box("go")).toHaveFocus();
    fireEvent.click(section()!);
    section()!.focus();
    fireEvent.click(section()!);
    expect(box("go")).toBeInTheDocument();
    expect(section()).toHaveFocus();
  });

  it("takes your own command for a tool that needs none", async () => {
    const { form, section, line, box, save } = await settings({ workerTools: ["go", "make", "docker"], toolChecks: { have: ["go"], tools: { go: {}, make: {}, docker: {} } } });
    expect(section()).toHaveAccessibleName("Install commands");
    expect(within(form).queryByRole("button", { name: /^Command for/ })).not.toBeInTheDocument();
    const other = within(form).getByRole("combobox", { name: "Use your own command for another tool" });
    expect(within(other).getAllByRole("option").map((o) => o.textContent)).toEqual(["go", "make"]);
    fireEvent.change(other, { target: { value: "make" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add a command for make" }));
    fireEvent.click(within(form).getByRole("button", { name: "Add a command for go" }));
    expect(other).not.toBeInTheDocument();
    expect(line("make")).toBeInTheDocument();
    expect(box("go")).toHaveFocus();
    fireEvent.change(box("go")!, { target: { value: "get go" } });
    expect(await save()).toMatchObject({ workerToolInstalls: { go: "get go" } });
  });

  it("says what the list does, and which tools the workers already have", async () => {
    const { form } = await settings({ toolChecks: { have: ["go", "make"], tools: {} } }, true);
    const hint = within(form).getByText(/beyond tmux, git, gh, node and claude/);
    expect(hint).toHaveTextContent(/they go only to workers that have all of it. docker counts only while its daemon answers. Your workers already have: go, make\.$/);
    expect(within(form).queryByRole("button", { name: /^Install commands/ })).not.toBeInTheDocument(); // nothing is listed
  });

  it("isn't offered while the repo has no workers", async () => {
    installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("textbox", { name: "Commands its jobs need on a worker" })).not.toBeInTheDocument();
  });
});
