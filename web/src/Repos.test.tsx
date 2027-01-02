import { fireEvent, render, screen, waitFor, waitForElementToBeRemoved, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { account as accountOf, repo as repoOf } from "./test/builders";
import { repoCard, showView } from "./test/views";

const repo: RepoState = repoOf("acme/widgets", {
  folder: "/code/widgets",
  account: "",
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  auto: false,
  sessionsAtOnce: 1,
  slotsHeld: 0,
  pauses: [],
  onlyAssignedToMe: false,
  labels: { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage", human: "ready-for-human", waiting: "waiting" },
  skipLabels: [],
  merge: "ask",
});

const accounts: Account[] = [
  accountOf(),
  accountOf({ name: "work", configDir: "/Users/me/.claude-work" }),
];

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

describe("Add repo", () => {
  it("asks for the repo's GitHub name first, and adds it with no folder", async () => {
    const api = installFakeApi({ repos: [repo], accounts });
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    expect(within(dialog).queryByLabelText("Folder")).not.toBeInTheDocument();
    expect(within(dialog).getByRole("checkbox", { name: "Use a folder I already have" })).not.toBeChecked();
    fireEvent.change(within(dialog).getByLabelText("GitHub name"), { target: { value: "https://github.com/acme/gears" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));

    expect(await repoCard("acme/gears")).toBeInTheDocument();
    expect(api.calls.find((c) => c.path === "/api/repos")?.body).toEqual({
      name: "https://github.com/acme/gears", sessionsAtOnce: 1, issuesPerGroup: 5, account: "", onlyAssignedToMe: false,
    });
    expect(screen.queryByRole("dialog", { name: "Add repo" })).not.toBeInTheDocument();
  });

  it("keeps the dialog open with the name typed, and says why, when the repo is refused", async () => {
    const api = installFakeApi({ repos: [], accounts });
    api.addRepoRefusal = refusals.addRepoNotOnGitHub;
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.change(within(dialog).getByLabelText("GitHub name"), { target: { value: "acme/typo" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(refusals.addRepoNotOnGitHub.error);
    expect(within(dialog).getByLabelText("GitHub name")).toHaveValue("acme/typo");
  });

  it("sends only the name after going to a folder and back, and keeps the other fields", async () => {
    const api = installFakeApi({ repos: [], accounts });
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.change(within(dialog).getByLabelText("Sessions at once"), { target: { value: "2" } });
    const useFolder = within(dialog).getByRole("checkbox", { name: "Use a folder I already have" });
    fireEvent.click(useFolder);
    expect(within(dialog).queryByLabelText("GitHub name")).not.toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "/code/gears" } });
    fireEvent.click(useFolder);
    fireEvent.change(within(dialog).getByLabelText("GitHub name"), { target: { value: "acme/cogs" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    await repoCard("acme/cogs");
    expect(api.calls.find((c) => c.path === "/api/repos")?.body).toEqual({
      name: "acme/cogs", sessionsAtOnce: 2, issuesPerGroup: 5, account: "", onlyAssignedToMe: false,
    });
  });

  it("adds a repo from its folder, sessions at once, account and only assigned to me, with Auto off and Merge Ask", async () => {
    const api = installFakeApi({ repos: [repo], accounts });
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Use a folder I already have" }));
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "/code/gears" } });
    fireEvent.change(within(dialog).getByLabelText("Sessions at once"), { target: { value: "2" } });
    expect(within(dialog).getByLabelText("Issues per group")).toHaveValue(5);
    fireEvent.change(within(dialog).getByRole("combobox", { name: "Account" }), { target: { value: "work" } });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Only assigned to me" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));

    const p = await repoCard("acme/gears");
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/repos",
      token: FAKE_TOKEN,
      body: { folder: "/code/gears", sessionsAtOnce: 2, issuesPerGroup: 5, account: "work", onlyAssignedToMe: true },
    });
    // It takes its alphabetical place, before acme/widgets, straight away: the first repo now, so with no
    // jobs it shows open.
    const widgets = screen.getByRole("region", { name: "acme/widgets" });
    expect(p.compareDocumentPosition(widgets) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(within(p).getByRole("button", { name: "acme/gears" })).toHaveAttribute("aria-expanded", "true");
    expect(within(p).getByRole("checkbox", { name: "Auto" })).not.toBeChecked();
    expect(within(p).getByText("Merge: Ask")).toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "Add repo" })).not.toBeInTheDocument();
  });

  it("keeps the dialog open and says why when the folder is refused", async () => {
    const api = installFakeApi({ repos: [], accounts: accounts.slice(0, 1) });
    api.addRepoRefusal = refusals.addRepoNotACheckout;
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Use a folder I already have" }));
    expect(within(dialog).queryByRole("combobox", { name: "Account" })).not.toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "/tmp/not-a-repo" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(refusals.addRepoNotACheckout.error);
  });
});

