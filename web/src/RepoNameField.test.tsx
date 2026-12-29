import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { account as accountOf, repo as repoOf } from "./test/builders";

// Add repo's name field: the repos gh's sign-in can push to, searched as you type.

const REPOS = ["acme/widgets", "acme/gears", "me/dotfiles", "friend/widget-game"];

// openAddRepo opens Add repo with REPOS on GitHub and acme/widgets added; set changes the fake API first.
async function openAddRepo(set: (api: FakeApi) => void = () => {}) {
  const api = installFakeApi({ repos: [repoOf("acme/widgets")], accounts: [accountOf()] });
  api.gitHubRepos = REPOS;
  set(api);
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  const button = await screen.findByRole("button", { name: "Add repo" });
  expect(reads(api)).toBe(0);
  fireEvent.click(button);
  const dialog = screen.getByRole("dialog", { name: "Add repo" });
  return { api, dialog, name: within(dialog).getByRole("combobox", { name: "GitHub name" }) };
}

const reads = (api: FakeApi) => api.calls.filter((c) => c.path === "/api/github-repos").length;
const options = (dialog: HTMLElement) => within(dialog).queryAllByRole("option").map((o) => o.textContent);
const typeIn = (field: HTMLElement, value: string) => fireEvent.change(field, { target: { value } });
const added = (api: FakeApi) => (api.calls.find((c) => c.path === "/api/repos")?.body as { name?: string } | undefined)?.name;
// highlighted is the option the keyboard is on, as a screen reader is told.
const highlighted = (field: HTMLElement) => document.getElementById(field.getAttribute("aria-activedescendant") ?? "")?.textContent;

describe("The repos to pick from", () => {
  it("are read once Add repo opens, and searched in the page by owner and name", async () => {
    const { api, dialog, name } = await openAddRepo();
    await within(dialog).findByRole("listbox", { name: "Repos you can push to" });
    expect(options(dialog)).toEqual(["acme/widgets Added", "acme/gears", "me/dotfiles", "friend/widget-game"]);
    typeIn(name, "WIDGET");
    expect(options(dialog)).toEqual(["acme/widgets Added", "friend/widget-game"]);
    typeIn(name, "acme");
    expect(options(dialog)).toEqual(["acme/widgets Added", "acme/gears"]);
    typeIn(name, "acme/g");
    expect(options(dialog)).toEqual(["acme/gears"]);
    expect(within(dialog).getByRole("status")).toHaveTextContent("1 repo");
    expect(reads(api)).toBe(1);
  });

  it("fill the field in with the one clicked, which Add then adds", async () => {
    const { api, dialog, name } = await openAddRepo();
    typeIn(name, "gea");
    fireEvent.click(await within(dialog).findByRole("option", { name: "acme/gears" }));
    expect(name).toHaveValue("acme/gears");
    expect(within(dialog).queryByRole("listbox")).not.toBeInTheDocument();
    expect(name).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    await screen.findByRole("region", { name: "acme/gears" });
    expect(added(api)).toBe("acme/gears");
  });

  it("can't be picked when already added", async () => {
    const { dialog, name } = await openAddRepo();
    const widgets = await within(dialog).findByRole("option", { name: "acme/widgets Added" });
    expect(widgets).toHaveAttribute("aria-disabled", "true");
    expect(within(dialog).getByRole("option", { name: "acme/gears" })).not.toHaveAttribute("aria-disabled");
    fireEvent.click(widgets);
    expect(name).toHaveValue("");
    fireEvent.keyDown(name, { key: "ArrowDown" });
    expect(highlighted(name)).toBe("acme/widgets Added");
    // Enter there neither picks it nor submits the form.
    expect(fireEvent.keyDown(name, { key: "Enter" })).toBe(false);
    expect(name).toHaveValue("");
    expect(within(dialog).getByRole("listbox")).toBeInTheDocument();
  });

  it("are picked by keyboard: the arrows go round the list, Enter picks and Escape closes only the list", async () => {
    const { dialog, name } = await openAddRepo();
    await within(dialog).findByRole("listbox");
    expect(name).toHaveFocus();
    expect(name).toHaveAttribute("aria-expanded", "true");
    expect(highlighted(name)).toBeUndefined();
    fireEvent.keyDown(name, { key: "ArrowUp" });
    expect(highlighted(name)).toBe("friend/widget-game");
    fireEvent.keyDown(name, { key: "ArrowDown" });
    fireEvent.keyDown(name, { key: "ArrowDown" });
    expect(highlighted(name)).toBe("acme/gears");
    expect(within(dialog).getByRole("option", { selected: true })).toHaveTextContent("acme/gears");
    expect(fireEvent.keyDown(name, { key: "Enter" })).toBe(false);
    expect(name).toHaveValue("acme/gears");
    expect(within(dialog).queryByRole("listbox")).not.toBeInTheDocument();
    // With nothing highlighted, Enter is the form's: it adds the repo.
    expect(fireEvent.keyDown(name, { key: "Enter" })).toBe(true);

    fireEvent.keyDown(name, { key: "ArrowDown" });
    expect(options(dialog)).toEqual(["acme/gears"]);
    expect(fireEvent.keyDown(name, { key: "Escape" })).toBe(false);
    expect(within(dialog).queryByRole("listbox")).not.toBeInTheDocument();
    expect(fireEvent.keyDown(name, { key: "Escape" })).toBe(true); // the dialog's
  });

  it("lose the highlight when the search changes, so Enter adds what is typed", async () => {
    const { dialog, name } = await openAddRepo();
    await within(dialog).findByRole("listbox");
    fireEvent.keyDown(name, { key: "ArrowDown" });
    typeIn(name, "me/dot");
    expect(name).not.toHaveAttribute("aria-activedescendant");
    expect(fireEvent.keyDown(name, { key: "Enter" })).toBe(true);
  });

  it("leave an Enter or Escape that ends an input method's composition alone", async () => {
    const { dialog, name } = await openAddRepo();
    await within(dialog).findByRole("listbox");
    fireEvent.keyDown(name, { key: "ArrowDown" });
    fireEvent.keyDown(name, { key: "Escape", isComposing: true });
    expect(within(dialog).getByRole("listbox")).toBeInTheDocument();
  });

  it("show the first hundred of a long list, and search all of it", async () => {
    const { dialog, name } = await openAddRepo((api) => {
      api.gitHubRepos = Array.from({ length: 250 }, (_, i) => `acme/repo-${i}`);
    });
    await within(dialog).findByRole("listbox");
    expect(options(dialog)).toHaveLength(100);
    expect(within(dialog).getByRole("status")).toHaveTextContent("The first 100 of 250 repos");
    typeIn(name, "repo-249");
    expect(options(dialog)).toEqual(["acme/repo-249"]);
  });
});

