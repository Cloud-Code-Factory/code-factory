import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Account, RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { account as accountOf, repo as repoOf } from "./test/builders";
import { repoCard, showView } from "./test/views";

// The console's forms share one layout: a row per field, its label in the left column and its control in the
// right, the form's actions in one row, and a destructive action in an area of its own.

const repo: RepoState = repoOf("acme/widgets", {
  folder: "/code/widgets",
  account: "",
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

// row is the field row a control sits in.
function row(control: HTMLElement): HTMLElement {
  const r = control.closest<HTMLElement>(".field");
  if (!r) throw new Error("the control isn't in a field row");
  return r;
}

describe("form layout", () => {
  it("lays out the repo Settings form one field per row, its actions in one row, Remove repo apart", async () => {
    installFakeApi({ repos: [repo], accounts });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(within(p).getByRole("button", { name: "Settings for acme/widgets" }));
    const dialog = screen.getByRole("dialog", { name: "Settings for acme/widgets" });

    const controls = [
      within(dialog).getByLabelText("Folder"),
      within(dialog).getByLabelText("Sessions at once"),
      within(dialog).getByRole("combobox", { name: "Account" }),
      within(dialog).getByRole("checkbox", { name: "Only assigned to me" }),
      within(dialog).getByLabelText("Ready label"),
      within(dialog).getByLabelText("In-progress label"),
      within(dialog).getByLabelText("Human label"),
      within(dialog).getByLabelText("Waiting label"),
      within(dialog).getByLabelText("Skip labels"),
      within(dialog).getByRole("combobox", { name: "Merge" }),
    ];
    const rows = controls.map(row);
    expect(new Set(rows).size).toBe(controls.length);

    const save = within(dialog).getByRole("button", { name: "Save" });
    const cancel = within(dialog).getByRole("button", { name: "Cancel" });
    expect(save.parentElement).toBe(cancel.parentElement);
    expect(save.parentElement).toHaveClass("actions");

    const remove = within(dialog).getByRole("button", { name: "Remove repo" });
    expect(save.closest("form")).not.toContainElement(remove);
    expect(remove).toHaveClass("danger");
    expect(remove.closest(".danger-zone")).not.toBeNull();
  });

  it("lays out Add repo's fields one per row", async () => {
    installFakeApi({ repos: [repo], accounts });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    const rows = [
      within(dialog).getByLabelText("GitHub name"),
      within(dialog).getByRole("checkbox", { name: "Use a folder I already have" }),
      within(dialog).getByLabelText("Sessions at once"),
      within(dialog).getByRole("combobox", { name: "Account" }),
      within(dialog).getByRole("checkbox", { name: "Only assigned to me" }),
    ].map(row);
    expect(new Set(rows).size).toBe(5);
    const add = within(dialog).getByRole("button", { name: "Add" });
    expect(add.parentElement).toBe(within(dialog).getByRole("button", { name: "Cancel" }).parentElement);
  });
});
