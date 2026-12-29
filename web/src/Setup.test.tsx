import { readFileSync } from "node:fs";
import { join } from "node:path";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account, Setup } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { account as accountOf, repo as repoOf } from "./test/builders";
import { clickFinish, typeFolder, typeName } from "./test/wizard";

const defaultAccount: Account[] = [accountOf({ checked: false, loggedIn: false })];

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

// openRepoStep opens the wizard at its last step, the first repo.
async function openRepoStep() {
  openLink();
  render(<App />);
  const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
  fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
  return wizard;
}

describe("The setup wizard", () => {
  it("is what the page shows while the config is missing, instead of the console", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(within(wizard).getByRole("heading", { name: "Claude account" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add repo" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Pause all starting" })).not.toBeInTheDocument();
  });

  it("finishes with the first repo's GitHub name, sessions at once and only assigned to me, then shows the console", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    expect(within(wizard).queryByRole("combobox", { name: "Account" })).not.toBeInTheDocument();
    typeName(wizard, "acme/gears");
    fireEvent.change(within(wizard).getByLabelText("Sessions at once"), { target: { value: "2" } });
    fireEvent.click(within(wizard).getByRole("checkbox", { name: "Only assigned to me" }));
    await clickFinish(wizard);

    const p = await screen.findByRole("region", { name: "acme/gears" });
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/setup",
      token: FAKE_TOKEN,
      body: { accounts: [], repo: { name: "acme/gears", sessionsAtOnce: 2, issuesPerGroup: 5, account: "", onlyAssignedToMe: true }, sessionsAtOnce: 0, implementersAtOnce: 5 },
    });
    expect(within(p).getByRole("checkbox", { name: "Auto" })).not.toBeChecked();
    expect(within(p).getByText("Merge: Ask")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Set up Code Factory" })).not.toBeInTheDocument();
  });

  it("lists the repos to pick the first one from", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.gitHubRepos = ["acme/gears", "me/dotfiles"];
    const wizard = await openRepoStep();
    typeName(wizard, "gea");
    fireEvent.click(await within(wizard).findByRole("option", { name: "acme/gears" }));
    expect(within(wizard).getByLabelText("GitHub name")).toHaveValue("acme/gears");
    await clickFinish(wizard);
    await screen.findByRole("region", { name: "acme/gears" });
    expect(api.calls.find((c) => c.path === "/api/setup")?.body).toMatchObject({ repo: { name: "acme/gears" } });
  });

  it("finishes with a folder the user has already, and then sends no name", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    const wizard = await openRepoStep();
    typeName(wizard, "acme/other");
    typeFolder(wizard, "/code/gears");
    expect(within(wizard).queryByLabelText("GitHub name")).not.toBeInTheDocument();
    await clickFinish(wizard);
    await screen.findByRole("region", { name: "acme/gears" });
    expect((api.calls.find((c) => c.path === "/api/setup")?.body as Setup).repo).toEqual({
      folder: "/code/gears", sessionsAtOnce: 1, issuesPerGroup: 5, account: "", onlyAssignedToMe: false,
    });
  });

  it("says when gh isn't signed in, and still takes a folder", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.gitHubReposRefusal = refusals.gitHubReposSignedOut;
    const wizard = await openRepoStep();
    expect(await within(wizard).findByText(/gh isn't signed in to GitHub on the Mac/)).toHaveTextContent("gh auth login");
    typeFolder(wizard, "/code/gears");
    expect(within(wizard).queryByText(/gh isn't signed in/)).not.toBeInTheDocument();
    await clickFinish(wizard);
    expect(await screen.findByRole("region", { name: "acme/gears" })).toBeInTheDocument();
  });

  it("shows a refused name in place and keeps everything typed", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.setupRefusal = refusals.addRepoNotOnGitHub;
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addWizardAccount(wizard, "work", "~/.claude-work");
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/typo");
    fireEvent.change(within(wizard).getByLabelText("Sessions at once"), { target: { value: "3" } });
    fireEvent.change(within(wizard).getByRole("combobox", { name: "Account" }), { target: { value: "work" } });
    fireEvent.change(within(wizard).getByLabelText("Implementers at once for the Mac"), { target: { value: "4" } });
    await clickFinish(wizard);
    expect(await within(wizard).findByRole("alert")).toHaveTextContent(refusals.addRepoNotOnGitHub.error);
    expect(within(wizard).getByLabelText("GitHub name")).toHaveValue("acme/typo");
    expect(within(wizard).getByLabelText("Sessions at once")).toHaveValue(3);
    expect(within(wizard).getByRole("combobox", { name: "Account" })).toHaveValue("work");
    expect(within(wizard).getByLabelText("Implementers at once for the Mac")).toHaveValue(4);

    api.setupRefusal = undefined;
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    expect(await screen.findByRole("region", { name: "acme/gears" })).toBeInTheDocument();
  });

  it("fills the Mac's numbers in with what is suggested, says from what, and sends them as they were left", async () => {
    for (const [change, sent] of [
      [{}, { sessionsAtOnce: 2, implementersAtOnce: 3 }],
      [{ sessions: "", implementers: "4" }, { sessionsAtOnce: 0, implementersAtOnce: 4 }],
    ] as const) {
      const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
      api.macSuggestion = { suggested: { sessions: 2, implementers: 3 }, suggestedFrom: "8 CPUs and 16 GB of memory" };
      openLink();
      render(<App />);
      const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
      fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
      const sessions = within(wizard).getByLabelText("Sessions at once for the Mac");
      const implementers = within(wizard).getByLabelText("Implementers at once for the Mac");
      await waitFor(() => expect(sessions).toHaveValue(2));
      expect(implementers).toHaveValue(3);
      expect(within(wizard).getByRole("group", { name: "This Mac" })).toHaveTextContent("Suggested from its 8 CPUs and 16 GB of memory");
      expect(within(wizard).queryByRole("button", { name: "Test capacity" })).not.toBeInTheDocument();
      if ("sessions" in change) {
        fireEvent.change(sessions, { target: { value: change.sessions } });
        fireEvent.change(implementers, { target: { value: change.implementers } });
      }
      typeName(wizard, "acme/gears");
      await clickFinish(wizard);
      await screen.findByRole("region", { name: "acme/gears" });
      expect(api.calls.find((c) => c.path === "/api/setup")?.body).toMatchObject(sent);
      cleanup();
    }
  });

  it("fills them in with the defaults when nothing is suggested", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    expect(within(wizard).getByLabelText("Sessions at once for the Mac")).toHaveValue(null);
    expect(within(wizard).getByLabelText("Implementers at once for the Mac")).toHaveValue(5);
    await waitFor(() => expect(within(wizard).getByRole("group", { name: "This Mac" })).toHaveTextContent("these are the defaults"));
  });

  it("waits with Finish setup until it knows what is suggested for the Mac", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.macSuggestion = { suggested: { sessions: 2, implementers: 3 }, suggestedFrom: "8 CPUs and 16 GB of memory" };
    let answer = () => {};
    api.holdMacSuggestion = new Promise((resolve) => (answer = resolve));
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    const mac = within(wizard).getByRole("group", { name: "This Mac" });
    expect(mac).toHaveTextContent("Reading its CPUs and memory…");
    expect(mac).not.toHaveTextContent("couldn't be read");
    expect(within(wizard).getByRole("button", { name: "Finish setup" })).toBeDisabled();
    answer();
    await waitFor(() => expect(within(wizard).getByRole("button", { name: "Finish setup" })).toBeEnabled());
    expect(within(wizard).getByLabelText("Sessions at once for the Mac")).toHaveValue(2);
  });

  it("shows a refused folder in place and stays on the wizard", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: defaultAccount });
    api.setupRefusal = refusals.setupNotACheckout;
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeFolder(wizard, "/tmp/not-a-repo");
    await clickFinish(wizard);
    expect(await within(wizard).findByRole("alert")).toHaveTextContent(refusals.setupNotACheckout.error);
    expect(within(wizard).getByLabelText("Folder")).toHaveValue("/tmp/not-a-repo");
  });

  it("says it found the Claude login, with its plan, and opens no account form", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.defaultAccount = accountOf({ plan: "max" });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(await within(wizard).findByText(/Found your Claude login \(~\/\.claude\), on the max plan/)).toBeInTheDocument();
    expect(within(wizard).queryByLabelText("Name")).not.toBeInTheDocument();
    expect(within(wizard).getByRole("button", { name: "Add another account" })).toBeInTheDocument();
    expect(within(wizard).queryByRole("button", { name: "Skip" })).not.toBeInTheDocument();
  });

  it("says when the Claude login isn't signed in, and offers Sign in rather than a command", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.defaultAccount = accountOf({ loggedIn: false });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(await within(wizard).findByText(/isn't signed in/)).not.toHaveTextContent("/login");
    expect(within(wizard).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  it("says when it couldn't check the Claude login, and why", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.defaultAccount = accountOf({ error: "claude: not found", loggedIn: false });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(await within(wizard).findByText(/couldn't check your Claude login: claude: not found/)).toBeInTheDocument();
  });

  it("adds named accounts, offers them for the first repo, and finishes with both in one request", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addWizardAccount(wizard, "work", "~/.claude-work");
    addWizardAccount(wizard, "home", "~/.claude-home");
    expect(within(wizard).getByRole("listitem", { name: "work" })).toHaveTextContent("~/.claude-work");
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));

    const account = within(wizard).getByRole("combobox", { name: "Account" });
    expect(within(account).getAllByRole("option").map((o) => o.textContent)).toEqual(["default account", "work", "home"]);
    fireEvent.change(account, { target: { value: "work" } });
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);

    await screen.findByRole("region", { name: "acme/gears" });
    expect(api.calls.filter((c) => c.method === "POST")).toEqual([
      {
        method: "POST",
        path: "/api/setup",
        token: FAKE_TOKEN,
        body: {
          accounts: [
            { name: "work", configDir: "~/.claude-work" },
            { name: "home", configDir: "~/.claude-home" },
          ],
          repo: { name: "acme/gears", sessionsAtOnce: 1, issuesPerGroup: 5, account: "work", onlyAssignedToMe: false },
          sessionsAtOnce: 0,
          implementersAtOnce: 5,
        },
      },
    ]);
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    const settings = await screen.findByRole("dialog", { name: "Settings" });
    expect(within(within(settings).getByRole("region", { name: "Accounts" })).getByRole("listitem", { name: "work" })).toBeInTheDocument();
  });

  it("chooses a named account's config folder in the picker", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [], canChooseFolder: true });
    api.folderPick = { folder: "/Users/me/.claude-work" };
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Add another account" }));
    const form = within(wizard).getByRole("form", { name: "Add account" });
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "work" } });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    fireEvent.click(within(form).getByRole("button", { name: "Choose…" }));
    await waitFor(() => expect(within(form).getByLabelText("Config folder")).toHaveValue("/Users/me/.claude-work"));
    expect(within(form).getByLabelText("Name")).toHaveValue("work");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/choose-folder", token: FAKE_TOKEN, body: { start: "", kind: "config" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    expect(within(wizard).getByRole("listitem", { name: "work" })).toHaveTextContent("/Users/me/.claude-work");
  });

  it("offers the Claude config folders it found as accounts, added with one click like a typed one", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.claudeFolders = [
      { configDir: "~/.claude-work", suggestedName: "work" },
      { configDir: "~/.claude.personal", suggestedName: "personal" },
    ];
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    const work = await within(wizard).findByRole("group", { name: "Found ~/.claude-work" });
    expect(within(work).getByLabelText("Name for ~/.claude-work")).toHaveValue("work");
    expect(within(wizard).getByRole("group", { name: "Found ~/.claude.personal" })).toBeInTheDocument();
    fireEvent.click(within(work).getByRole("button", { name: "Add ~/.claude-work" }));

    expect(within(wizard).getByRole("listitem", { name: "work" })).toHaveTextContent("~/.claude-work");
    expect(within(wizard).queryByRole("group", { name: "Found ~/.claude-work" })).not.toBeInTheDocument();
    expect(within(wizard).getByRole("button", { name: "Add another account" })).toBeInTheDocument();
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    await screen.findByRole("region", { name: "acme/gears" });
    expect(api.calls.find((c) => c.path === "/api/setup")?.body).toMatchObject({ accounts: [{ name: "work", configDir: "~/.claude-work" }] });
  });

  it("stops offering a found folder once an account was typed in for the same folder, written another way", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.claudeFolders = [{ configDir: "~/.claude-work", suggestedName: "work" }];
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    await within(wizard).findByRole("group", { name: "Found ~/.claude-work" });
    addWizardAccount(wizard, "job", "~/.claude-work//");
    expect(within(wizard).getByRole("listitem", { name: "job" })).toBeInTheDocument();
    expect(within(wizard).queryByRole("group", { name: "Found ~/.claude-work" })).not.toBeInTheDocument();
  });

  it("adds a found folder under a name the user changed it to", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.claudeFolders = [{ configDir: "~/.claude-work", suggestedName: "work" }];
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    const work = await within(wizard).findByRole("group", { name: "Found ~/.claude-work" });
    fireEvent.change(within(work).getByLabelText("Name for ~/.claude-work"), { target: { value: "job" } });
    fireEvent.click(within(work).getByRole("button", { name: "Add ~/.claude-work" }));
    expect(within(wizard).getByRole("listitem", { name: "job" })).toHaveTextContent("~/.claude-work");
  });

  it("asks for a name when a found folder's name would be refused, and checks it like a typed one", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.claudeFolders = [
      { configDir: "~/.claude-default", suggestedName: "" },
      { configDir: "~/.claude-work", suggestedName: "work" },
    ];
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    await within(wizard).findByRole("group", { name: "Found ~/.claude-work" });
    addWizardAccount(wizard, "work", "/elsewhere/claude");
    // work is taken now: the found ~/.claude-work asks for a name instead.
    const found = within(wizard).getByRole("group", { name: "Found ~/.claude-work" });
    expect(within(found).getByLabelText("Name for ~/.claude-work")).toHaveValue("");
    fireEvent.click(within(found).getByRole("button", { name: "Add ~/.claude-work" }));
    expect(within(found).getByRole("alert")).toHaveTextContent("letters, digits, - and _");
    fireEvent.change(within(found).getByLabelText("Name for ~/.claude-work"), { target: { value: "work" } });
    await waitFor(() => expect(within(found).getByRole("button", { name: "Add ~/.claude-work" })).toBeEnabled());
    fireEvent.click(within(found).getByRole("button", { name: "Add ~/.claude-work" }));
    expect(within(found).getByRole("alert")).toHaveTextContent("there is already an account named work");

    const def = within(wizard).getByRole("group", { name: "Found ~/.claude-default" });
    expect(within(def).getByLabelText("Name for ~/.claude-default")).toHaveValue("");
    fireEvent.change(within(def).getByLabelText("Name for ~/.claude-default"), { target: { value: "default" } });
    fireEvent.click(within(def).getByRole("button", { name: "Add ~/.claude-default" }));
    expect(within(def).getByRole("alert")).toHaveTextContent('"default" names the default account');
    expect(within(wizard).getAllByRole("listitem")).toHaveLength(1);
  });

  it("says a name is enough for another account, also for one used by signing out and in, in the desktop app or on claude.ai", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(wizard).toHaveTextContent("Give the account a name: Code Factory makes its folder and signs it in.");
    expect(wizard).toHaveTextContent(/signing out and in again in Claude Code has no folder of its own/);
    expect(wizard).toHaveTextContent(/only in the Claude desktop app or on claude\.ai/);
    expect(wizard).not.toHaveTextContent("CLAUDE_CONFIG_DIR");
  });

  it("offers no found folders when there are none, and says a name is all that's needed", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(await within(wizard).findByText(/No other Claude folder was found on the Mac.*a name is all/)).toBeInTheDocument();
    expect(within(wizard).queryByRole("group")).not.toBeInTheDocument();
    expect(within(wizard).getByRole("button", { name: "Add another account" })).toBeInTheDocument();
    expect(within(wizard).getByRole("button", { name: "Next" })).toBeInTheDocument();
  });

  it("doesn't say none was found when the look for folders failed, and still adds by name", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.claudeFoldersRefusal = { status: 500, error: "reading the home folder: permission denied" };
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    await within(wizard).findByText(/Found your Claude login/);
    expect(within(wizard).queryByText(/No other Claude folder/)).not.toBeInTheDocument();
    fireEvent.click(within(wizard).getByRole("button", { name: "Add another account" }));
    fireEvent.change(within(wizard).getByLabelText("Name"), { target: { value: "work" } });
    fireEvent.click(within(wizard).getByRole("button", { name: "Add" }));
    const work = within(wizard).getByRole("listitem", { name: "work" });
    await within(work).findByRole("link", { name: /sign-in page/ });
    expect(work).toHaveTextContent(/sign in there as the account you're adding, work/);
  });

  it("checks whether an added found folder is signed in, and offers Sign in without starting it when it isn't", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.claudeFolders = [
      { configDir: "~/.claude-work", suggestedName: "work" },
      { configDir: "~/.claude-play", suggestedName: "play" },
    ];
    api.signedInFolders = ["~/.claude-work"];
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(await within(wizard).findByRole("button", { name: "Add ~/.claude-work" }));
    fireEvent.click(within(wizard).getByRole("button", { name: "Add ~/.claude-play" }));
    expect(await within(within(wizard).getByRole("listitem", { name: "work" })).findByText(/already signed in/)).toBeInTheDocument();
    expect(await within(within(wizard).getByRole("listitem", { name: "play" })).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(api.loginRuns).toBe(0);
  });

  it("goes back from the repo step to the accounts step, keeping both steps' entries", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addWizardAccount(wizard, "work", "~/.claude-work");
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/gears");
    fireEvent.click(within(wizard).getByRole("button", { name: "Back" }));

    expect(within(wizard).getByRole("heading", { name: "Claude account" })).toBeInTheDocument();
    expect(within(wizard).getByRole("listitem", { name: "work" })).toBeInTheDocument();
    fireEvent.click(within(wizard).getByRole("button", { name: "Remove work" }));
    expect(within(wizard).queryByRole("listitem", { name: "work" })).not.toBeInTheDocument();
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    expect(within(wizard).getByLabelText("GitHub name")).toHaveValue("acme/gears");
    expect(within(wizard).queryByRole("combobox", { name: "Account" })).not.toBeInTheDocument();
  });

  it("refuses an account name the config's checks refuse, in place, and adds nothing", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addWizardAccount(wizard, "default", "~/.claude-x");
    expect(within(wizard).getByRole("alert")).toHaveTextContent('"default" names the default account');
    fireEvent.change(within(wizard).getByLabelText("Name"), { target: { value: "my work" } });
    fireEvent.click(within(wizard).getByRole("button", { name: "Add" }));
    expect(within(wizard).getByRole("alert")).toHaveTextContent("letters, digits, - and _");
    fireEvent.change(within(wizard).getByLabelText("Name"), { target: { value: "work" } });
    fireEvent.click(within(wizard).getByRole("button", { name: "Add" }));
    addWizardAccount(wizard, "work", "~/.claude-other");
    expect(within(wizard).getByRole("alert")).toHaveTextContent("there is already an account named work");
    expect(within(wizard).getAllByRole("listitem")).toHaveLength(1);
    expect(api.calls.filter((c) => c.method === "POST")).toEqual([]);
  });

  it("refuses an account at the default account's folder, ~/.claude, in place, and adds nothing", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    for (const dir of ["~/.claude", "~/.claude/", "~/./.claude"]) {
      addWizardAccount(wizard, "personal", dir);
      expect(within(wizard).getByRole("alert")).toHaveTextContent("default account");
      expect(within(wizard).queryByRole("listitem", { name: "personal" })).not.toBeInTheDocument();
    }
    fireEvent.change(within(wizard).getByLabelText("Config folder"), { target: { value: "~/.claude-work" } });
    fireEvent.click(within(wizard).getByRole("button", { name: "Add" }));
    expect(within(wizard).getByRole("listitem", { name: "personal" })).toBeInTheDocument();
    expect(api.calls.filter((c) => c.method === "POST")).toEqual([]);
  });

  it("shows the server's refusal of an account at Finish in place", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.setupRefusal = refusals.setupAccountTwice;
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addWizardAccount(wizard, "work", "~/.claude-work");
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/widgets");
    await clickFinish(wizard);
    expect(await within(wizard).findByRole("alert")).toHaveTextContent(refusals.setupAccountTwice.error);
    expect(screen.getByRole("region", { name: "Set up Code Factory" })).toBeInTheDocument();
  });

  it("isn't shown once a config is loaded", async () => {
    installFakeApi({ config: { status: "loaded" }, repos: [], accounts: defaultAccount });
    openLink();
    render(<App />);
    expect(await screen.findByRole("button", { name: "Add repo" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Set up Code Factory" })).not.toBeInTheDocument();
  });
});

describe("The setup screen", () => {
  const invalid = { status: "invalid" as const, error: "/home/me/.config/code-factory/config.json: unexpected end of JSON input", path: "/home/me/.config/code-factory/config.json" };

  it("is what the page shows while the config file is invalid, with its path and the error", async () => {
    installFakeApi({ config: invalid, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const setup = await screen.findByRole("region", { name: "The config file failed to load" });
    expect(within(setup).getByText(invalid.path)).toBeInTheDocument();
    expect(within(setup).getByText(invalid.error)).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Set up Code Factory" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add repo" })).not.toBeInTheDocument();
  });

  it("reloads the file and shows the console once it loads", async () => {
    const api = installFakeApi({ config: invalid, repos: [], accounts: defaultAccount });
    api.reloadsTo = { config: { status: "loaded" }, repos: [repoOf("acme/widgets")] };
    openLink();
    render(<App />);
    const setup = await screen.findByRole("region", { name: "The config file failed to load" });
    fireEvent.click(within(setup).getByRole("button", { name: "Reload" }));
    expect(await screen.findByRole("region", { name: "acme/widgets" })).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/config/reload", token: FAKE_TOKEN, body: {} });
    expect(screen.queryByRole("region", { name: "The config file failed to load" })).not.toBeInTheDocument();
  });

  it("shows the new error when a reloaded file still fails", async () => {
    const api = installFakeApi({ config: invalid, repos: [], accounts: [] });
    api.reloadsTo = { config: { ...invalid, error: "repo 1: name \"x\" isn't owner/name" } };
    openLink();
    render(<App />);
    const setup = await screen.findByRole("region", { name: "The config file failed to load" });
    fireEvent.click(within(setup).getByRole("button", { name: "Reload" }));
    expect(await within(setup).findByText("repo 1: name \"x\" isn't owner/name")).toBeInTheDocument();
  });

  it("starts fresh only after a confirmation, then finishes the wizard replacing the file", async () => {
    const api = installFakeApi({ config: invalid, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const setup = await screen.findByRole("region", { name: "The config file failed to load" });
    fireEvent.click(within(setup).getByRole("button", { name: "Start fresh" }));
    expect(screen.queryByRole("region", { name: "Set up Code Factory" })).not.toBeInTheDocument();
    fireEvent.click(within(setup).getByRole("button", { name: "Cancel" }));
    fireEvent.click(within(setup).getByRole("button", { name: "Start fresh" }));
    fireEvent.click(within(setup).getByRole("button", { name: "Replace the config file" }));

    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(within(wizard).getByText(/Finishing replaces the config file that failed to load/)).toBeInTheDocument();
    addWizardAccount(wizard, "work", "/home/me/.claude-work");
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    expect(await screen.findByRole("region", { name: "acme/gears" })).toBeInTheDocument();
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/setup",
      token: FAKE_TOKEN,
      body: { accounts: [{ name: "work", configDir: "/home/me/.claude-work" }], startFresh: true, repo: { name: "acme/gears", sessionsAtOnce: 1, issuesPerGroup: 5, account: "", onlyAssignedToMe: false }, sessionsAtOnce: 0, implementersAtOnce: 5 },
    });
  });
});

