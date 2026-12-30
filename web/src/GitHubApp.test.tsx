import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo as repoOf, state } from "./test/builders";

// The Code Factory GitHub App: Settings' Cloud tab shows whether it is installed, and where,
// with its install link; a repo without it says so, with the link, beside Where jobs run.

const INSTALL = "https://github.com/apps/code-factory-cloud/installations/new";
const alice = { login: "alice", id: 1234, relay: false, workers: true, workerLimit: 2 };

beforeEach(() => window.localStorage.clear());

async function openCloudSettings() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/cloud`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  return within(dialog).findByRole("region", { name: "Code Factory Cloud" });
}

describe("The Code Factory GitHub App in Settings", () => {
  it("says it isn't installed, with the install link", async () => {
    const api = installFakeApi(state({ accounts: [] }));
    api.cloud = { signedIn: true, account: { ...alice, app: { installed: false, repos: [], installUrl: INSTALL } }, accountPage: "https://cloud.example.net/account" };
    const section = await openCloudSettings();
    expect(await within(section).findByText(/The Code Factory GitHub App isn't installed/)).toBeInTheDocument();
    expect(within(section).getByRole("link", { name: "Install the Code Factory GitHub App" })).toHaveAttribute("href", INSTALL);
  });

  it("names the repos it is installed on, with the link to add more", async () => {
    const api = installFakeApi(state({ accounts: [] }));
    api.cloud = {
      signedIn: true,
      account: { ...alice, app: { installed: true, repos: ["acme/widgets", "acme/gadgets"], installUrl: INSTALL } },
      accountPage: "https://cloud.example.net/account",
    };
    const section = await openCloudSettings();
    expect(await within(section).findByText(/installed on acme\/widgets, acme\/gadgets/)).toBeInTheDocument();
    expect(within(section).getByRole("link", { name: "Change its repos" })).toHaveAttribute("href", INSTALL);
  });
});

describe("A repo without the Code Factory GitHub App", () => {
  const repo: RepoState = repoOf("acme/widgets", {
    autoRunsOn: ["my-workers", "mac"],
    machines: [
      { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0 },
      { worker: "forge", kind: "cloud-workers", sessionsAtOnce: 4, slotsHeld: 0, why: "the Code Factory GitHub App isn't installed on this repo" },
      { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0, pick: true },
    ],
    appMissing: { installUrl: INSTALL },
  });

  async function repoSettings(r: RepoState) {
    installFakeApi({ repos: [r] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    fireEvent.click(within(await screen.findByRole("region", { name: "acme/widgets" })).getByRole("button", { name: "Settings for acme/widgets" }));
    return screen.getByRole("dialog", { name: "Settings for acme/widgets" });
  }

  it("says beside Where jobs run that its jobs stay off cloud workers, with the install link", async () => {
    const form = await repoSettings(repo);
    const note = within(form).getByRole("note");
    expect(note).toHaveTextContent("stay off cloud workers");
    expect(within(note).getByRole("link", { name: "Install the Code Factory GitHub App on it" })).toHaveAttribute("href", INSTALL);
  });

  it("says nothing while it never uses workers, and what its jobs still run on otherwise", async () => {
    const form = await repoSettings({ ...repo, autoRunsOn: ["mac"], neverUseWorkers: true });
    expect(within(form).queryByRole("note")).toBeNull();
    fireEvent.click(within(form).getByRole("checkbox", { name: "Never use workers" }));
    expect(within(form).getByRole("note")).toHaveTextContent("stay off cloud workers, those you start by hand too.");
    const kind = (name: string) => fireEvent.click(within(within(form).getByRole("list", { name: "Where jobs run" })).getByRole("checkbox", { name }));
    kind("Cloud workers");
    expect(within(form).getByRole("note")).toHaveTextContent("stay off cloud workers: they run on the Mac.");
    kind("My workers");
    expect(within(form).getByRole("note")).toHaveTextContent("they run on your own workers and the Mac.");
    kind("The Mac");
    expect(within(form).getByRole("note")).toHaveTextContent("they run on your own workers only.");
    kind("My workers");
    expect(within(form).getByRole("note")).toHaveTextContent("stay off cloud workers, and wait in the queue.");
  });

  it("isn't there with the App installed", async () => {
    const form = await repoSettings({ ...repo, appMissing: undefined });
    expect(within(form).queryByRole("note")).toBeNull();
  });
});
