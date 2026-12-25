import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { RepoState } from "./api";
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
  machines: [
    { worker: "", sessionsAtOnce: 0, slotsHeld: 1 },
    { worker: "mini", sessionsAtOnce: 2, slotsHeld: 0, pick: true },
    { worker: "linux", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", unreachable: true },
  ],
});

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
    const machine = within(await panel()).getByRole("combobox", { name: "Machine" });
    expect(machine).toHaveValue("mini");
    const options = within(machine).getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["The Mac", "mini", "linux: it is unreachable"]);
    expect(options[2]).toBeDisabled();
    expect(options[0]).not.toBeDisabled();
  });

  it("starts the job on the machine picked", async () => {
    const api = installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.change(within(p).getByRole("combobox", { name: "Machine" }), { target: { value: "" } });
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
    const api = installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).queryByRole("combobox", { name: "Machine" })).toBeNull();
    expect(within(p).queryByRole("button", { name: "About Machine" })).toBeNull();
    expect(within(p).queryByText(/Machine is for Start by hand/)).toBeNull();
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3 } });
  });
});

describe("the Machine menu's ? icon", () => {
  const one =
    "Machine is for Start by hand and terminals: it picks where a job you start runs, and where Shell, Claude, Start triage and Review open. " +
    "Auto doesn't follow it: it follows Where jobs run, in the repo's settings. " +
    "The job uses the account's own sign-in on that machine: its config folder there, signed in on its own.";

  async function icon(accounts = [accountOf()]) {
    installFakeApi({ repos: [repo], accounts });
    openLink();
    render(<App />);
    return within(await panel()).getByRole("button", { name: "About Machine" });
  }
  const closed = () => {
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    expect(screen.queryByText(/Machine is for Start by hand/)).not.toBeInTheDocument();
  };

  it("sits beside the menu and keeps the hint out of sight until it is opened", async () => {
    const i = await icon();
    const machine = within(await panel()).getByRole("combobox", { name: "Machine" });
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

  it("says what Start on picks too with several accounts", async () => {
    fireEvent.click(await icon([accountOf(), accountOf({ name: "work", configDir: "/Users/me/.claude-work" })]));
    expect(screen.getByRole("tooltip").textContent).toBe(`Start on picks the account. ${one}`);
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
      machines: [
        { worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
        { worker: "mini", sessionsAtOnce: 2, slotsHeld: 0, why: "this repo may not run on workers" },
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
    expect(within(where).getAllByRole("option").map((o) => o.textContent)).toEqual(["The Mac only", "Workers first, then the Mac", "Workers only"]);
    fireEvent.change(where, { target: { value: "workers-only" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(api.calls).toContainEqual(
      expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ name: "acme/widgets", whereJobsRun: "workers-only" }) }),
    );
  });

  it("the Mac only, keeps every worker out of the Machine menu, where no terminal opens either", async () => {
    installFakeApi({
      repos: [
        {
          ...repo,
          whereJobsRun: "mac",
          machines: [
            { worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
            { worker: "mini", sessionsAtOnce: 2, slotsHeld: 0, why: "this repo may not run on workers" },
          ],
        },
      ],
    });
    openLink();
    render(<App />);
    const machine = within(await panel()).getByRole("combobox", { name: "Machine" });
    expect(machine).toHaveValue("");
    const options = within(machine).getAllByRole("option");
    expect(options[0]).not.toBeDisabled();
    expect(options[1]).toBeDisabled();
  });

  it("isn't offered without workers", async () => {
    installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("combobox", { name: "Where jobs run" })).toBeNull();
  });
});

describe("A repo on workers only", () => {
  const mac = { worker: "", sessionsAtOnce: 0, slotsHeld: 0, why: "Auto starts this repo's jobs on workers only" };
  const down = { worker: "linux", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", unreachable: true };
  const full = { worker: "mini", sessionsAtOnce: 1, slotsHeld: 1, why: "its 1 session at once is in use" };
  const only = (more: Partial<RepoState>): RepoState => ({ ...repo, whereJobsRun: "workers-only", ...more });

  it("says its jobs wait for a worker, and shows a worker rather than the Mac; the Mac still starts one by hand", async () => {
    const waiting = "Waiting for a worker: linux is unreachable; mini's 1 session at once is in use";
    const api = installFakeApi({ repos: [only({ auto: true, machines: [mac, down, full], waitingForWorker: waiting })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByText(waiting)).toHaveAttribute("role", "status");
    const machine = within(p).getByRole("combobox", { name: "Machine" });
    expect(machine).toHaveValue("mini");
    expect(within(p).getByRole("button", { name: "Start #3" })).toBeDisabled();
    expect(within(machine).getAllByRole("option")[0]).not.toBeDisabled();
    fireEvent.change(machine, { target: { value: "" } });
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3, worker: "" } });
  });

  it("with no workers, says nothing can start and starts by hand only once the Mac is picked", async () => {
    const api = installFakeApi({ repos: [only({ machines: [mac], waitingForWorker: "Nothing can start: there are no workers." })] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).getByText(/^Nothing can start/)).toBeInTheDocument();
    const machine = within(p).getByRole("combobox", { name: "Machine" });
    expect(machine).toHaveDisplayValue("No worker: terminals open on the Mac");
    const start = within(p).getByRole("button", { name: "Start #3" });
    expect(start).toBeDisabled();
    expect(start).toHaveAttribute("title", expect.stringContaining("pick the Mac"));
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
    installFakeApi({ repos: [{ ...repo, whereJobsRun: "mac", machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("textbox", { name: "Commands its jobs need on a worker" })).not.toBeInTheDocument();
  });
});