describe("Typing a name", () => {
  it("adds a repo the list doesn't have", async () => {
    const { api, dialog, name } = await openAddRepo();
    await within(dialog).findByRole("listbox");
    typeIn(name, "other/thing");
    expect(within(dialog).queryByRole("listbox")).not.toBeInTheDocument();
    expect(within(dialog).getByRole("status")).toHaveTextContent("No repo in the list matches");
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    await screen.findByRole("region", { name: "other/thing" });
    expect(added(api)).toBe("other/thing");
  });

  it("works while the list loads, which keeps what is typed", async () => {
    let answer = () => {};
    const { api, dialog, name } = await openAddRepo((a) => {
      a.holdGitHubRepos = new Promise((r) => (answer = r));
    });
    expect(within(dialog).getByRole("status")).toHaveTextContent("Listing the repos you can push to…");
    typeIn(name, "acme/g");
    answer();
    await waitFor(() => expect(options(dialog)).toEqual(["acme/gears"]));
    expect(name).toHaveValue("acme/g");
    typeIn(name, "https://github.com/acme/cogs");
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    await screen.findByRole("region", { name: "acme/cogs" });
    expect(added(api)).toBe("https://github.com/acme/cogs");
  });

  it("works when the list fails, which shows what gh said", async () => {
    const { api, dialog, name } = await openAddRepo((a) => {
      a.gitHubReposRefusal = refusals.gitHubReposBadCredentials;
    });
    await waitFor(() => expect(within(dialog).getByRole("status")).toHaveTextContent("Bad credentials (HTTP 401)"));
    expect(within(dialog).queryByRole("listbox")).not.toBeInTheDocument();
    typeIn(name, "acme/gears");
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    await screen.findByRole("region", { name: "acme/gears" });
    expect(added(api)).toBe("acme/gears");
  });
});
