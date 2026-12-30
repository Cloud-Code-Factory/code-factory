import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BlankTerminal, Machine } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { resetTerminals, sizeTheDesk, sockets } from "./test/fakeTerminal";
import { showView } from "./test/views";
import { job, repo, terminal } from "./test/builders";

const widgets = repo("acme/widgets", { folder: "/repos/widgets" });

const shell = terminal({ id: "t1" });

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("blank terminals", () => {
  it("opens a shell from the repo's panel, lists it in the Terminals view, and shows it on the desktop", async () => {
    const api = installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const panel = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));

    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "shell" } }),
    );
    expect(await screen.findByRole("article", { name: api.state.terminals![0]!.name })).toBeInTheDocument();
    expect(sockets.find((s) => s.terminal === api.state.terminals![0]!.id)).toMatchObject({ background: false });
    // The repo's card has no list of them: the Terminals view does, under the repo's heading, with no jobs.
    expect(within(panel).queryByRole("list", { name: "Terminals" })).not.toBeInTheDocument();
    const group = within(await showView("Terminals")).getByRole("region", { name: "Running in acme/widgets" });
    expect(within(within(group).getByRole("list", { name: "Terminals" })).getByRole("listitem")).toHaveTextContent("shell");
    expect(within(group).queryByRole("list", { name: "Jobs" })).not.toBeInTheDocument();
  });

  it("opens a promptless Claude the same way", async () => {
    const api = installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const panel = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(panel).getByRole("button", { name: "Open Claude in acme/widgets" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude" } }),
    );
    await waitFor(() => expect(api.state.terminals).toHaveLength(1));
    const view = await showView("Terminals");
    expect(within(await within(view).findByRole("list", { name: "Terminals" })).getByRole("listitem")).toHaveTextContent("claude");
  });

  it("closes one, which leaves the list and the desktop", async () => {
    const api = installFakeApi({ repos: [widgets], terminals: [shell] });
    openLink();
    render(<App />);
    const view = await showView("Terminals");
    const list = await within(view).findByRole("list", { name: "Terminals" });
    expect(await screen.findByRole("article", { name: shell.name })).toBeInTheDocument();
    fireEvent.click(within(list).getByRole("button", { name: `Close ${shell.name}` }));
    fireEvent.click(screen.getByRole("button", { name: "Close terminal" }));
    await waitFor(() => expect(within(view).queryByRole("list", { name: "Terminals" })).not.toBeInTheDocument());
    expect(view).toHaveTextContent("Nothing is running.");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal/close", token: FAKE_TOKEN, body: { id: "t1" } });
    expect(screen.queryByRole("article", { name: shell.name })).not.toBeInTheDocument();
  });

  it("Show window brings its window to the front with the keyboard", async () => {
    installFakeApi({ repos: [widgets], terminals: [shell] });
    openLink();
    render(<App />);
    const list = await within(await showView("Terminals")).findByRole("list", { name: "Terminals" });
    fireEvent.click(within(list).getByRole("button", { name: `Show window ${shell.name}` }));
    const win = await screen.findByRole("article", { name: shell.name });
    await waitFor(() => expect(win.querySelector("textarea")).toHaveFocus());
  });

  it("says why a repo's terminal was refused, and lists nothing", async () => {
    const api = installFakeApi({ repos: [widgets] });
    api.terminalRefusal = refusals.terminalFolderMissing;
    openLink();
    render(<App />);
    const panel = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.terminalFolderMissing.error);
    expect(await showView("Terminals")).toHaveTextContent("Nothing is running.");
  });

  it("shows a notice about the base with the job and the Claude terminal it concerns, and asks for nothing", async () => {
    installFakeApi({
      repos: [widgets],
      jobs: [job({ id: "j3", notice: "Couldn't fetch origin." }), job({ id: "j4" })],
      terminals: [terminal({ id: "t1", kind: "claude", notice: "Local commits were left out." })],
    });
    openLink();
    render(<App />);
    const view = await showView("Terminals");
    const jobs = within(await within(view).findByRole("list", { name: "Jobs" })).getAllByRole("listitem");
    expect(jobs[0]).toHaveTextContent("Couldn't fetch origin.");
    expect(jobs[1]).not.toHaveTextContent("Couldn't fetch origin.");
    expect(within(within(view).getByRole("list", { name: "Terminals" })).getByRole("listitem")).toHaveTextContent("Local commits were left out.");
    expect(screen.queryByText("Needs you")).not.toBeInTheDocument();
  });
});

