import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo } from "./test/builders";

// An item Auto won't start again until something on it changes (its last job ended with no pull request) is marked
// in the queue, says why and how to get it going, and is counted apart in the collapsed repo's header.

const WHY =
  "Auto won't start this again until something on it changes: its last job, widgets-spec-4, ended with no pull request. " +
  "Click Start to run it now, or change the issue (a label, a comment) and Auto will try again.";

const widgets: RepoState = repo("acme/widgets", {
  account: "",
  queue: [
    { kind: "spec", number: 3, title: "Spec: gears" },
    { kind: "spec", number: 4, title: "Spec: cogs", waitsForChange: "widgets-spec-4" },
    { kind: "spec", number: 5, title: "Spec: belts" },
  ],
  auto: true,
  sessionsAtOnce: 1,
  slotsHeld: 0,
  pauses: [],
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

describe("an item Auto waits on for a change", () => {
  it("carries a badge saying why and how to start it; the others carry none", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    const [gears, cogs, belts] = within(within(p).getByRole("list", { name: "Queue" })).getAllByRole("listitem");
    if (!gears || !cogs || !belts) throw new Error("want 3 rows");
    const badge = within(cogs).getByRole("img", { name: WHY });
    expect(badge).toHaveAttribute("title", WHY);
    expect(badge).toHaveTextContent("waiting for a change");
    expect(within(gears).queryByRole("img")).not.toBeInTheDocument();
    expect(within(belts).queryByRole("img")).not.toBeInTheDocument();
    expect(within(gears).queryByText("waiting for a change")).not.toBeInTheDocument();
  });

  it("is left out of the header's ready count and counted on its own", async () => {
    window.localStorage.clear();
    installFakeApi({ repos: [widgets, { ...widgets, name: "acme/gadgets", queue: widgets.queue.map((it) => ({ ...it, waitsForChange: undefined })) }] });
    openLink();
    render(<App />);
    for (const name of ["acme/widgets", "acme/gadgets"]) {
      const r = await screen.findByRole("region", { name });
      if (!within(r).queryByLabelText("Summary")) {
        fireEvent.click(within(r).getByRole("button", { name }));
      }
    }
    const w = within(screen.getByRole("region", { name: "acme/widgets" })).getByLabelText("Summary");
    expect(w).toHaveTextContent("2 ready");
    expect(w).toHaveTextContent("1 waiting for a change");
    const g = within(screen.getByRole("region", { name: "acme/gadgets" })).getByLabelText("Summary");
    expect(g).toHaveTextContent("3 ready");
    expect(g).not.toHaveTextContent("waiting");
  });
});
