import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account, Machine, RemoteStatus, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { account as accountOf, remote as remoteOf, repo as repoOf } from "./test/builders";

// A remote device never names a folder on the Mac (ADR 0009): it isn't offered Add account, sees a repo's folder and an
// account's config folder read-only, each with a line saying where they change, and adds a repo by its GitHub name alone,
// only with the live terminal allowed.

const repo: RepoState = repoOf("acme/widgets", {
  folder: "/code/widgets",
  account: "",
  auto: false,
  sessionsAtOnce: 1,
  slotsHeld: 0,
  pauses: [],
  onlyAssignedToMe: false,
  labels: { ready: "ready-for-agent", inProgress: "in-progress", triage: "needs-triage" },
  skipLabels: [],
  merge: "ask",
});

const accounts: Account[] = [
  accountOf(),
  accountOf({ name: "work", configDir: "/Users/me/.claude-work" }),
];

const tablet: RemoteStatus = remoteOf({ level: "LAN", remote: true, terminal: false });
const ADD_ELSEWHERE = /Add a repo on the Mac, the computer that runs Code Factory, or allow the live terminal for other devices there/;
const ON_THE_MAC = /on the Mac, the computer that runs Code Factory/;

function open(route = "") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route}`);
}

describe("On a remote device", () => {
  it("with the live terminal off, says it has to be allowed on the Mac instead of offering Add repo", async () => {
    const api = installFakeApi({ repos: [repo], accounts, remote: tablet });
    open();
    render(<App />);
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(screen.queryByRole("button", { name: "Add repo" })).not.toBeInTheDocument();
    expect(screen.getByText(ADD_ELSEWHERE)).toBeInTheDocument();
    expect(api.calls.some((c) => c.path === "/api/github-repos")).toBe(false);
  });

  it("with the live terminal allowed, adds a repo by its GitHub name, and offers no folder", async () => {
    const api = installFakeApi({ repos: [repo], accounts, remote: { ...tablet, terminal: true }, canChooseFolder: true });
    api.gitHubRepos = ["acme/gears"];
    open();
    render(<App />);
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(screen.queryByText(ADD_ELSEWHERE)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    expect(within(dialog).queryByRole("checkbox", { name: "Use a folder I already have" })).not.toBeInTheDocument();
    expect(within(dialog).queryByLabelText("Folder")).not.toBeInTheDocument();
    expect(within(dialog).queryByRole("button", { name: "Choose…" })).not.toBeInTheDocument();
    fireEvent.click(await within(dialog).findByRole("option", { name: "acme/gears" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));

    expect(await screen.findByRole("region", { name: "acme/gears" })).toBeInTheDocument();
    const add = api.calls.find((c) => c.path === "/api/repos");
    expect(add?.body).toMatchObject({ name: "acme/gears" });
    expect(add?.body).not.toHaveProperty("folder");
  });

  it("doesn't offer Add repo or Add account in Settings, nor any folder found on the Mac", async () => {
    const api = installFakeApi({ repos: [repo], accounts, remote: tablet });
    api.claudeFolders = [{ configDir: "~/.claude-play", suggestedName: "play" }];
    open("&/settings");
    render(<App />);
    const settings = await screen.findByRole("dialog", { name: "Settings" });
    await within(settings).findByRole("listitem", { name: "work" });
    expect(within(settings).queryByRole("button", { name: "Add account" })).not.toBeInTheDocument();
    expect(within(settings).getByText(/Add an account on the Mac, the computer that runs Code Factory/)).toBeInTheDocument();
    expect(within(settings).queryByRole("group", { name: /^Found/ })).not.toBeInTheDocument();
    expect(api.calls.some((c) => c.path === "/api/setup/claude-folders")).toBe(false);
    fireEvent.click(within(settings).getByRole("tab", { name: "Repos" }));
    expect(await within(settings).findByText(ADD_ELSEWHERE)).toBeInTheDocument();
    expect(within(settings).queryByRole("button", { name: "Add repo" })).not.toBeInTheDocument();
  });

  it("shows a repo's install commands read-only, and saves its tools without them", async () => {
    const workers: Machine[] = [{ worker: "", kind: "mac", sessionsAtOnce: 1, slotsHeld: 0, pick: true }, { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 0 }];
    const tools = { workerTools: ["just", "make", "go"], workerToolInstalls: { just: "get just" }, toolChecks: { have: [], tools: { just: {}, make: { needsCommand: ["mini"] }, go: {} } } };
    const api = installFakeApi({ repos: [{ ...repo, ...tools, machines: workers, autoRunsOn: ["my-workers", "mac"], neverUseWorkers: false }], accounts, remote: tablet });
    open();
    render(<App />);
    fireEvent.click(within(await screen.findByRole("region", { name: "acme/widgets" })).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    fireEvent.click(within(form).getByRole("button", { name: /^Install commands/ }));
    fireEvent.click(within(form).getByRole("button", { name: "Command for just" }));
    const command = within(form).getByRole("textbox", { name: "Install command for just" });
    expect(command).toHaveValue("get just");
    expect(command).toHaveAttribute("readonly");
    expect(within(form).queryByRole("button", { name: "Command for make" })).not.toBeInTheDocument();
    expect(within(form).queryByRole("combobox", { name: /another tool/ })).not.toBeInTheDocument();
    fireEvent.change(within(form).getByRole("textbox", { name: "Commands its jobs need on a worker" }), { target: { value: "just" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(form).not.toBeVisible());
    const edit = api.calls.find((c) => c.path === "/api/repo")?.body;
    expect(edit).toMatchObject({ workerTools: ["just"] });
    expect(edit).not.toHaveProperty("workerToolInstalls");
  });

  it("shows a repo's folder read-only and saves the rest without it", async () => {
    const api = installFakeApi({ repos: [repo], accounts, remote: tablet });
    open();
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const folder = within(form).getByLabelText("Folder");
    expect(folder).toHaveValue("/code/widgets");
    expect(folder).toHaveAttribute("readonly");
    expect(within(form).queryByRole("button", { name: "Choose…" })).not.toBeInTheDocument();
    expect(within(form).queryByRole("checkbox", { name: "Use a folder I already have" })).not.toBeInTheDocument();
    expect(within(form).getByText(ON_THE_MAC)).toBeInTheDocument();
    fireEvent.change(within(form).getByLabelText("Sessions at once"), { target: { value: "3" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));

    expect(await within(p).findByText("0 of 3 sessions at once in use")).toBeInTheDocument();
    const save = api.calls.find((c) => c.path === "/api/repo");
    expect(save?.body).toMatchObject({ name: "acme/widgets", sessionsAtOnce: 3 });
    expect(save?.body).not.toHaveProperty("folder");
  });

  it("shows a repo's own clone read-only, with no switch, and saves the rest without either", async () => {
    const api = installFakeApi({ repos: [{ ...repo, folder: "" }], accounts, remote: tablet });
    open();
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const form = screen.getByRole("dialog", { name: "Settings for acme/widgets" });
    const clone = within(form).getByLabelText("Clone");
    expect(clone).toHaveValue("/Users/me/code-factory/acme/widgets");
    expect(clone).toHaveAttribute("readonly");
    expect(within(form).getByText(/Code Factory makes this clone and looks after it.*on the Mac, the computer that runs Code Factory/)).toBeInTheDocument();
    expect(within(form).queryByLabelText("Folder")).not.toBeInTheDocument();
    expect(within(form).queryByRole("checkbox", { name: "Use a folder I already have" })).not.toBeInTheDocument();
    fireEvent.change(within(form).getByLabelText("Sessions at once"), { target: { value: "3" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));

    expect(await within(p).findByText("0 of 3 sessions at once in use")).toBeInTheDocument();
    const save = api.calls.find((c) => c.path === "/api/repo");
    expect(save?.body).toMatchObject({ name: "acme/widgets", sessionsAtOnce: 3 });
    expect(save?.body).not.toHaveProperty("folder");
    expect(save?.body).not.toHaveProperty("ownClone");
  });

  it("shows an account's config folder read-only and saves its name without it", async () => {
    const api = installFakeApi({ repos: [repo], accounts, remote: tablet });
    open("&/settings");
    render(<App />);
    const settings = await screen.findByRole("dialog", { name: "Settings" });
    const row = await within(settings).findByRole("listitem", { name: "work" });
    fireEvent.click(within(row).getByRole("button", { name: "Edit" }));
    const form = within(row).getByRole("form", { name: "Edit work" });
    const folder = within(form).getByLabelText("Config folder");
    expect(folder).toHaveValue("/Users/me/.claude-work");
    expect(folder).toHaveAttribute("readonly");
    expect(within(form).getByText(ON_THE_MAC)).toBeInTheDocument();
    fireEvent.change(within(form).getByLabelText("Name"), { target: { value: "office" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));

    await within(settings).findByRole("listitem", { name: "office" });
    const edit = api.calls.find((c) => c.path === "/api/account");
    expect(edit?.body).toEqual({ name: "work", newName: "office" });
  });
});

describe("On the Mac", () => {
  it("offers Add repo and Add account, and the folders are editable", async () => {
    installFakeApi({ repos: [repo], accounts, remote: remoteOf({ level: "LAN" }) });
    open("&/settings");
    render(<App />);
    const settings = await screen.findByRole("dialog", { name: "Settings" });
    const row = await within(settings).findByRole("listitem", { name: "work" });
    expect(within(settings).getByRole("button", { name: "Add account" })).toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: "Edit" }));
    expect(within(row).getByLabelText("Config folder")).not.toHaveAttribute("readonly");
    expect(within(settings).queryByText(ON_THE_MAC)).not.toBeInTheDocument();
    fireEvent.click(within(settings).getByRole("tab", { name: "Repos" }));
    expect(await within(settings).findByRole("button", { name: "Add repo" })).toBeInTheDocument();
  });
});