// Blank terminals follow the repo panel's By hand on menu, as Start by hand does.
describe("blank terminals on a worker", () => {
  const placed = {
    ...widgets,
    autoRunsOn: ["my-workers" as const, "mac" as const],
    triage: [{ number: 9, title: "Newer bug" }],
    machines: [
      { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 },
      { worker: "mini", kind: "my-workers", sessionsAtOnce: 2, slotsHeld: 0, pick: true },
    ] as Machine[],
  };

  it("opens Shell, Claude and Start triage on the machine the picker shows", async () => {
    const api = installFakeApi({ repos: [placed] });
    openLink();
    render(<App />);
    const panel = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "shell", worker: "mini" } }),
    );
    fireEvent.change(within(panel).getByRole("combobox", { name: "By hand on" }), { target: { value: "" } });
    fireEvent.click(within(panel).getByRole("button", { name: "Open Claude in acme/widgets" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude", worker: "" } }),
    );
    fireEvent.click(within(panel).getByRole("button", { name: "Triage (1)" }));
    fireEvent.click(await within(panel).findByRole("button", { name: "Start triage #9" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({
        method: "POST",
        path: "/api/terminal",
        token: FAKE_TOKEN,
        body: { repo: "acme/widgets", kind: "claude", issue: 9, worker: "" },
      }),
    );
  });

  it("opens one on a worker kept from jobs, where Start waits for another pick; never on one that is unreachable or being set up", async () => {
    const full = {
      ...placed,
      neverUseWorkers: false,
      queue: [{ kind: "spec" as const, number: 3, title: "Spec: gears" }],
      machines: [
        { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, pick: true },
        { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 1, why: "its 1 session at once is in use", startWhy: "its 1 session at once is in use" },
        { worker: "linux", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, why: "it is unreachable", startWhy: "it is unreachable", menuDisabled: true },
        { worker: "box", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, why: "it is being set up", startWhy: "it is being set up", terminalWhy: "it is being set up", menuDisabled: true },
      ] as Machine[],
    };
    const api = installFakeApi({ repos: [full] });
    openLink();
    render(<App />);
    const panel = await screen.findByRole("region", { name: "acme/widgets" });
    const machine = within(panel).getByRole("combobox", { name: "By hand on" });
    const options = within(machine).getAllByRole("option");
    expect(options[2]).not.toBeDisabled();
    expect(options[3]).toBeDisabled();
    expect(options[4]).toBeDisabled();
    expect(within(panel).getByRole("button", { name: "Start #3" })).not.toBeDisabled();
    fireEvent.change(machine, { target: { value: "mini" } });
    const start = within(panel).getByRole("button", { name: "Start #3" });
    expect(start).toBeDisabled();
    expect(start).toHaveAttribute("title", "its 1 session at once is in use");
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "shell", worker: "mini" } }),
    );
  });

  it("names the worker in the Terminals list and the taskbar, and says when it can't be reached", async () => {
    const onMini: BlankTerminal = { ...shell, worker: "mini", unreachable: "2026-12-17T12:05:00Z" };
    installFakeApi({ repos: [placed], terminals: [onMini] });
    openLink();
    render(<App />);
    const list = await within(await showView("Terminals")).findByRole("list", { name: "Terminals" });
    const item = within(list).getByRole("listitem");
    expect(item).toHaveTextContent("on mini");
    expect(item).toHaveTextContent("worker unreachable");
    const bar = await screen.findByRole("toolbar", { name: "Windows" });
    const button = within(bar).getByRole("button", { name: `${shell.name} on mini` });
    // once: in the tag after the name, not in the name too
    expect(button.querySelector(".task-label")?.textContent).toBe(shell.name);
    expect(button.querySelector(".task-worker")?.textContent).toBe("mini");
  });
});