// The wizard's Add account asks for a name and signs in, as Settings' does.
describe("Adding an account by its name in the setup wizard", () => {
  function addByName(wizard: HTMLElement, name: string) {
    fireEvent.click(within(wizard).getByRole("button", { name: "Add another account" }));
    const form = within(wizard).getByRole("form", { name: "Add account" });
    expect(within(form).queryByLabelText("Config folder")).not.toBeInTheDocument();
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: name } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
  }

  it("gives it ~/.claude-<name>, starts Sign in at once, and saves that folder at Finish", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addByName(wizard, "work");
    const w = within(wizard).getByRole("listitem", { name: "work" });
    expect(w).toHaveTextContent("~/.claude-work");
    expect(await within(w).findByRole("link", { name: /sign-in page/ })).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/login", token: FAKE_TOKEN, body: { configDir: "~/.claude-work" } });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    await waitFor(() =>
      expect(api.calls.find((c) => c.path === "/api/setup")?.body).toMatchObject({ accounts: [{ name: "work", configDir: "~/.claude-work" }] }),
    );
  });

  it("adds it signed in, with no sign-in, when claude is signed in to its folder already", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.signedInFolders = ["~/.claude-work"];
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addByName(wizard, "work");
    const w = within(wizard).getByRole("listitem", { name: "work" });
    expect(await within(w).findByText(/already signed in/)).toBeInTheDocument();
    expect(within(w).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
    expect(api.loginRuns).toBe(0);
  });

  it("refuses a second account on one folder, whatever its case", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addWizardAccount(wizard, "work", "~/.claude-work");
    addWizardAccount(wizard, "job", "~/.Claude-Work/");
    expect(within(wizard).getByRole("alert")).toHaveTextContent("accounts work and job share the config folder");
    expect(within(wizard).queryByRole("listitem", { name: "job" })).not.toBeInTheDocument();
  });
});

