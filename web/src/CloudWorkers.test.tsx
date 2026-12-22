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
  await within(section).findByText(/Other machines that run/);
  return section;
}

const poll = () => act(() => new Promise((r) => setTimeout(r, 1100)));
const posts = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "POST" && c.path === path);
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
    const form = within(section).getByRole("form", { name: "Add cloud worker" });
    expect(form).toHaveTextContent("up to 2");
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "forge" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add cloud worker" }));
    const list = await within(section).findByRole("list", { name: "Workers" });
    const card = await within(list).findByRole("listitem", { name: "forge" });
    expect(card).toHaveTextContent("Cloud worker");
    expect(card).toHaveTextContent("Creating");
    expect(posts(api, "/api/workers/cloud").map((c) => c.body)).toEqual([{ name: "forge" }]);

    setForge(api, { state: "checking" });
    await poll();
    expect(within(list).getByRole("listitem", { name: "forge" })).toHaveTextContent("Checking");

    setForge(api, { state: undefined, readiness: ready });
    await poll();
    expect(within(list).getByRole("listitem", { name: "forge" })).toHaveTextContent("Ready: linux/amd64, 8 CPUs");
  });

  it("says why adding was refused, as past the account's worker limit", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 1 };
    api.workerRefusal = refusals.cloudWorkerLimit;
    const section = await openWorkers();
    const form = within(section).getByRole("form", { name: "Add cloud worker" });
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "anvil" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add cloud worker" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.cloudWorkerLimit.error);
  });

  it("offers no Add cloud worker when the account doesn't include them, and says so", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: false, limit: 0 };
    const section = await openWorkers();
    expect(section).toHaveTextContent("Your Code Factory Cloud account doesn't include cloud workers");
    expect(within(section).getByRole("link", { name: "the Cloud tab" })).toHaveAttribute("href", "#/settings/cloud");
    expect(within(section).queryByRole("form", { name: "Add cloud worker" })).not.toBeInTheDocument();
  });

  it("offers no Add cloud worker when the Mac isn't signed in to Code Factory Cloud", async () => {
    installFakeApi(noRepos);
    const section = await openWorkers();
    expect(within(section).queryByRole("form", { name: "Add cloud worker" })).not.toBeInTheDocument();
  });

  it("removes a cloud worker", async () => {
    const api = installFakeApi(noRepos);
    api.workers.cloud = { included: true, limit: 2 };
    api.workers.workers = [worker({ alias: "forge", cloud: true, readiness: ready })];
    const section = await openWorkers();
    const card = within(await within(section).findByRole("list", { name: "Workers" })).getByRole("listitem", { name: "forge" });
    fireEvent.click(within(card).getByRole("button", { name: "Remove" }));
    await within(section).findByText("Removed forge.");
    expect(posts(api, "/api/worker/remove").map((c) => c.body)).toEqual([{ alias: "forge" }]);
    expect(within(section).queryByRole("list", { name: "Workers" })).not.toBeInTheDocument();
  });

  it("shows a remote device the cloud worker, but no Add cloud worker or Remove", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    api.workers = { ...api.workers, canEdit: false, workers: [worker({ alias: "forge", cloud: true, readiness: ready })] };
    const section = await openWorkers();
    const card = within(await within(section).findByRole("list", { name: "Workers" })).getByRole("listitem", { name: "forge" });
    expect(card).toHaveTextContent("Cloud worker");
    expect(within(card).queryByRole("button", { name: "Remove" })).not.toBeInTheDocument();
    expect(within(section).queryByRole("form", { name: "Add cloud worker" })).not.toBeInTheDocument();
  });
});
