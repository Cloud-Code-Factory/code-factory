import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Machine, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { jobRows, repoCard } from "./test/views";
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
  autoRunsOn: ["my-workers", "mac"],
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
  return repoCard("acme/widgets");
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
    expect(p.getByRole("button", { name: /^Auto runs on/ })).toHaveTextContent("runs on My workers → The Mac");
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
    const api = installFakeApi({ repos: [{ ...repo, autoRunsOn: ["mac"], machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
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
    "The machine for what you start yourself: Shell, Claude, Start, Start triage, Explain, Review and Review & fix. Auto doesn't follow it. " +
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
  const mac: Machine = { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 };
  const mini: Machine = { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0 };
  const forge: Machine = { worker: "forge", kind: "cloud-workers", sessionsAtOnce: 2, slotsHeld: 0 };
  const barred = { why: OFF, startWhy: OFF, terminalWhy: OFF, menuDisabled: true };

  // settings opens the repo's settings with these fields: its form, its list of kinds and what is sent.
  async function settings(more: Partial<RepoState>) {
    const api = installFakeApi({ repos: [{ ...repo, machines: [mac, mini, forge], ...more }] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    return { api, form, list: within(form).getByRole("list", { name: "Where jobs run" }) };
  }
  const box = (list: HTMLElement, name: string) => within(list).getByRole("checkbox", { name });
  const move = (list: HTMLElement, name: string, does: "up" | "down") => within(list).getByRole("button", { name: `Move ${name} ${does}` });
  // rows are the kinds in the list's order, those that are on ticked.
  const rows = (list: HTMLElement) =>
    within(list)
      .getAllByRole("checkbox")
      .map((b) => `${(b as HTMLInputElement).checked ? "✓" : "–"} ${(b as HTMLInputElement).labels![0]!.textContent}`);

  it("is a list in the repo's settings: those on first, in order, and one turned on goes last among them", async () => {
    const { api, form, list } = await settings({ autoRunsOn: ["my-workers", "mac"] });
    expect(rows(list)).toEqual(["✓ My workers", "✓ The Mac", "– Cloud workers"]);
    expect(within(list).queryByRole("button", { name: /Move Cloud workers/ })).toBeNull();
    fireEvent.click(box(list, "Cloud workers"));
    expect(rows(list)).toEqual(["✓ My workers", "✓ The Mac", "✓ Cloud workers"]);
    fireEvent.click(move(list, "Cloud workers", "up"));
    expect(rows(list)).toEqual(["✓ My workers", "✓ Cloud workers", "✓ The Mac"]);
    fireEvent.click(box(list, "My workers"));
    expect(rows(list)).toEqual(["✓ Cloud workers", "✓ The Mac", "– My workers"]);
    fireEvent.click(box(list, "My workers"));
    fireEvent.click(move(list, "Cloud workers", "down"));
    expect(api.calls.filter((c) => c.path === "/api/repo")).toEqual([]); // saved with the rest
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual(
        expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ autoRunsOn: ["mac", "cloud-workers", "my-workers"], neverUseWorkers: false }) }),
      ),
    );
    await waitFor(async () =>
      expect(within(await panel()).getByRole("button", { name: /^Auto runs on/ })).toHaveTextContent("runs on The Mac → Cloud → My workers"),
    );
  });

  it("keeps the focus on what was pressed as its row moves, and says the new order", async () => {
    const { form, list } = await settings({ autoRunsOn: ["my-workers", "cloud-workers", "mac"] });
    const said = within(form).getByRole("status", { name: "Where jobs run: the order" });
    expect(said).toBeEmptyDOMElement();
    const up = move(list, "The Mac", "up");
    up.focus();
    fireEvent.click(up);
    expect(said).toHaveTextContent("Auto runs on My workers, then The Mac, then Cloud workers");
    fireEvent.click(move(list, "The Mac", "up"));
    expect(said).toHaveTextContent("Auto runs on The Mac, then My workers, then Cloud workers");
    expect(move(list, "The Mac", "up")).toHaveFocus();
    expect(move(list, "The Mac", "up")).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(move(list, "The Mac", "up")); // at the top: nothing moves
    expect(rows(list)).toEqual(["✓ The Mac", "✓ My workers", "✓ Cloud workers"]);
    const cloud = box(list, "My workers");
    cloud.focus();
    fireEvent.click(cloud);
    expect(box(list, "My workers")).toHaveFocus();
  });

  it("keeps the only kind that is on, and says why", async () => {
    const { list } = await settings({ autoRunsOn: ["my-workers"] });
    const only = box(list, "My workers");
    expect(only).toHaveAccessibleDescription(/^The only one on/);
    fireEvent.click(only);
    expect(rows(list)).toEqual(["✓ My workers", "– The Mac", "– Cloud workers"]);
    fireEvent.click(box(list, "The Mac"));
    fireEvent.click(box(list, "My workers"));
    expect(rows(list)[0]).toBe("✓ The Mac");
  });

  it("hides a kind with no machines unless it is on", async () => {
    const { list } = await settings({ autoRunsOn: ["mac"], machines: [mac, mini] });
    expect(rows(list)).toEqual(["✓ The Mac", "– My workers"]);
  });

  it("still shows a kind that is on once its last machine is gone", async () => {
    const { list } = await settings({ autoRunsOn: ["cloud-workers"], machines: [mac, mini] });
    expect(rows(list)).toEqual(["✓ Cloud workers", "– The Mac", "– My workers"]);
  });

  it("moves the focus to a row beside it when the kind turned off has no machines, and so goes", async () => {
    const { list } = await settings({ autoRunsOn: ["my-workers", "cloud-workers"], machines: [mac, mini] });
    box(list, "Cloud workers").focus();
    fireEvent.click(box(list, "Cloud workers"));
    expect(rows(list)).toEqual(["✓ My workers", "– The Mac"]);
    expect(list).toContainElement(document.activeElement as HTMLElement);
  });

  it("with Never use workers on, disables the kinds of worker and says why; turning it on goes back to the Mac alone", async () => {
    const { api, form, list } = await settings({ autoRunsOn: ["mac"], neverUseWorkers: true, machines: [mac, { ...mini, ...barred }, { ...forge, ...barred }] });
    for (const name of ["My workers", "Cloud workers"]) {
      expect(box(list, name)).toBeDisabled();
      expect(box(list, name)).toHaveAccessibleDescription("Never use workers is on");
    }
    const never = within(form).getByRole("checkbox", { name: "Never use workers" });
    fireEvent.click(never);
    expect(box(list, "My workers")).toBeEnabled();
    fireEvent.click(box(list, "My workers"));
    fireEvent.click(never);
    expect(rows(list)).toEqual(["✓ The Mac", "– My workers", "– Cloud workers"]);
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual(expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ autoRunsOn: ["mac"], neverUseWorkers: true }) })),
    );
  });

  it("with Never use workers on, disables every worker in By hand on, with the reason", async () => {
    installFakeApi({ repos: [{ ...repo, autoRunsOn: ["mac"], neverUseWorkers: true, machines: [{ ...mac, pick: true }, { ...mini, ...barred }] }] });
    openLink();
    render(<App />);
    const machine = within(await panel()).getByRole("combobox", { name: "By hand on" });
    expect(machine).toHaveDisplayValue("Auto's pick: The Mac");
    const options = within(machine).getAllByRole("option");
    expect(options[1]).not.toBeDisabled();
    expect(options[2]).toBeDisabled();
    expect(options[2]).toHaveTextContent(`mini: ${OFF}`);
  });

  it("the Mac only, lets a worker be picked by hand while Never use workers is off, with no reason against it", async () => {
    const machines: Machine[] = [
      { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
      { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, why: "Auto doesn't start this repo's jobs on My workers", whyAutoOnly: true },
    ];
    const api = installFakeApi({ repos: [{ ...repo, autoRunsOn: ["mac"], machines }] });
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

  // The note about the Mac above other kinds, which it leaves next to nothing while it has no sessions at once of its own.
  const macNote = (form: HTMLElement) => within(form).queryByRole("note", { name: "The Mac has no limit" });

  it("says that the kinds below the Mac are seldom used while the Mac has no limit, and stops once it is last", async () => {
    const { form, list } = await settings({ autoRunsOn: ["my-workers", "mac"] });
    expect(macNote(form)).toBeNull();
    fireEvent.click(move(list, "The Mac", "up"));
    expect(macNote(form)).toHaveTextContent("My workers are used only when the Mac is slow or low on memory, as the Mac has no sessions at once of its own. Set a limit");
    fireEvent.click(box(list, "Cloud workers"));
    expect(macNote(form)).toHaveTextContent("My workers and Cloud workers are used only when");
    fireEvent.click(move(list, "The Mac", "down"));
    expect(macNote(form)).toHaveTextContent(/^Cloud workers are used only when/);
    fireEvent.click(move(list, "The Mac", "down"));
    expect(macNote(form)).toBeNull();
    fireEvent.click(box(list, "The Mac"));
    expect(macNote(form)).toBeNull();
  });

  it("says nothing of it once the Mac has a limit", async () => {
    const { form } = await settings({ autoRunsOn: ["mac", "my-workers"], machines: [{ ...mac, sessionsAtOnce: 2 }, mini] });
    expect(macNote(form)).toBeNull();
  });

  it("links to the Mac's sessions at once, over the repo's settings, which keep what isn't saved", async () => {
    const { form, list } = await settings({ autoRunsOn: ["my-workers", "mac"] });
    fireEvent.click(move(list, "The Mac", "up"));
    fireEvent.click(within(macNote(form)!).getByRole("link", { name: "Set a limit" }));
    const app = await screen.findByRole("dialog", { name: "Settings" });
    expect(await within(app).findByRole("spinbutton", { name: /^Sessions/ })).toBeVisible();
    fireEvent.click(within(app).getByRole("button", { name: "Close" }));
    expect(rows(list)).toEqual(["✓ The Mac", "✓ My workers", "– Cloud workers"]);
  });

  it("from the Repos tab, the link steps aside from the repo's settings, there again with that tab", async () => {
    installFakeApi({ repos: [{ ...repo, machines: [mac, mini] }] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    render(<App />);
    const app = await screen.findByRole("dialog", { name: "Settings" });
    fireEvent.click(await within(app).findByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.click(move(within(form).getByRole("list", { name: "Where jobs run" }), "The Mac", "up"));
    fireEvent.click(within(macNote(form)!).getByRole("link", { name: "Set a limit" }));
    expect(form).not.toHaveAttribute("open");
    expect(within(app).getByRole("tab", { name: "Workers" })).toHaveFocus();
    expect(await within(app).findByRole("spinbutton", { name: /^Sessions/ })).toBeVisible();
    fireEvent.click(within(app).getByRole("tab", { name: "Repos" }));
    expect(form).toHaveAttribute("open");
    expect(rows(within(form).getByRole("list", { name: "Where jobs run" }))).toEqual(["✓ The Mac", "✓ My workers"]);
  });

  it("isn't offered without workers", async () => {
    installFakeApi({ repos: [{ ...repo, autoRunsOn: ["mac"], machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("list", { name: "Where jobs run" })).toBeNull();
    expect(within(form).queryByRole("checkbox", { name: "Never use workers" })).toBeNull();
    expect(screen.queryByRole("button", { name: /^Auto runs on/ })).toBeNull();
  });
});

describe("Where jobs run on the card", () => {
  const mac: Machine = { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 };
  const mini: Machine = { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0 };
  const forge: Machine = { worker: "forge", kind: "cloud-workers", sessionsAtOnce: 2, slotsHeld: 0 };
  const all = ["my-workers", "cloud-workers", "mac"] as const;

  async function card(more: Partial<RepoState> = {}) {
    const api = installFakeApi({ repos: [{ ...repo, autoRunsOn: [...all], machines: [mac, mini, forge], ...more }] });
    openLink();
    render(<App />);
    return { api, p: within(await panel()) };
  }
  const order = () => screen.getByRole("button", { name: /^Auto runs on/ });
  const list = () => screen.getByRole("list", { name: "Where jobs run" });
  const closed = () => expect(screen.queryByRole("list", { name: "Where jobs run" })).toBeNull();
  const box = (name: string) => within(list()).getByRole("checkbox", { name });
  const up = (name: string) => within(list()).getByRole("button", { name: `Move ${name} up` });
  const names = () => within(list()).getAllByRole("checkbox").map((b) => `${(b as HTMLInputElement).checked ? "✓" : "–"} ${(b as HTMLInputElement).labels![0]!.textContent}`);
  const saves = (api: FakeApi) => api.calls.filter((c) => c.path === "/api/repo").map((c) => c.body);
  // held keeps saves waiting until the test lets them go.
  const held = (api: FakeApi) => {
    let go = () => {};
    api.hold["/api/repo"] = new Promise<void>((done) => (go = done));
    return () => go();
  };

  it("shows the order beside Auto, on a button that says what it is for and opens the list, not the settings", async () => {
    const { p } = await card();
    expect(order()).toHaveAccessibleName("Auto runs on My workers, then Cloud workers, then The Mac. Change the order");
    expect(order()).toHaveTextContent("runs on My workers → Cloud → The Mac");
    expect(order().closest(".auto-controls")).toContainElement(p.getByRole("checkbox", { name: "Auto" }));
    expect(order()).toHaveAttribute("aria-expanded", "false");
    closed();
    fireEvent.click(order());
    expect(order()).toHaveAttribute("aria-expanded", "true");
    expect(document.getElementById(order().getAttribute("aria-controls")!)).toContainElement(list());
    expect(names()).toEqual(["✓ My workers", "✓ Cloud workers", "✓ The Mac"]);
    expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).toBeNull();
    fireEvent.click(order());
    closed();
  });

  it("closes on Escape, the focus back on the button, and on a press outside, by mouse or touch, but not inside", async () => {
    const { p } = await card();
    fireEvent.click(order());
    box("The Mac").focus();
    fireEvent.keyDown(box("The Mac"), { key: "Escape" });
    closed();
    expect(order()).toHaveFocus();
    for (const press of [fireEvent.mouseDown, fireEvent.pointerDown]) {
      fireEvent.click(order());
      press(list());
      expect(list()).toBeInTheDocument();
      press(p.getByText(/sessions at once in use/));
      closed();
    }
  });

  it("says that the kinds below the Mac are seldom used while it has no limit, and closes for the link to where one is set", async () => {
    await card({ autoRunsOn: ["my-workers", "mac"] });
    fireEvent.click(order());
    const note = () => screen.queryByRole("note", { name: "The Mac has no limit" });
    expect(note()).toBeNull();
    fireEvent.click(up("The Mac"));
    expect(note()).toHaveTextContent("My workers are used only when the Mac is slow or low on memory");
    fireEvent.click(within(note()!).getByRole("link", { name: "Set a limit" }));
    closed();
    const app = await screen.findByRole("dialog", { name: "Settings" });
    expect(await within(app).findByRole("spinbutton", { name: /^Sessions/ })).toBeVisible();
    fireEvent.click(within(app).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(order()).toHaveFocus());
  });

  it("saves each change at once, and the button and the repo's settings show the new order", async () => {
    const { api, p } = await card({ autoRunsOn: ["my-workers", "mac"] });
    fireEvent.click(order());
    fireEvent.click(box("Cloud workers"));
    await waitFor(() => expect(saves(api)).toEqual([{ name: "acme/widgets", autoRunsOn: ["my-workers", "mac", "cloud-workers"] }]));
    await waitFor(() => expect(list()).not.toHaveAttribute("aria-busy"));
    fireEvent.click(up("Cloud workers"));
    await waitFor(() => expect(saves(api).at(-1)).toEqual({ name: "acme/widgets", autoRunsOn: [...all] }));
    await waitFor(() => expect(list()).not.toHaveAttribute("aria-busy"));
    expect(order()).toHaveTextContent("runs on My workers → Cloud → The Mac");
    fireEvent.click(p.getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const inSettings = within(within(form).getByRole("list", { name: "Where jobs run" })).getAllByRole("checkbox");
    expect(inSettings.map((b) => (b as HTMLInputElement).labels![0]!.textContent)).toEqual(["My workers", "Cloud workers", "The Mac"]);
  });

  it("keeps the focus while a change is saved, and saves the last one made meanwhile after it", async () => {
    const { api } = await card();
    const go = held(api);
    fireEvent.click(order());
    up("The Mac").focus();
    fireEvent.click(up("The Mac"));
    expect(list()).toHaveAttribute("aria-busy", "true");
    expect(up("The Mac")).toHaveFocus();
    fireEvent.click(up("The Mac"));
    fireEvent.click(box("Cloud workers"));
    expect(names()).toEqual(["✓ The Mac", "✓ My workers", "– Cloud workers"]);
    expect(saves(api)).toHaveLength(1);
    go();
    await waitFor(() => expect(list()).not.toHaveAttribute("aria-busy"));
    expect(saves(api)).toEqual([
      { name: "acme/widgets", autoRunsOn: ["my-workers", "mac", "cloud-workers"] },
      { name: "acme/widgets", autoRunsOn: ["mac", "my-workers"] },
    ]);
    expect(names()).toEqual(["✓ The Mac", "✓ My workers", "– Cloud workers"]);
    expect(order()).toHaveTextContent("runs on The Mac → My workers");
    expect(up("The Mac")).toHaveFocus();
  });

  it("puts the list back and says why when a change can't be saved, until the next one is", async () => {
    const { api } = await card();
    api.repoRefusal = { status: 500, error: "the config file can't be written" };
    fireEvent.click(order());
    fireEvent.click(up("The Mac"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Not saved: the config file can't be written");
    expect(document.getElementById(order().getAttribute("aria-controls")!)).toContainElement(screen.getByRole("alert"));
    expect(names()).toEqual(["✓ My workers", "✓ Cloud workers", "✓ The Mac"]);
    expect(order()).toHaveTextContent("runs on My workers → Cloud → The Mac");
    api.repoRefusal = undefined;
    fireEvent.click(up("The Mac"));
    expect(screen.queryByRole("alert")).toBeNull();
    await waitFor(() => expect(list()).not.toHaveAttribute("aria-busy"));
    expect(order()).toHaveTextContent("runs on My workers → The Mac → Cloud");
  });

  it("still saves the last change made while one that can't be saved is being sent", async () => {
    const { api } = await card();
    const go = held(api);
    Object.defineProperty(api, "repoRefusal", { get: () => (saves(api).length === 1 ? { status: 500, error: "busy" } : undefined) });
    fireEvent.click(order());
    fireEvent.click(up("The Mac"));
    fireEvent.click(box("Cloud workers"));
    go();
    await waitFor(() => expect(list()).not.toHaveAttribute("aria-busy"));
    expect(saves(api).at(-1)).toEqual({ name: "acme/widgets", autoRunsOn: ["my-workers", "mac"] });
    expect(order()).toHaveTextContent("runs on My workers → The Mac");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says on the page why a change wasn't saved when the list was closed meanwhile, until the next one", async () => {
    const { api } = await card();
    const go = held(api);
    api.repoRefusal = { status: 500, error: "the config file can't be written" };
    fireEvent.click(order());
    fireEvent.click(up("The Mac"));
    fireEvent.keyDown(document.body, { key: "Escape" });
    go();
    expect(await screen.findByRole("alert")).toHaveTextContent("Where acme/widgets's jobs run wasn't saved: the config file can't be written");
    expect(order()).toHaveTextContent("runs on My workers → Cloud → The Mac");
    api.repoRefusal = undefined;
    fireEvent.click(order());
    fireEvent.click(up("The Mac"));
    await waitFor(() => expect(order()).toHaveTextContent("runs on My workers → The Mac → Cloud"));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("with Never use workers on, bars the kinds of worker and says why", async () => {
    await card({ autoRunsOn: ["mac"], neverUseWorkers: true });
    fireEvent.click(order());
    expect(box("My workers")).toBeDisabled();
    expect(box("My workers")).toHaveAccessibleDescription("Never use workers is on");
  });

  // jsdom lays nothing out: these are the rules that keep the list and a long order inside the card, so inside a phone.
  it("is never wider than the card, and a long order breaks between lines", () => {
    const css = readFileSync(join(import.meta.dirname, "console.css"), "utf8");
    const rule = (selector: string) => css.slice(css.indexOf(`\n${selector} {`)).split("}")[0];
    expect(rule(".auto-runs-on-popover")).toMatch(/position: absolute;[^]*max-width: min\(26em, 100%\);/);
    expect(rule(".auto-runs-on-wrap")).toMatch(/max-width: 100%;/);
    expect(rule(".auto-runs-on")).toMatch(/white-space: normal;/);
  });
});

describe("Auto's next job", () => {
  const mac: Machine = { worker: "", kind: "mac", sessionsAtOnce: 1, slotsHeld: 0 };
  const mini: Machine = { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0 };
  const linux: Machine = { worker: "linux", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0 };
  const full = { why: "its 1 session at once is in use", startWhy: "its 1 session at once is in use" };
  const down = { why: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true };
  const forge: Machine = { worker: "forge", kind: "cloud-workers", sessionsAtOnce: 1, slotsHeld: 0 };
  const capped = { why: "your spend cap for cloud workers is reached" };
  const macOnly = { why: "Auto doesn't start this repo's jobs on My workers", whyAutoOnly: true };
  const workersOnly = { why: "Auto doesn't start this repo's jobs on the Mac", whyAutoOnly: true };

  it.each<[string, Partial<RepoState>, string | null]>([
    ["names a worker, the first choice, and no reason", { machines: [mac, { ...mini, pick: true }, { ...linux, ...down }] }, "next job: mini"],
    ["says why it is the Mac on workers first", { machines: [{ ...mac, pick: true }, { ...mini, ...full }, { ...linux, ...down }] },
      "next job: The Mac (mini: its 1 session at once is in use; linux: it is unreachable)"],
    ["gives the reasons of the kinds before the pick's alone", { autoRunsOn: ["cloud-workers", "my-workers", "mac"], machines: [{ ...mac, ...full }, { ...mini, pick: true }, { ...linux, ...down }, { ...forge, ...capped }] },
      "next job: mini (forge: your spend cap for cloud workers is reached)"],
    ["says that a kind before the pick's has no machines", { autoRunsOn: ["my-workers", "cloud-workers"], machines: [mac, { ...forge, pick: true }] }, "next job: forge (there are no My workers)"],
    ["never names a machine of a kind that is off, whatever is wrong with it", { autoRunsOn: ["my-workers", "mac"], machines: [{ ...mac, ...full }, { ...mini, ...down }, { ...forge, ...capped }] },
      "next job: no machine can take one (mini: it is unreachable; The Mac: its 1 session at once is in use)"],
    ["says no machine can take one", { machines: [{ ...mac, ...full }, { ...mini, ...down }] },
      "next job: no machine can take one (mini: it is unreachable; The Mac: its 1 session at once is in use)"],
    ["names the Mac, the only choice, and no worker", { autoRunsOn: ["mac"], machines: [{ ...mac, pick: true }, { ...mini, ...macOnly }, { ...linux, ...down }] }, "next job: The Mac"],
    ["gives only the Mac's reason on the Mac only", { autoRunsOn: ["mac"], machines: [{ ...mac, ...full }, { ...mini, ...macOnly }, { ...linux, ...down }] },
      "next job: no machine can take one (The Mac: its 1 session at once is in use)"],
    ["gives only the workers' on workers only", { autoRunsOn: ["my-workers"], machines: [{ ...mac, ...workersOnly }, { ...mini, ...full }] },
      "next job: no machine can take one (mini: its 1 session at once is in use)"],
    ["leaves it to the card's Waiting for a worker", { autoRunsOn: ["my-workers"], waitingForWorker: "Waiting for a worker: mini is full", machines: [{ ...mac, ...workersOnly }, { ...mini, ...full }] }, null],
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
  const mac: Machine = { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, why: "Auto doesn't start this repo's jobs on the Mac", whyAutoOnly: true };
  const down: Machine = { worker: "linux", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true };
  const full: Machine = { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 1, why: "its 1 session at once is in use", startWhy: "its 1 session at once is in use" };
  const only = (more: Partial<RepoState>): RepoState => ({ ...repo, autoRunsOn: ["my-workers"], ...more });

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
    expect(machine).toHaveDisplayValue("Auto's pick: none, as there are no My workers: terminals open on the Mac");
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
    expect(within(within(form).getByRole("list", { name: "Where jobs run" })).getByRole("checkbox", { name: "My workers" })).toBeChecked();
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
          autoRunsOn: ["my-workers"],
          machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, why: "Auto doesn't start this repo's jobs on the Mac" }, m],
          triage: [{ number: 9, title: "Newer bug" }],
          human: [{ number: 10, title: "Sign up for mail" }],
          waiting: [{ number: 11, title: "Announce it" }],
          pullRequests: [{ number: 52, title: "Fix gears", author: "dana", branch: "gears" }],
          ...more,
        },
      ],
    });
    openLink();
    render(<App />);
    const p = within(await panel());
    for (const name of ["Triage (1)", "Human (1)", "Waiting (1)", "Open pull requests (1)"]) fireEvent.click(p.getByRole("button", { name }));
    const named = (name: string) => p.getByRole("button", { name });
    return {
      machine: p.getByRole("combobox", { name: "By hand on" }),
      start: named("Start #3"),
      terminals: ["Open a shell in acme/widgets", "Open Claude in acme/widgets", "Start triage #9", "Explain #10", "Explain #11", "Review #52", "Review & fix #52"].map(named),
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
    expect(machine).toHaveDisplayValue("Auto's pick: none, as there are no My workers: terminals open on the Mac");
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

describe("By hand on while Auto has no pick", () => {
  const mac: Machine = { worker: "", kind: "mac", sessionsAtOnce: 1, slotsHeld: 1, why: "its 1 session at once is in use", startWhy: "its 1 session at once is in use" };
  const cap = { why: "your spend cap for cloud workers is reached" };
  const down = { why: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true };
  const setup = { why: "it is being set up", startWhy: "it is being set up", terminalWhy: "it is being set up", menuDisabled: true };
  const mini = (more: Partial<Machine>): Machine => ({ worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, ...more });
  const forge = (more: Partial<Machine>): Machine => ({ worker: "forge", kind: "cloud-workers", sessionsAtOnce: 1, slotsHeld: 0, ...more });

  it.each<[string, RepoState["autoRunsOn"], Machine[], string]>([
    ["follows the Mac wherever it is in the order", ["my-workers", "mac"], [mac, mini(down)], "none, so The Mac (its 1 session at once is in use)"],
    ["takes the first kind's worker first", ["cloud-workers", "my-workers"], [mac, mini({ why: "it lacks go" }), forge(cap)], "none, so forge (your spend cap for cloud workers is reached)"],
    ["goes on to the next kind for a worker that can take a start", ["my-workers", "cloud-workers"], [mac, mini(down), forge(cap)], "none, so forge (your spend cap for cloud workers is reached)"],
    ["else takes the first, in the order, that a terminal can open on", ["cloud-workers", "my-workers"], [mac, mini(down), forge(setup)], "none, so mini (it is unreachable)"],
    ["else the first in the order", ["cloud-workers", "my-workers"], [mac, mini(setup), forge(setup)], "none, so forge (it is being set up)"],
    ["never falls back to a kind that is off", ["my-workers"], [mac, forge({})], "none, as there are no My workers: terminals open on the Mac"],
  ])("%s", async (_, autoRunsOn, machines, want) => {
    installFakeApi({ repos: [{ ...repo, autoRunsOn, machines }] });
    openLink();
    render(<App />);
    expect(within(await panel()).getByRole("combobox", { name: "By hand on" })).toHaveDisplayValue(`Auto's pick: ${want}`);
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
    await repoCard("acme/widgets");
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
    installFakeApi({ repos: [{ ...repo, autoRunsOn: ["mac"], machines: [{ worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("textbox", { name: "Commands its jobs need on a worker" })).not.toBeInTheDocument();
  });
});
