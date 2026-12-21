import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRows } from "./test/views";
import { account as accountOf, repo as repoOf } from "./test/builders";

// Placement: Start by hand's machine choice, and the repo's May run on workers setting.

const repo: RepoState = repoOf("acme/widgets", {
  folder: "/code/widgets",
  account: "",
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  auto: false,
  sessionsAtOnce: 2,
  slotsHeld: 0,
  pauses: [],
  merge: "ask",
  mayRunOnWorkers: true,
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

  it("says Start on picks the account and Machine where the job runs, on that machine's sign-in", async () => {
    installFakeApi({
      repos: [repo],
      accounts: [
        accountOf(),
        accountOf({ name: "work", configDir: "/Users/me/.claude-work" }),
      ],
    });
    openLink();
    render(<App />);
    const p = await panel();
    within(p).getByRole("combobox", { name: "Start on" });
    expect(within(p).getByText(/Start on picks the account; Machine picks where the job runs/)).toHaveTextContent(
      "The job uses the account's own sign-in on that machine",
    );
  });

  it("offers no choice without workers", async () => {
    const api = installFakeApi({ repos: [{ ...repo, mayRunOnWorkers: false, machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    expect(within(p).queryByRole("combobox", { name: "Machine" })).toBeNull();
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3 } });
  });
});

describe("May run on workers", () => {
  it("is a setting of the repo, offered once there are workers", async () => {
    const off: RepoState = {
      ...repo,
      mayRunOnWorkers: false,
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
    const box = within(form).getByRole("checkbox", { name: "May run on workers" });
    expect(box).not.toBeChecked();
    fireEvent.click(box);
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(api.calls).toContainEqual(
      expect.objectContaining({ path: "/api/repo", body: expect.objectContaining({ name: "acme/widgets", mayRunOnWorkers: true }) }),
    );
  });

  it("off, keeps every worker out of the Machine menu, where no terminal opens either", async () => {
    installFakeApi({
      repos: [
        {
          ...repo,
          mayRunOnWorkers: false,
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
    installFakeApi({ repos: [{ ...repo, mayRunOnWorkers: false, machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("checkbox", { name: "May run on workers" })).toBeNull();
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

  it("says it is a check, not an install, and that an empty list is fine", async () => {
    installFakeApi({ repos: [repo] });
    openLink();
    render(<App />);
    fireEvent.click(within(await panel()).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const hint = within(form).getByText(/beyond tmux, git, gh, node and claude/);
    expect(hint).toHaveTextContent(/only to workers that have all of them/);
    expect(hint).toHaveTextContent(/installs nothing/);
    expect(hint).toHaveTextContent(/install them on each worker yourself/);
    expect(hint).toHaveTextContent(/Leave it empty when its jobs need nothing else/);
  });

  it("isn't offered while the repo has no workers", async () => {
    installFakeApi({ repos: [{ ...repo, mayRunOnWorkers: false, machines: [{ worker: "", sessionsAtOnce: 0, slotsHeld: 0, pick: true }] }] });
    openLink();
    render(<App />);
    const p = await panel();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).queryByRole("textbox", { name: "Commands its jobs need on a worker" })).not.toBeInTheDocument();
  });
});