describe("A repo's settings", () => {
  it("opens from a gear icon beside the repo's name", async () => {
    installFakeApi({ repos: [repo], accounts });
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    expect(within(p).queryByRole("button", { name: "Settings" })).not.toBeInTheDocument();
    expect(within(p).queryByText("Settings")).not.toBeInTheDocument();
    const gear = within(p).getByRole("button", { name: "Settings for acme/widgets" });
    expect(gear).toHaveAttribute("title", "Settings");
    expect(gear.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    expect(gear.parentElement).toContainElement(within(p).getByRole("heading", { name: "acme/widgets" }));
    expect(within(p).getByText("Merge: Ask")).toBeInTheDocument();

    fireEvent.click(gear);
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(gear.parentElement).not.toContainElement(form);
    fireEvent.click(within(form).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).not.toBeInTheDocument();
  });

  it("edits every field in the repo's panel", async () => {
    const api = installFakeApi({ repos: [repo], accounts });
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).getByLabelText("Folder")).toHaveValue("/code/widgets");
    expect(within(form).getByLabelText("Ready label")).toHaveValue("ready-for-agent");
    expect(within(form).queryByLabelText("Spec label")).toBeNull();
    expect(within(form).getByRole("combobox", { name: "Merge" })).toHaveValue("ask");
    fireEvent.change(within(form).getByLabelText("Folder"), { target: { value: "/code/widgets-2" } });
    fireEvent.change(within(form).getByLabelText("Sessions at once"), { target: { value: "3" } });
    expect(within(form).getByLabelText("Issues per group")).toHaveValue(5);
    expect(within(form).getByText(/How many of the oldest ready issues an issue job starts from/)).toBeInTheDocument();
    fireEvent.change(within(form).getByLabelText("Issues per group"), { target: { value: "2" } });
    fireEvent.change(within(form).getByRole("combobox", { name: "Account" }), { target: { value: "work" } });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Only assigned to me" }));
    fireEvent.change(within(form).getByLabelText("Ready label"), { target: { value: "agent-ready" } });
    fireEvent.change(within(form).getByLabelText("In-progress label"), { target: { value: "doing" } });
    expect(within(form).getByLabelText("Triage label")).toHaveValue("needs-triage");
    fireEvent.change(within(form).getByLabelText("Triage label"), { target: { value: "to-triage" } });
    expect(within(form).getByLabelText("Human label")).toHaveValue("ready-for-human");
    fireEvent.change(within(form).getByLabelText("Human label"), { target: { value: "by-hand" } });
    expect(within(form).getByLabelText("Waiting label")).toHaveValue("waiting");
    fireEvent.change(within(form).getByLabelText("Waiting label"), { target: { value: "on-hold" } });
    fireEvent.change(within(form).getByLabelText("Skip labels"), { target: { value: "waiting, blocked" } });
    fireEvent.change(within(form).getByRole("combobox", { name: "Merge" }), { target: { value: "auto" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));

    expect(await within(p).findByText("Merge: Auto")).toBeInTheDocument();
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/repo",
      token: FAKE_TOKEN,
      body: {
        name: "acme/widgets",
        folder: "/code/widgets-2",
        sessionsAtOnce: 3,
        issuesPerGroup: 2,
        account: "work",
        onlyAssignedToMe: true,
        labels: { ready: "agent-ready", inProgress: "doing", triage: "to-triage", human: "by-hand", waiting: "on-hold" },
        skipLabels: ["waiting", "blocked"],
        merge: "auto",
        autoRunsOn: ["mac"],
        neverUseWorkers: true,
        model: "",
      },
    });
    expect(within(p).getByText("0 of 3 sessions at once in use")).toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).not.toBeInTheDocument();
  });

  it("says why an edit was refused", async () => {
    const api = installFakeApi({ repos: [repo], accounts });
    api.repoRefusal = refusals.editRepoAnotherCheckout;
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.change(within(form).getByLabelText("Folder"), { target: { value: "/code/other" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    expect(await within(form).findByRole("alert")).toHaveTextContent(refusals.editRepoAnotherCheckout.error);
    expect(screen.getByRole("dialog", { name: "Settings for acme/widgets" })).toBe(form);
  });
});

describe("A repo's folder or its own clone", () => {
  const useFolder = (form: HTMLElement) => within(form).getByRole("checkbox", { name: "Use a folder I already have" });
  const open = async (r: RepoState) => {
    const api = installFakeApi({ repos: [r], accounts });
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    const settings = () => {
      fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
      return screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    };
    const save = async (form: HTMLElement) => {
      fireEvent.click(within(form).getByRole("button", { name: "Save" }));
      await waitFor(() => expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).not.toBeInTheDocument());
      return api.calls.filter((c) => c.path === "/api/repo").at(-1)?.body;
    };
    return { settings, save };
  };

  it("shows the clone's place and who looks after it, and saves the other settings with no folder", async () => {
    const { settings, save } = await open({ ...repo, folder: "" });
    const form = settings();
    const clone = within(form).getByLabelText("Clone");
    expect(clone).toHaveValue("/Users/me/code-factory/acme/widgets");
    expect(clone).toHaveAttribute("readonly");
    expect(within(form).getByText(/Code Factory makes this clone and looks after it/)).toBeInTheDocument();
    expect(within(form).queryByLabelText("Folder")).not.toBeInTheDocument();
    expect(useFolder(form)).not.toBeChecked();
    fireEvent.change(within(form).getByLabelText("Sessions at once"), { target: { value: "2" } });
    const body = await save(form);
    expect(body).toMatchObject({ sessionsAtOnce: 2 });
    expect(body).not.toHaveProperty("folder");
    expect(body).not.toHaveProperty("ownClone");
  });

  it("goes from a folder to the clone and back, saying what a switch does", async () => {
    const { settings, save } = await open(repo);
    let form = settings();
    const what = /The next job or terminal on the Mac uses it. Those running stay where they started, and nothing is deleted/;
    expect(useFolder(form)).toBeChecked();
    expect(within(form).queryByText(what)).not.toBeInTheDocument();
    fireEvent.click(useFolder(form));
    expect(within(form).getByLabelText("Clone")).toHaveValue("/Users/me/code-factory/acme/widgets");
    expect(within(form).getByText(what)).toBeInTheDocument();
    let body = await save(form);
    expect(body).toMatchObject({ ownClone: true });
    expect(body).not.toHaveProperty("folder");

    form = settings();
    expect(useFolder(form)).not.toBeChecked();
    fireEvent.click(useFolder(form));
    expect(within(form).getByLabelText("Folder")).toHaveValue("");
    expect(within(form).getByLabelText("Folder")).toBeRequired();
    expect(within(form).getByText(what)).toBeInTheDocument();
    fireEvent.change(within(form).getByLabelText("Folder"), { target: { value: "/code/widgets" } });
    body = await save(form);
    expect(body).toMatchObject({ folder: "/code/widgets" });
    expect(body).not.toHaveProperty("ownClone");
    expect(within(settings()).getByLabelText("Folder")).toHaveValue("/code/widgets");
  });

  it("keeps the folder when the switch is taken back before saving", async () => {
    const { settings, save } = await open(repo);
    const form = settings();
    fireEvent.click(useFolder(form));
    fireEvent.click(useFolder(form));
    expect(within(form).getByLabelText("Folder")).toHaveValue("/code/widgets");
    const body = await save(form);
    expect(body).toMatchObject({ folder: "/code/widgets" });
    expect(body).not.toHaveProperty("ownClone");
  });
});