// addWizardAccount fills in the wizard's account form and adds the account.
function addWizardAccount(wizard: HTMLElement, name: string, configDir: string) {
  const add = within(wizard).queryByRole("button", { name: "Add another account" });
  if (add) fireEvent.click(add);
  fireEvent.change(within(wizard).getByLabelText("Name"), { target: { value: name } });
  const existing = within(wizard).getByRole("checkbox", { name: "Use a folder that's already signed in" });
  if (!(existing as HTMLInputElement).checked) fireEvent.click(existing);
  fireEvent.change(within(wizard).getByLabelText("Config folder"), { target: { value: configDir } });
  fireEvent.click(within(wizard).getByRole("button", { name: "Add" }));
}

// The wizard isn't in a modal, so Settings' account list rules don't reach it: its lists have classes of their own. jsdom
// lays nothing out, so these read the classes and their rules; the gaps themselves are checked in a browser.
describe("The gaps in the setup wizard's Claude account step", () => {
  const css = readFileSync(join(process.cwd(), "src/console.css"), "utf8");
  const rule = (selector: string) => css.split(`\n${selector} {`)[1]?.split("}")[0];

  it("sets each added account apart from the next, and the list from what follows it", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    addWizardAccount(wizard, "work", "~/.claude-work");
    expect(within(wizard).getByRole("listitem", { name: "work" }).parentElement).toHaveClass("setup-accounts");
    expect(rule(".setup-accounts")).toMatch(/margin-bottom: var\(--s4\)/);
    expect(rule(".setup-accounts > li")).toMatch(/padding: var\(--s3\) 0;\s*border-top: 1px solid var\(--border\)/);
    expect(rule(".setup-accounts > li:first-child")).toMatch(/padding-top: 0;\s*border-top: 0/);
    expect(rule(".setup-accounts > li > :is(p, div)")).toMatch(/margin: var\(--s2\) 0 0/);
  });

  it("sets the default account's Sign in apart from the paragraph below it", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.defaultAccount = accountOf({ loggedIn: false });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    const signIn = await within(wizard).findByRole("button", { name: "Sign in" });
    expect(signIn.closest(".setup-default-login")).not.toBeNull();
    expect(rule(".setup-default-login")).toMatch(/margin-bottom: var\(--s3\)/);
  });
});

