import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { Readiness } from "./api";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { remote as remoteOf, state, worker } from "./test/builders";
import { refusals } from "./test/refusals";

const noRepos = state({ accounts: [] });
const ready: Readiness = { status: "ready", os: "linux", arch: "amd64", cpus: 8, checked: "2026-12-18T12:00:00Z" };

beforeEach(() => window.localStorage.clear());

async function openWorkers() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/workers`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  const section = await within(dialog).findByRole("region", { name: "Workers" });
  await within(section).findByRole("list", { name: "Machines" });
  return section;
}

const poll = () => act(() => new Promise((r) => setTimeout(r, 1100)));
const posts = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "POST" && c.path === path);
// openMachine opens a machine's details, and openAdd the form that adds one.
const openMachine = (section: HTMLElement, name: string) => {
  const row = within(section).getByRole("listitem", { name });
  fireEvent.click(within(row).getByRole("button", { name: new RegExp(`^${name}`) }));
  return row;
};
const openAdd = (section: HTMLElement) => fireEvent.click(within(section).getByRole("button", { name: "Add a machine" }));
const setForge = (api: FakeApi, more: Parameters<typeof worker>[0]) => {
  api.workers = { ...api.workers, workers: api.workers.workers.map((w) => (w.alias === "forge" ? { ...w, ...more } : w)) };
};

// Cloud workers in Settings › Workers: Add cloud worker while signed in to an account that includes them, the
// card going Creating, Checking, then Ready, and Remove.
describe("Cloud workers", () => {
  it("adds a cloud worker by name: its card shows Creating, then Checking, then its readiness", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 2 };
    const section = await openWorkers();
    openAdd(section);
    const form = within(section).getByRole("form", { name: "Add cloud worker" });
    expect(form).toHaveTextContent("up to 2");
    expect(form).toHaveTextContent("billed by subscription plus usage");
    expect(form).not.toHaveTextContent("$");
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "forge" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add cloud worker" }));
    const list = await within(section).findByRole("list", { name: "Machines" });
    const card = await within(list).findByRole("listitem", { name: "forge" });
    expect(card).toHaveTextContent("Cloud worker");
    // It opens by itself, as just added.
    expect(within(card).getByRole("button", { name: /^forge/, expanded: true })).toHaveTextContent("Setting up");
    expect(card).toHaveTextContent("Creating");
    expect(posts(api, "/api/workers/cloud").map((c) => c.body)).toEqual([{ name: "forge" }]);

    setForge(api, { state: "checking" });
    await poll();
    expect(within(list).getByRole("listitem", { name: "forge" })).toHaveTextContent("Checking");

    setForge(api, { state: undefined, readiness: ready });
    await poll();
    expect(within(list).getByRole("listitem", { name: "forge" })).toHaveTextContent("Linux, amd64, 8 CPUs");
  });

  it("says why adding was refused, as past the account's worker limit", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 1 };
    api.workerRefusal = refusals.cloudWorkerLimit;
    const section = await openWorkers();
    openAdd(section);
    const form = within(section).getByRole("form", { name: "Add cloud worker" });
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "anvil" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add cloud worker" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.cloudWorkerLimit.error);
  });

  it("says nothing about cloud workers when the account doesn't include them", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: false, limit: 0 };
    const section = await openWorkers();
    openAdd(section);
    expect(within(section).getByRole("form", { name: "Connect a machine" })).toBeInTheDocument();
    expect(section).not.toHaveTextContent(/cloud/i);
  });

  it("offers no Add cloud worker when the Mac isn't signed in to Code Factory Cloud", async () => {
    installFakeApi(noRepos);
    const section = await openWorkers();
    openAdd(section);
    expect(section).not.toHaveTextContent(/cloud/i);
  });

  it("shows a cloud worker's usage this month on its line, and Needs you while it takes no jobs, with why inside", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({ alias: "forge", cloud: true, usageCents: 1840, readiness: ready }),
      worker({ alias: "anvil", cloud: true, readiness: ready, unavailable: "the spend cap is reached" }),
    ];
    const section = await openWorkers();
    expect(within(section).getByRole("button", { name: /^forge Ready/ })).toHaveTextContent("Cloud worker · $18.40 this month");
    expect(within(section).getByRole("button", { name: /^anvil Needs you/ })).toBeInTheDocument();
    expect(openMachine(section, "anvil")).toHaveTextContent("Takes no jobs: the spend cap is reached");
  });

  it("removes a cloud worker, after saying its disk goes too", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 2 };
    api.workers.workers = [worker({ alias: "forge", cloud: true, readiness: ready })];
    const section = await openWorkers();
    const card = openMachine(section, "forge");
    fireEvent.click(within(card).getByRole("button", { name: "Remove" }));
    const ask = within(card).getByRole("alertdialog", { name: "Remove forge?" });
    expect(ask).toHaveAccessibleDescription("The worker and its disk are deleted at Code Factory Cloud. This can't be undone.");
    expect(posts(api, "/api/worker/remove")).toEqual([]);
    fireEvent.click(within(ask).getByRole("button", { name: "Remove" }));
    await within(section).findByText("Removed forge.");
    expect(posts(api, "/api/worker/remove").map((c) => c.body)).toEqual([{ alias: "forge" }]);
    expect(within(section).queryByRole("listitem", { name: "forge" })).not.toBeInTheDocument();
  });

  it.each([
    ["being created", { state: "creating" }],
    ["that failed", { state: "failed", error: "no room" }],
  ] as const)("asks before removing a cloud worker %s", async (_, state) => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "forge", cloud: true, ...state })];
    const section = await openWorkers();
    const card = openMachine(section, "forge");
    fireEvent.click(within(card).getByRole("button", { name: "Remove" }));
    expect(within(card).getByRole("alertdialog", { name: "Remove forge?" })).toHaveTextContent("its disk are deleted");
    expect(posts(api, "/api/worker/remove")).toEqual([]);
  });

  it("shows a remote device the cloud worker, but no Add cloud worker or Remove", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    api.workers = { ...api.workers, canEdit: false, workers: [worker({ alias: "forge", cloud: true, readiness: ready })] };
    const section = await openWorkers();
    const card = openMachine(section, "forge");
    expect(card).toHaveTextContent("Cloud worker");
    expect(within(card).queryByRole("button", { name: "Remove" })).not.toBeInTheDocument();
    expect(within(section).queryByRole("button", { name: "Add a machine" })).not.toBeInTheDocument();
  });
});