async function openSettings() {
  installFakeApi({ repos: [repo], accounts });
  openLink();
  render(<App />);
  const p = await repoCard("acme/widgets");
  const button = within(p).getByRole("button", { name: "Settings for acme/widgets" });
  button.focus();
  fireEvent.click(button);
  const dialog = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
  return { p, button, dialog };
}

describe("The settings modal", () => {
  it("opens as a modal outside the repo's panel, with focus on its first field", async () => {
    const { p, dialog } = await openSettings();
    expect(dialog).toHaveAttribute("open");
    expect(p).not.toContainElement(dialog);
    expect(within(dialog).getByLabelText("Folder")).toHaveFocus();
  });

  it("closes on Esc, discards the edit, and gives focus back to the Settings button", async () => {
    const { button, dialog } = await openSettings();
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "/code/elsewhere" } });
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).not.toBeInTheDocument();
    expect(button).toHaveFocus();
    fireEvent.click(button);
    expect(within(screen.getByRole("dialog", { name: "Settings for acme/widgets" })).getByLabelText("Folder")).toHaveValue("/code/widgets");
  });

  it("closes on a click on the backdrop, but not on a click inside its box", async () => {
    const { button, dialog } = await openSettings();
    dialog.getBoundingClientRect = () => ({ left: 100, top: 100, right: 500, bottom: 400, width: 400, height: 300, x: 100, y: 100, toJSON: () => ({}) });
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "/code/elsewhere" } });
    fireEvent.mouseDown(dialog, { clientX: 102, clientY: 102 });
    fireEvent.click(dialog, { clientX: 102, clientY: 102 });
    expect(screen.getByRole("dialog", { name: "Settings for acme/widgets" })).toBe(dialog);
    // A press inside the box (selecting a field's text) let go on the backdrop isn't a backdrop click.
    fireEvent.mouseDown(within(dialog).getByLabelText("Folder"), { clientX: 200, clientY: 150 });
    fireEvent.click(dialog, { clientX: 20, clientY: 20 });
    expect(screen.getByRole("dialog", { name: "Settings for acme/widgets" })).toBe(dialog);
    fireEvent.mouseDown(dialog, { clientX: 20, clientY: 20 });
    fireEvent.click(dialog, { clientX: 20, clientY: 20 });
    expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).not.toBeInTheDocument();
    expect(button).toHaveFocus();
    fireEvent.click(button);
    expect(within(screen.getByRole("dialog", { name: "Settings for acme/widgets" })).getByLabelText("Folder")).toHaveValue("/code/widgets");
  });

  it("closes on Cancel and gives focus back", async () => {
    const { button, dialog } = await openSettings();
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Settings for acme/widgets" })).not.toBeInTheDocument();
    expect(button).toHaveFocus();
  });
});