describe("The setup panels' width", () => {
  const css = readFileSync(join(process.cwd(), "src/console.css"), "utf8");

  it("caps the setup class at the guide's width, centred, in the stylesheet", () => {
    const rule = css.match(/\nmain > section\.setup\s*\{([^}]*)\}/);
    expect(rule?.[1]).toMatch(/max-width:\s*52rem/);
    expect(rule?.[1]).toMatch(/margin-inline:\s*auto/);
  });

  it("puts the wizard under that cap on both steps", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(wizard).toHaveClass("setup");
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    expect(within(wizard).getByLabelText("GitHub name")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Set up Code Factory" })).toHaveClass("setup");
  });

  it("puts the config problem screen under it too", async () => {
    installFakeApi({ config: { status: "invalid", error: "bad", path: "/x/config.json" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    expect(await screen.findByRole("region", { name: "The config file failed to load" })).toHaveClass("setup");
  });

  it("offers Open Code Factory at login inside the app, checked, and sends it with Finish setup", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [], openAtLogin: true });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    const box = within(wizard).getByRole("checkbox", { name: "Open Code Factory at login" });
    expect(box).toBeChecked();
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    await screen.findByRole("region", { name: "acme/gears" });
    expect(api.calls.find((c) => c.path === "/api/setup")?.body).toMatchObject({ openAtLogin: true });
  });

  it("sends Open at login off when the box is unchecked", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [], openAtLogin: true });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    fireEvent.click(within(wizard).getByRole("checkbox", { name: "Open Code Factory at login" }));
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    await screen.findByRole("region", { name: "acme/gears" });
    expect(api.calls.find((c) => c.path === "/api/setup")?.body).toMatchObject({ openAtLogin: false });
  });

  it("says on its first step, inside the app, that Code Factory lives in the menu bar", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [], openAtLogin: true });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    const note = within(wizard).getByRole("note", { name: "Code Factory is in the menu bar" });
    expect(note).toHaveTextContent(/top right of the screen/);
    expect(note).toHaveTextContent(/no Dock icon or window/);
    expect(note).toHaveTextContent(/Open console/);
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    expect(within(wizard).queryByRole("note", { name: "Code Factory is in the menu bar" })).not.toBeInTheDocument();
  });

  it("doesn't mention the menu bar outside the app", async () => {
    installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    expect(within(wizard).getByRole("heading", { name: "Claude account" })).toBeInTheDocument();
    expect(within(wizard).queryByRole("note", { name: "Code Factory is in the menu bar" })).not.toBeInTheDocument();
    expect(within(wizard).queryByText(/menu bar/)).not.toBeInTheDocument();
  });

  it("doesn't offer Open at login outside the app, and sends nothing about it", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    expect(within(wizard).queryByRole("checkbox", { name: "Open Code Factory at login" })).not.toBeInTheDocument();
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    await screen.findByRole("region", { name: "acme/gears" });
    expect(api.calls.find((c) => c.path === "/api/setup")?.body).not.toHaveProperty("openAtLogin");
  });

  it("finishes setup when Open at login fails, and says why", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [], openAtLogin: true });
    api.openAtLoginError = "registering the login item: Operation not permitted";
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    typeName(wizard, "acme/gears");
    await clickFinish(wizard);
    await screen.findByRole("region", { name: "acme/gears" });
    expect(screen.getByRole("alert")).toHaveTextContent("Open at login didn't turn on: registering the login item: Operation not permitted");
  });
});
