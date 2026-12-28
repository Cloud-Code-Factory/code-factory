import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { job, repo } from "./test/builders";
import { showView } from "./test/views";

// The server lists the repos by owner/name with letter case ignored; every view shows them in the order the
// state gives and keeps no sort of its own. A case-sensitive sort would put Beta/x first.

const names = ["alpha/y", "Beta/x", "zeta/b"];

// before is whether a comes before b in the page.
const before = (a: HTMLElement, b: HTMLElement) => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;

describe("the repos' order", () => {
  it("is the state's in the side panel, Settings and the Terminals view", async () => {
    installFakeApi({ repos: names.map((n) => repo(n)), jobs: names.map((n, i) => job({ id: `j${i}`, repo: n, name: `j${i}-spec-1` })) });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);

    const panels = await Promise.all(names.map((n) => screen.findByRole("region", { name: n })));
    expect(before(panels[0]!, panels[1]!) && before(panels[1]!, panels[2]!)).toBe(true);

    const view = await showView("Terminals");
    await within(view).findAllByRole("list", { name: "Jobs" });
    expect(within(view).getAllByRole("heading").map((h) => h.textContent)).toEqual(names);

    fireEvent.click(within(screen.getByRole("banner")).getByRole("button", { name: "Settings" }));
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    fireEvent.click(within(dialog).getByRole("tab", { name: "Repos" }));
    const list = within(dialog).getByRole("list", { name: "Repos" });
    expect(within(list).getAllByRole("listitem").map((li) => li.textContent)).toEqual(names.map((n) => expect.stringContaining(n)));
  });

  it("puts a repo added between two others between them, without a reload", async () => {
    installFakeApi({ repos: [repo("acme/alpha"), repo("acme/zeta")] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.change(within(dialog).getByLabelText("GitHub name"), { target: { value: "acme/Middle" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));

    const added = await screen.findByRole("region", { name: "acme/Middle" });
    expect(before(screen.getByRole("region", { name: "acme/alpha" }), added)).toBe(true);
    expect(before(added, screen.getByRole("region", { name: "acme/zeta" }))).toBe(true);
  });
});
