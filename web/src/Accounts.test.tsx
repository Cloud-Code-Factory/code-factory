import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRow, showView } from "./test/views";
import { account, repo as repoOf } from "./test/builders";
import { refusals } from "./test/refusals";

const repo: RepoState = repoOf("acme/widgets", {
  account: "",
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  auto: false,
  sessionsAtOnce: 1,
  slotsHeld: 0,
  pauses: [],
});

const personal = account({
  plan: "max (max_20x)",
  loginEndsAt: "2027-01-01T08:21:20.73Z",
  usage: [
    { window: "five_hour", usedPercentage: 40, resetsAt: "2026-12-17T15:00:00Z" },
    { window: "seven_day", usedPercentage: 72, resetsAt: "2026-12-19T14:00:00" }, // no zone: local time, as the page shows it
  ],
  noCap: false,
  capped: "the default account's weekly window is at 72% (the cap is 70%; it resets Dec 19 14:00): Auto resumes by itself when it drops back",
});

const work = account({
  name: "work",
  configDir: "/Users/me/.claude-work",
  plan: "team",
  loginEndsAt: "2027-02-01T00:00:00Z",
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

// openSettingsLink opens the console link on the Settings modal, where accounts are added, edited and removed.
function openSettingsLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings`);
}

function settingsDialog(): Promise<HTMLElement> {
  return screen.findByRole("dialog", { name: "Settings" });
}

describe("Accounts", () => {
  it("shows each account's plan, when its login ends, and its usage, or that nothing caps it", async () => {
    installFakeApi({ repos: [repo], accounts: [personal, work] });
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    const def = within(list).getByRole("listitem", { name: "default account" });
    expect(def).toHaveTextContent("max (max_20x)");
    expect(def).toHaveTextContent("login ends 2027-01-01");
    expect(def).toHaveTextContent("5-hour 40%");
    expect(def).toHaveTextContent("weekly 72%");
    const w = within(list).getByRole("listitem", { name: "work" });
    expect(w).toHaveTextContent("team");
    expect(w).toHaveTextContent("no cap: the status line gave no usage figures");
  });

  it("has no Accounts card in the side panel: Settings shows them", async () => {
    installFakeApi({ repos: [repo], accounts: [personal, work] });
    openLink();
    render(<App />);
    const side = await screen.findByRole("complementary", { name: "Side panel" });
    await within(side).findByRole("region", { name: "acme/widgets" });
    expect(within(side).queryByRole("region", { name: "Accounts" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    expect(within(await settingsDialog()).getByRole("region", { name: "Accounts" })).toHaveTextContent("work");
  });

  it("shows the full usage-cap paragraph in Settings", async () => {
    installFakeApi({ repos: [repo], accounts: [personal] });
    openSettingsLink();
    render(<App />);
    const def = within(await settingsDialog()).getByRole("listitem", { name: "default account" });
    expect(within(def).getByRole("status")).toHaveTextContent(
      "Auto pauses at the usage cap: the default account's weekly window is at 72% (the cap is 70%; it resets Dec 19 14:00)",
    );
    expect(def).not.toHaveTextContent("over the 70% cap");
  });

  it("says when an account's login ended", async () => {
    installFakeApi({
      repos: [repo],
      accounts: [
        {
          ...personal,
          loggedIn: false,
          loginEnded: "the default account isn't signed in: sign in again",
          signIn: "the default account isn't signed in: sign in again",
        },
      ],
    });
    openSettingsLink();
    render(<App />);
    const def = within(await settingsDialog()).getByRole("listitem", { name: "default account" });
    expect(def).toHaveTextContent("the default account isn't signed in: sign in again");
  });

  it("says when an account's claude setup isn't finished, with the command that finishes it", async () => {
    const setup =
      "claude setup not finished for the default account, so its jobs would stop on claude's welcome screen: run claude once in a terminal, finish the setup, then /exit, and Auto resumes by itself";
    installFakeApi({ repos: [repo], accounts: [{ ...personal, setup }] });
    openSettingsLink();
    render(<App />);
    const def = within(await settingsDialog()).getByRole("listitem", { name: "default account" });
    expect(within(def).getAllByRole("status").map((s) => s.textContent)).toContain(setup);
    expect(within(def).queryByRole("button", { name: /Sign in/ })).not.toBeInTheDocument();
  });

  it("switches a repo's account for the jobs started after it in its settings, and the card's Account follows", async () => {
    const api = installFakeApi({ repos: [{ ...repo, folder: "/code/widgets" }], accounts: [personal, work] });
    openLink();
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    expect(within(p).getAllByRole("combobox")).toHaveLength(1);
    const startOn = within(p).getByRole("combobox", { name: "Account" });
    expect(within(startOn).getByRole("option", { selected: true })).toHaveTextContent("default account");
    expect(within(startOn).queryByRole("option", { name: /the repo's account/ })).not.toBeInTheDocument();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.change(within(form).getByRole("combobox", { name: "Account" }), { target: { value: "work" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual(
      expect.objectContaining({ method: "POST", path: "/api/repo", token: FAKE_TOKEN, body: expect.objectContaining({ name: "acme/widgets", account: "work" }) }),
    );
    expect(await within(within(p).getByRole("combobox", { name: "Account" })).findByRole("option", { selected: true })).toHaveTextContent("work");
  });

  it("saves the account picked in the card's Account as the repo's, so Auto and Start by hand both run on it", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    openLink();
    const { unmount } = render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.change(within(p).getByRole("combobox", { name: "Account" }), { target: { value: "work" } });
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/repo", token: FAKE_TOKEN, body: { name: "acme/widgets", account: "work" } }),
    );
    expect(await within(within(p).getByRole("combobox", { name: "Account" })).findByRole("option", { selected: true })).toHaveTextContent("work");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(within(form).getByRole("combobox", { name: "Account" })).getByRole("option", { selected: true })).toHaveTextContent("work");
    fireEvent.click(within(form).getByRole("button", { name: "Cancel" }));
    fireEvent.click(within(p).getByRole("button", { name: "Start #3" }));
    const job = await jobRow("widgets-spec-3");
    expect(job).toHaveTextContent("work");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/start", token: FAKE_TOKEN, body: { repo: "acme/widgets", number: 3 } });
    unmount();
    render(<App />);
    await showView("Repos");
    const again = await screen.findByRole("region", { name: "acme/widgets" });
    expect(within(within(again).getByRole("combobox", { name: "Account" })).getByRole("option", { selected: true })).toHaveTextContent("work");
  });

  it("has no account switches with only the default account", async () => {
    installFakeApi({ repos: [repo], accounts: [{ ...personal, usage: [], noCap: true, capped: undefined }] });
    openLink();
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    expect(within(p).queryByRole("combobox")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    expect(within(await settingsDialog()).getByRole("listitem", { name: "default account" })).toHaveTextContent("no cap");
  });

  it("adds a named account, which shows with its check", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "work" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "~/.claude-work" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    expect(await within(list).findByRole("listitem", { name: "work" })).toHaveTextContent("checking");
    expect(within(list).queryByRole("form", { name: "Add account" })).not.toBeInTheDocument();
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/accounts",
      token: FAKE_TOKEN,
      body: { name: "work", configDir: "~/.claude-work" },
    });
  });

  it("shows why an account was refused, in the form", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    api.addAccountRefusal = refusals.accountNamedDefault;
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "default" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "/x" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent(refusals.accountNamedDefault.error);
    api.addAccountRefusal = refusals.accountExists;
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "work" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    await waitFor(() => expect(within(form).getByRole("alert")).toHaveTextContent(refusals.accountExists.error));
  });

  it("edits a named account's config folder and name", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    openSettingsLink();
    render(<App />);
    const dialog = await settingsDialog();
    const w = within(dialog).getByRole("listitem", { name: "work" });
    fireEvent.click(within(w).getByRole("button", { name: "Edit" }));
    const form = within(w).getByRole("form", { name: "Edit work" });
    expect(within(form).getByRole("textbox", { name: "Config folder" })).toHaveValue("/Users/me/.claude-work");
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "job" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "/Users/me/.claude-job" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    const job = await within(dialog).findByRole("listitem", { name: "job" });
    expect(job).toHaveTextContent("/Users/me/.claude-job");
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/account",
      token: FAKE_TOKEN,
      body: { name: "work", newName: "job", configDir: "/Users/me/.claude-job" },
    });
  });

  it("refuses renaming an account a repo uses, naming the repo", async () => {
    const api = installFakeApi({ repos: [{ ...repo, account: "work" }], accounts: [personal, work] });
    api.accountRefusal = refusals.accountRenameInUse;
    openSettingsLink();
    render(<App />);
    const dialog = await settingsDialog();
    const w = within(dialog).getByRole("listitem", { name: "work" });
    fireEvent.click(within(w).getByRole("button", { name: "Edit" }));
    const form = within(w).getByRole("form", { name: "Edit work" });
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "job" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent(refusals.accountRenameInUse.error);
  });

  it("removes an unused account after a confirmation", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    openSettingsLink();
    render(<App />);
    const dialog = await settingsDialog();
    const w = within(dialog).getByRole("listitem", { name: "work" });
    fireEvent.click(within(w).getByRole("button", { name: "Remove" }));
    expect(api.calls.some((c) => c.path === "/api/account/remove")).toBe(false);
    fireEvent.click(within(w).getByRole("button", { name: "Remove work" }));
    await waitFor(() => expect(within(dialog).queryByRole("listitem", { name: "work" })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/account/remove", token: FAKE_TOKEN, body: { name: "work" } });
  });

  it("refuses removing an account a repo uses, naming the repo", async () => {
    const api = installFakeApi({ repos: [{ ...repo, account: "work" }], accounts: [personal, work] });
    api.removeAccountRefusal = refusals.accountRemoveInUse;
    openSettingsLink();
    render(<App />);
    const dialog = await settingsDialog();
    const w = within(dialog).getByRole("listitem", { name: "work" });
    fireEvent.click(within(w).getByRole("button", { name: "Remove" }));
    fireEvent.click(within(w).getByRole("button", { name: "Remove work" }));
    expect(await within(w).findByRole("alert")).toHaveTextContent(refusals.accountRemoveInUse.error);
    expect(within(dialog).getByRole("listitem", { name: "work" })).toBeInTheDocument();
  });

  it("has only the usage cap to edit on the default account", async () => {
    installFakeApi({ repos: [repo], accounts: [personal, work] });
    openSettingsLink();
    render(<App />);
    const def = within(await settingsDialog()).getByRole("listitem", { name: "default account" });
    expect(within(def).getAllByRole("button").map((b) => b.textContent)).toEqual(["Save cap"]);
  });

  it("sets an account's usage cap in Settings, the default account's too", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    openSettingsLink();
    render(<App />);
    const dialog = await settingsDialog();
    const def = within(dialog).getByRole("listitem", { name: "default account" });
    fireEvent.change(within(def).getByRole("spinbutton", { name: "Usage cap" }), { target: { value: "85" } });
    fireEvent.click(within(def).getByRole("button", { name: "Save cap" }));
    await waitFor(() => expect(api.state.accounts?.[0]?.usageCap).toBe(85));
    await waitFor(() => expect(within(def).getByRole("spinbutton", { name: "Usage cap" })).toHaveValue(85));

    const w = within(dialog).getByRole("listitem", { name: "work" });
    fireEvent.change(within(w).getByRole("spinbutton", { name: "Usage cap" }), { target: { value: "50" } });
    fireEvent.click(within(w).getByRole("button", { name: "Save cap" }));
    await waitFor(() => expect(api.state.accounts?.[1]?.usageCap).toBe(50));
  });

  it("switches loading ~/.claude/CLAUDE.md on, here and on workers, for named accounts only", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    openSettingsLink();
    render(<App />);
    const dialog = await settingsDialog();
    const def = within(dialog).getByRole("listitem", { name: "default account" });
    expect(within(def).queryByRole("checkbox")).not.toBeInTheDocument();

    const w = within(dialog).getByRole("listitem", { name: "work" });
    const here = within(w).getByRole("checkbox", { name: /Also load ~\/\.claude\/CLAUDE\.md on the Mac/ });
    const onWorkers = within(w).getByRole("checkbox", { name: /on workers/ });
    expect(here).not.toBeChecked();
    expect(onWorkers).not.toBeChecked();
    fireEvent.click(here);
    await waitFor(() => expect(api.state.accounts?.[1]?.loadHomeClaudeMd).toBe(true));
    await waitFor(() => expect(here).toBeChecked());
    expect(api.state.accounts?.[1]?.loadHomeClaudeMdOnWorkers).toBeFalsy();
    fireEvent.click(onWorkers);
    await waitFor(() => expect(api.state.accounts?.[1]?.loadHomeClaudeMdOnWorkers).toBe(true));
    fireEvent.click(here);
    await waitFor(() => expect(api.state.accounts?.[1]?.loadHomeClaudeMd).toBe(false));
    expect(api.state.accounts?.[1]?.loadHomeClaudeMdOnWorkers).toBe(true);
  });

  it("shows why a usage cap was refused, in place", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    api.accountRefusal = refusals.accountUsageCap;
    openSettingsLink();
    render(<App />);
    const w = within(await settingsDialog()).getByRole("listitem", { name: "work" });
    fireEvent.change(within(w).getByRole("spinbutton", { name: "Usage cap" }), { target: { value: "0" } });
    fireEvent.submit(within(w).getByRole("form", { name: "Usage cap of work" }));
    expect(await within(w).findByRole("alert")).toHaveTextContent(refusals.accountUsageCap.error);
    expect(api.state.accounts?.[1]?.usageCap).toBe(70);
  });

});

describe("Choosing an account's config folder", () => {
  it("fills Add account's Config folder with the folder chosen in the picker", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal], canChooseFolder: true });
    api.folderPick = { folder: "/Users/me/.claude-work" };
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "work" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "~/.claude" } });
    fireEvent.click(within(form).getByRole("button", { name: "Choose…" }));
    await waitFor(() => expect(within(form).getByRole("textbox", { name: "Config folder" })).toHaveValue("/Users/me/.claude-work"));
    expect(within(form).getByRole("textbox", { name: "Name" })).toHaveValue("work");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/choose-folder", token: FAKE_TOKEN, body: { start: "~/.claude", kind: "config" } });
    expect(within(form).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("opens the picker at an account's config folder in its Edit form and fills in the chosen one", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work], canChooseFolder: true });
    api.folderPick = { folder: "/Users/me/.claude-job" };
    openSettingsLink();
    render(<App />);
    const w = within(await settingsDialog()).getByRole("listitem", { name: "work" });
    fireEvent.click(within(w).getByRole("button", { name: "Edit" }));
    const form = within(w).getByRole("form", { name: "Edit work" });
    fireEvent.click(within(form).getByRole("button", { name: "Choose…" }));
    await waitFor(() => expect(within(form).getByRole("textbox", { name: "Config folder" })).toHaveValue("/Users/me/.claude-job"));
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/choose-folder",
      token: FAKE_TOKEN,
      body: { start: "/Users/me/.claude-work", kind: "config" },
    });
  });

  it("has no Choose button when the server can't show the picker", async () => {
    installFakeApi({ repos: [repo], accounts: [personal, work] });
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    expect(within(form).getByRole("textbox", { name: "Config folder" })).toBeInTheDocument();
    expect(within(form).queryByRole("button", { name: "Choose…" })).not.toBeInTheDocument();
    const w = within(list).getByRole("listitem", { name: "work" });
    fireEvent.click(within(w).getByRole("button", { name: "Edit" }));
    expect(within(within(w).getByRole("form", { name: "Edit work" })).queryByRole("button", { name: "Choose…" })).not.toBeInTheDocument();
  });

  it("leaves the config folder as it was, with no alert, when the picker is cancelled", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work], canChooseFolder: true });
    api.folderPick = { cancelled: true };
    openSettingsLink();
    render(<App />);
    const w = within(await settingsDialog()).getByRole("listitem", { name: "work" });
    fireEvent.click(within(w).getByRole("button", { name: "Edit" }));
    const form = within(w).getByRole("form", { name: "Edit work" });
    const choose = within(form).getByRole("button", { name: "Choose…" });
    fireEvent.click(choose);
    await waitFor(() => expect(choose).toBeEnabled());
    expect(api.calls.some((c) => c.path === "/api/choose-folder")).toBe(true);
    expect(within(form).getByRole("textbox", { name: "Config folder" })).toHaveValue("/Users/me/.claude-work");
    expect(within(form).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("says why the picker failed, in the form, and leaves the config folder as it was", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal], canChooseFolder: true });
    api.folderPick = { status: 500, error: "the folder picker failed: Not authorized to send Apple events" };
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "~/.claude-work" } });
    fireEvent.click(within(form).getByRole("button", { name: "Choose…" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent("Not authorized to send Apple events");
    expect(within(form).getByRole("textbox", { name: "Config folder" })).toHaveValue("~/.claude-work");
  });

  it("disables Choose while the picker is open", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal], canChooseFolder: true });
    let close = () => {};
    api.folderPick = { folder: "/Users/me/.claude-work" };
    api.folderPickOpen = new Promise<void>((resolve) => (close = resolve));
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    const choose = within(form).getByRole("button", { name: "Choose…" });
    fireEvent.click(choose);
    await waitFor(() => expect(choose).toBeDisabled());
    fireEvent.click(choose);
    close();
    await waitFor(() => expect(within(form).getByRole("textbox", { name: "Config folder" })).toHaveValue("/Users/me/.claude-work"));
    expect(choose).toBeEnabled();
    expect(api.calls.filter((c) => c.path === "/api/choose-folder")).toHaveLength(1);
  });
});

// Add account asks for a name and signs in: the console picks the config folder, ~/.claude-<name>.
describe("Adding an account by its name", () => {
  async function addByName(name: string) {
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    expect(within(form).queryByRole("textbox", { name: "Config folder" })).not.toBeInTheDocument();
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: name } });
    expect(form).toHaveTextContent(`~/.claude-${name}`);
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    return list;
  }

  it("saves ~/.claude-<name> as its folder and starts Sign in at once", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    openSettingsLink();
    render(<App />);
    const list = await addByName("work");
    const added = await within(list).findByRole("group", { name: "Sign in work" });
    expect(added).toHaveTextContent("~/.claude-work");
    expect(await within(added).findByRole("link", { name: /sign-in page/ })).toBeInTheDocument();
    expect(added).toHaveTextContent(/sign in there as the account you're adding, work: your browser may still be signed in to claude\.ai as another/);
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/accounts", token: FAKE_TOKEN, body: { name: "work", configDir: "~/.claude-work" } });
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/login", token: FAKE_TOKEN, body: { configDir: "~/.claude-work" } });
    expect(api.loginRuns).toBe(1);
  });

  it("adds it signed in, with no sign-in, when claude is signed in to the folder already", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    api.signedInFolders = ["~/.claude-work"];
    openSettingsLink();
    render(<App />);
    const list = await addByName("work");
    const added = await within(list).findByRole("group", { name: "Sign in work" });
    expect(await within(added).findByText(/already signed in/)).toBeInTheDocument();
    expect(within(added).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "GET", path: "/api/login/check", token: FAKE_TOKEN });
    expect(api.loginRuns).toBe(0);
  });

  it("keeps the account, offering Sign in, when its sign-in is canceled", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    openSettingsLink();
    render(<App />);
    const list = await addByName("work");
    const added = await within(list).findByRole("group", { name: "Sign in work" });
    fireEvent.click(await within(added).findByRole("button", { name: "Cancel sign-in" }));
    expect(await within(added).findByRole("alert")).toHaveTextContent("canceled");
    expect(within(added).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(api.state.accounts?.map((a) => a.name)).toEqual(["", "work"]);
    fireEvent.click(within(added).getByRole("button", { name: "Done" }));
    expect(await within(list).findByRole("listitem", { name: "work" })).toBeInTheDocument();
    expect(api.calls.some((c) => c.path === "/api/account/remove")).toBe(false);
  });

  it("takes a folder that's already signed in, typed, when asked, and doesn't start a sign-in on its own", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "work" } });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "~/.config/claude-work" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    const added = await within(list).findByRole("group", { name: "Sign in work" });
    expect(await within(added).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/accounts", token: FAKE_TOKEN, body: { name: "work", configDir: "~/.config/claude-work" } });
    expect(api.loginRuns).toBe(0);
  });
});

// Add account looks for the Claude config folders already on the Mac and offers them, as the setup wizard does.
describe("Adding an account from a folder found on the Mac", () => {
  async function openAddAccount() {
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    return list;
  }

  it("says a name is enough, also for an account used by signing out and in, in the desktop app or on claude.ai", async () => {
    installFakeApi({ repos: [repo], accounts: [personal] });
    const list = await openAddAccount();
    expect(list).toHaveTextContent("Give the account a name: Code Factory makes its folder and signs it in.");
    expect(list).toHaveTextContent(/signing out and in again in Claude Code has no folder of its own/);
    expect(list).toHaveTextContent(/only in the Claude desktop app or on claude\.ai/);
    expect(list).not.toHaveTextContent("CLAUDE_CONFIG_DIR");
  });

  it("offers it under its suggested name, and Add saves it with that folder, then offers Sign in without starting it", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    api.claudeFolders = [{ configDir: "~/.claude-work", suggestedName: "work" }];
    const list = await openAddAccount();
    const found = await within(list).findByRole("group", { name: "Found ~/.claude-work" });
    expect(within(found).getByLabelText("Name for ~/.claude-work")).toHaveValue("work");
    expect(within(list).getByRole("form", { name: "Add account" })).toBeInTheDocument();
    expect(within(list).queryByText(/No other Claude folder/)).not.toBeInTheDocument();
    fireEvent.click(within(found).getByRole("button", { name: "Add ~/.claude-work" }));
    const added = await within(list).findByRole("group", { name: "Sign in work" });
    expect(await within(added).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/accounts", token: FAKE_TOKEN, body: { name: "work", configDir: "~/.claude-work" } });
    expect(api.loginRuns).toBe(0);
  });

  it("adds it signed in when claude is signed in there, under the name it was given", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    api.claudeFolders = [{ configDir: "~/.claude-work", suggestedName: "work" }];
    api.signedInFolders = ["~/.claude-work"];
    const list = await openAddAccount();
    fireEvent.change(await within(list).findByLabelText("Name for ~/.claude-work"), { target: { value: "job" } });
    fireEvent.click(within(list).getByRole("button", { name: "Add ~/.claude-work" }));
    const added = await within(list).findByRole("group", { name: "Sign in job" });
    expect(await within(added).findByText(/already signed in/)).toBeInTheDocument();
  });

  it("shows why it was refused beside that folder, and adds nothing", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    api.claudeFolders = [
      { configDir: "~/.claude-work", suggestedName: "work" },
      { configDir: "~/.claude-play", suggestedName: "play" },
    ];
    api.addAccountRefusal = refusals.accountExists;
    const list = await openAddAccount();
    const found = await within(list).findByRole("group", { name: "Found ~/.claude-work" });
    fireEvent.click(within(found).getByRole("button", { name: "Add ~/.claude-work" }));
    expect(await within(found).findByRole("alert")).toHaveTextContent(refusals.accountExists.error);
    expect(within(list).getAllByRole("alert")).toHaveLength(1);
    expect(within(found).getByLabelText("Name for ~/.claude-work")).toHaveValue("work");
    expect(api.state.accounts).toHaveLength(1);
  });

  it("leaves the name empty when an account has the suggested one", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, work] });
    api.claudeFolders = [{ configDir: "~/.claude.work", suggestedName: "work" }];
    const list = await openAddAccount();
    expect(await within(list).findByLabelText("Name for ~/.claude.work")).toHaveValue("");
  });

  it("says none was found and a name is all that's needed, with none to offer", async () => {
    installFakeApi({ repos: [repo], accounts: [personal] });
    const list = await openAddAccount();
    expect(await within(list).findByText(/No other Claude folder was found on the Mac.*a name is all/)).toBeInTheDocument();
  });

  it("doesn't say none was found when the look failed, and still adds by name", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    api.claudeFoldersRefusal = { status: 500, error: "reading the home folder: permission denied" };
    const list = await openAddAccount();
    await waitFor(() => expect(api.calls.some((c) => c.path === "/api/setup/claude-folders")).toBe(true));
    const form = within(list).getByRole("form", { name: "Add account" });
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "work" } });
    expect(within(list).queryByText(/No other Claude folder/)).not.toBeInTheDocument();
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    expect(await within(list).findByRole("group", { name: "Sign in work" })).toBeInTheDocument();
  });

  it("looks again each time Add account is opened, not before", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    openSettingsLink();
    render(<App />);
    const list = within(await settingsDialog()).getByRole("region", { name: "Accounts" });
    const looks = () => api.calls.filter((c) => c.path === "/api/setup/claude-folders").length;
    expect(looks()).toBe(0);
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    await within(list).findByText(/No other Claude folder/);
    fireEvent.click(within(list).getByRole("button", { name: "Cancel" }));
    api.claudeFolders = [{ configDir: "~/.claude-work", suggestedName: "work" }];
    fireEvent.click(within(list).getByRole("button", { name: "Add account" }));
    expect(await within(list).findByRole("group", { name: "Found ~/.claude-work" })).toBeInTheDocument();
    expect(looks()).toBe(2);
  });
});
