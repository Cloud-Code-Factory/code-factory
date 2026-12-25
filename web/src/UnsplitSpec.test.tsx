import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo } from "./test/builders";

// A spec with no tickets yet is held out, with Start anyway; a spec whose tickets were just created waits for them to
// settle, and says so.

const widgets = repo("acme/widgets", {
  queue: [
    { kind: "spec", number: 3, title: "Spec: gears", settling: true },
    { kind: "spec", number: 4, title: "Spec: cogs" },
  ],
  held: [
    { number: 15, title: "Paint it", reason: "blocked by #6, which isn't labelled ready-for-agent" },
    { number: 16, title: "Spec: belts", reason: "a spec with no tickets yet: split it with /to-tickets", startAnyway: true },
  ],
});

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
});

describe("a spec with no tickets yet", () => {
  it("has Start anyway in Held out, which starts it alone as an issue job", async () => {
    const api = installFakeApi({ repos: [widgets] });
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    fireEvent.click(within(p).getByRole("button", { name: "Held out (2)" }));
    const [paint, belts] = within(within(p).getByRole("list", { name: "Held out" })).getAllByRole("listitem");
    if (!paint || !belts) throw new Error("want 2 rows");
    expect(within(paint).queryByRole("button")).not.toBeInTheDocument();
    expect(belts).toHaveTextContent("#16 Spec: belts: a spec with no tickets yet: split it with /to-tickets");
    fireEvent.click(within(belts).getByRole("button", { name: "Start anyway #16" }));
    await screen.findAllByText(/widgets-issues-16/);
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/start",
      token: FAKE_TOKEN,
      body: { repo: "acme/widgets", kind: "issues", numbers: [16], anyway: true },
    });
  });
});

describe("a spec whose tickets are settling", () => {
  it("says why Auto waits, and can still be started by hand", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    const [gears, cogs] = within(within(p).getByRole("list", { name: "Queue" })).getAllByRole("listitem");
    if (!gears || !cogs) throw new Error("want 2 rows");
    const badge = within(gears).getByRole("img", { name: /5 minutes after its newest ticket was created.*Click Start/ });
    expect(badge).toHaveTextContent("waiting for its tickets to settle");
    expect(within(gears).getByRole("button", { name: "Start #3" })).toBeEnabled();
    expect(within(cogs).queryByRole("img")).not.toBeInTheDocument();
  });

  it("is counted apart from the ready ones in the collapsed header", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    const p = await screen.findByRole("region", { name: "acme/widgets" });
    if (!within(p).queryByLabelText("Summary")) fireEvent.click(within(p).getByRole("button", { name: "acme/widgets" }));
    const summary = within(p).getByLabelText("Summary");
    expect(summary).toHaveTextContent("1 ready");
    expect(summary).toHaveTextContent("1 waiting for tickets to settle");
  });
});
