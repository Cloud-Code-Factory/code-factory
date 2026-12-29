import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account, RemoteStatus, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { account as accountOf, remote as remoteOf, repo as repoOf } from "./test/builders";

// A remote device never names a folder on the Mac (ADR 0009): it isn't offered Add repo or Add account, and sees a
// repo's folder and an account's config folder read-only, each with a line saying where they change.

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

const tablet: RemoteStatus = remoteOf({ level: "LAN", remote: true });
const ON_THE_MAC = /on the Mac, the computer that runs Code Factory/;

function open(route = "") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route}`);
}

describe("On a remote device", () => {
  it("doesn't offer Add repo beside the repos, and says where to add one", async () => {
    installFakeApi({ repos: [repo], accounts, remote: tablet });
    open();
    render(<App />);
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(screen.queryByRole("button", { name: "Add repo" })).not.toBeInTheDocument();
    expect(screen.getByText(/Add a repo on the Mac, the computer that runs Code Factory/)).toBeInTheDocument();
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
    expect(await within(settings).findByText(/Add a repo on the Mac/)).toBeInTheDocument();
    expect(within(settings).queryByRole("button", { name: "Add repo" })).not.toBeInTheDocument();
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