describe("The Add repo modal", () => {
  it("opens as a modal, closes on Esc with the form reset, and gives focus back to Add repo", async () => {
    installFakeApi({ repos: [], accounts });
    openLink();
    render(<App />);
    const button = within(await showView("Repos")).getByRole("button", { name: "Add repo" });
    button.focus();
    fireEvent.click(button);
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    expect(dialog).toHaveAttribute("open");
    expect(screen.getByRole("button", { name: "Add repo" })).toBe(button);
    expect(within(dialog).getByLabelText("GitHub name")).toHaveFocus();
    fireEvent.change(within(dialog).getByLabelText("GitHub name"), { target: { value: "acme/gears" } });
    fireEvent(dialog, new Event("cancel", { cancelable: true }));
    expect(screen.queryByRole("dialog", { name: "Add repo" })).not.toBeInTheDocument();
    expect(button).toHaveFocus();
    fireEvent.click(button);
    expect(within(screen.getByRole("dialog", { name: "Add repo" })).getByLabelText("GitHub name")).toHaveValue("");
  });

  it("closes on a backdrop click", async () => {
    installFakeApi({ repos: [], accounts });
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    dialog.getBoundingClientRect = () => ({ left: 100, top: 100, right: 500, bottom: 400, width: 400, height: 300, x: 100, y: 100, toJSON: () => ({}) });
    fireEvent.mouseDown(dialog, { clientX: 600, clientY: 200 });
    fireEvent.click(dialog, { clientX: 600, clientY: 200 });
    expect(screen.queryByRole("dialog", { name: "Add repo" })).not.toBeInTheDocument();
  });
});

