import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { CloudApp, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo as repoOf, state } from "./test/builders";
import { repoCard } from "./test/views";

// The Code Factory GitHub App: Settings' Cloud tab shows the repos it is installed on,
// with Select repos; a repo without it says so, with the link, beside Where jobs run.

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
  const signedIn = (app: CloudApp) => {
    installFakeApi(state({ accounts: [] })).cloud = { signedIn: true, account: { ...alice, app }, accountPage: "https://cloud.example.net/account" };
  };
  const expectSelectRepos = (section: HTMLElement) => {
    const link = within(section).getByRole("link", { name: "Select repos" });
    expect(link).toHaveAttribute("href", INSTALL);
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
  };

  it.each([
    ["not installed", false],
    ["installed on no repo", true],
  ])("says there are no repos yet, with Select repos: %s", async (_, installed) => {
    signedIn({ installed, repos: [], installUrl: INSTALL });
    const section = await openCloudSettings();
    expect(await within(section).findByText("No repos yet: jobs can't run here")).toBeInTheDocument();
    expectSelectRepos(section);
  });

  it("names the repos it is installed on, with Select repos", async () => {
    signedIn({ installed: true, repos: ["acme/widgets", "acme/gadgets"], installUrl: INSTALL });
    const section = await openCloudSettings();
    expect(await within(section).findByText("Runs jobs for acme/widgets, acme/gadgets")).toBeInTheDocument();
    expectSelectRepos(section);
  });

  it.each([[["acme/widgets"]], [[]]])("has no Select repos without an install address: %j", async (repos) => {
    signedIn({ installed: repos.length > 0, repos });
    const section = await openCloudSettings();
    await within(section).findByText(/Runs jobs for|No repos yet/);
    expect(within(section).queryByRole("link", { name: "Select repos" })).not.toBeInTheDocument();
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
    fireEvent.click(within(await repoCard("acme/widgets")).getByRole("button", { name: "Settings for acme/widgets" }));
    return screen.getByRole("dialog", { name: "Settings for acme/widgets" });
  }

  const appNote = (form: HTMLElement) => within(form).queryByText(/The Code Factory GitHub App isn't installed/);

  it("says beside Where jobs run that its jobs stay off cloud workers, with the install link", async () => {
    const form = await repoSettings(repo);
    const note = appNote(form)!;
    expect(note).toHaveTextContent("stay off cloud workers");
    expect(within(note).getByRole("link", { name: "Install the Code Factory GitHub App on it" })).toHaveAttribute("href", INSTALL);
  });

  it("says nothing while it never uses workers, and what its jobs still run on otherwise", async () => {
    const form = await repoSettings({ ...repo, autoRunsOn: ["mac"], neverUseWorkers: true });
    expect(appNote(form)).toBeNull();
    fireEvent.click(within(form).getByRole("checkbox", { name: "Never use workers" }));
    expect(appNote(form)!).toHaveTextContent("stay off cloud workers, those you start by hand too.");
    const kind = (name: string) => fireEvent.click(within(within(form).getByRole("list", { name: "Where jobs run" })).getByRole("checkbox", { name }));
    kind("Cloud workers");
    expect(appNote(form)!).toHaveTextContent("stay off cloud workers: they run on the Mac.");
    kind("My workers");
    expect(appNote(form)!).toHaveTextContent("they run on your own workers and the Mac.");
    kind("The Mac");
    expect(appNote(form)!).toHaveTextContent("they run on your own workers only.");
    kind("My workers");
    expect(appNote(form)!).toHaveTextContent("stay off cloud workers, and wait in the queue.");
  });

  it("isn't there with the App installed", async () => {
    const form = await repoSettings({ ...repo, appMissing: undefined });
    expect(appNote(form)).toBeNull();
  });
});