describe("Choosing a repo's folder", () => {
  it("fills Add repo's Folder with the folder chosen in the picker", async () => {
    const api = installFakeApi({ repos: [], accounts: accounts.slice(0, 1), canChooseFolder: true });
    api.folderPick = { folder: "/Users/me/code/gears" };
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Use a folder I already have" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Choose…" }));
    await waitFor(() => expect(within(dialog).getByLabelText("Folder")).toHaveValue("/Users/me/code/gears"));
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/choose-folder", token: FAKE_TOKEN, body: { start: "", kind: "repo" } });
    expect(within(dialog).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("opens the picker at a repo's folder in its settings and fills in the chosen one", async () => {
    const api = installFakeApi({ repos: [repo], accounts, canChooseFolder: true });
    api.folderPick = { folder: "/code/widgets-2" };
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.click(within(form).getByRole("button", { name: "Choose…" }));
    await waitFor(() => expect(within(form).getByLabelText("Folder")).toHaveValue("/code/widgets-2"));
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/choose-folder", token: FAKE_TOKEN, body: { start: "/code/widgets", kind: "repo" } });
  });

  it("has no Choose button when the server can't show the picker", async () => {
    installFakeApi({ repos: [repo], accounts });
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    expect(within(form).getByLabelText("Folder")).toBeInTheDocument();
    expect(within(form).queryByRole("button", { name: "Choose…" })).not.toBeInTheDocument();
    fireEvent.click(within(form).getByRole("button", { name: "Cancel" }));
    fireEvent.click(screen.getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Use a folder I already have" }));
    expect(within(dialog).queryByRole("button", { name: "Choose…" })).not.toBeInTheDocument();
  });

  it("leaves the folder as it was, with no alert, when the picker is cancelled", async () => {
    const api = installFakeApi({ repos: [repo], accounts, canChooseFolder: true });
    api.folderPick = { cancelled: true };
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const choose = within(form).getByRole("button", { name: "Choose…" });
    fireEvent.click(choose);
    await waitFor(() => expect(choose).toBeEnabled());
    expect(api.calls.some((c) => c.path === "/api/choose-folder")).toBe(true);
    expect(within(form).getByLabelText("Folder")).toHaveValue("/code/widgets");
    expect(within(form).queryByRole("alert")).not.toBeInTheDocument();
  });

  it("says why the picker failed", async () => {
    const api = installFakeApi({ repos: [], accounts: accounts.slice(0, 1), canChooseFolder: true });
    api.folderPick = { status: 500, error: "the folder picker failed: Not authorized to send Apple events" };
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Use a folder I already have" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Choose…" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("Not authorized to send Apple events");
    expect(within(dialog).getByLabelText("Folder")).toHaveValue("");
  });

  it("disables Choose while the picker is open", async () => {
    const api = installFakeApi({ repos: [], accounts: accounts.slice(0, 1), canChooseFolder: true });
    let close = () => {};
    api.folderPick = { folder: "/Users/me/code/gears" };
    api.folderPickOpen = new Promise<void>((resolve) => (close = resolve));
    openLink();
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Use a folder I already have" }));
    const choose = within(dialog).getByRole("button", { name: "Choose…" });
    fireEvent.click(choose);
    await waitFor(() => expect(choose).toBeDisabled());
    expect(choose).toHaveAttribute("aria-busy", "true");
    expect(choose).toHaveTextContent("Choosing…");
    fireEvent.click(choose);
    close();
    await waitFor(() => expect(within(dialog).getByLabelText("Folder")).toHaveValue("/Users/me/code/gears"));
    expect(choose).toBeEnabled();
    expect(choose).toHaveTextContent("Choose…");
    expect(api.calls.filter((c) => c.path === "/api/choose-folder")).toHaveLength(1);
  });
});

describe("Remove repo", () => {
  it("is in the repo's Settings modal and asks first: Cancel leaves the repo, confirming removes it from the page", async () => {
    const api = installFakeApi({ repos: [repo], accounts });
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    expect(within(p).queryByRole("button", { name: /Remove/ })).not.toBeInTheDocument();
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const dialog = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove repo" }));
    const ask = within(dialog).getByRole("alertdialog", { name: "Remove acme/widgets?" });
    fireEvent.click(within(ask).getByRole("button", { name: "Cancel" }));
    expect(within(dialog).queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(api.calls.some((c) => c.path === "/api/remove-repo")).toBe(false);

    fireEvent.click(within(dialog).getByRole("button", { name: "Remove repo" }));
    const again = within(dialog).getByRole("alertdialog", { name: "Remove acme/widgets?" });
    fireEvent.click(within(again).getByRole("button", { name: "Remove acme/widgets" }));
    await waitForElementToBeRemoved(() => screen.queryByRole("region", { name: "acme/widgets" }));
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/remove-repo", token: FAKE_TOKEN, body: { name: "acme/widgets" } });
    expect(screen.getByText("No repos in the config yet.")).toBeInTheDocument();
  });

  it("says why when the remove is refused, and keeps the repo", async () => {
    const api = installFakeApi({ repos: [repo], accounts });
    api.removeRefusal = { status: 500, error: "saving the config: disk full" };
    openLink();
    render(<App />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const dialog = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove repo" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove acme/widgets" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("saving the config: disk full");
    expect(screen.getByRole("region", { name: "acme/widgets" })).toBeInTheDocument();
  });

  it("is reachable from the app's Settings, through the repo's own Settings", async () => {
    const api = installFakeApi({ repos: [repo], accounts });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    render(<App />);
    const settings = await screen.findByRole("dialog", { name: "Settings" });
    fireEvent.click(await within(settings).findByRole("button", { name: "Settings for acme/widgets" }));
    const dialog = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove repo" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove acme/widgets" }));
    await waitFor(() => expect(within(settings).getByText("No repos in the config yet.")).toBeInTheDocument());
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/remove-repo", token: FAKE_TOKEN, body: { name: "acme/widgets" } });
  });
});
