import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRows } from "./test/views";
import { job } from "./test/builders";

describe("job states and Needs you", () => {
  it("shows each job's state in words", async () => {
    installFakeApi({
      repos: [],
      jobs: [
        job({ id: "a", numbers: [3] }),
        job({ id: "b", numbers: [4], status: "needs-you", waiting: "Claude needs your permission to use Bash" }),
        job({ id: "c", numbers: [5], status: "turn-ended" }),
      ],
    });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    const rows = await jobRows();
    expect(rows.map((r) => r.querySelector("[data-status]")?.textContent)).toEqual(["working", "needs you", "turn ended"]);
    for (const r of rows) expect(within(r).getByRole("button", { name: "Show window" })).toBeInTheDocument();
  });

  it("lists every job waiting on you, with why, and offers to show its window", async () => {
    installFakeApi({
      repos: [],
      jobs: [job({ id: "a", numbers: [3] }), job({ id: "b", numbers: [4], status: "needs-you", waiting: "Claude needs your permission to use Bash" })],
      needsYou: [{ job: "b", name: "widgets-spec-4", repo: "acme/widgets", why: "Claude needs your permission to use Bash" }],
    });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    const list = await screen.findByRole("region", { name: "Needs you" });
    const rows = within(list).getAllByRole("listitem");
    expect(rows).toHaveLength(1);
    expect(rows[0]).toHaveTextContent("widgets-spec-4");
    expect(rows[0]).toHaveTextContent("Claude needs your permission to use Bash");
    // Show window brings its window forward with the keyboard (Desktop.test.tsx).
    expect(within(rows[0]!).getByRole("button", { name: "Show window widgets-spec-4" })).toBeInTheDocument();
  });

  it("notes that trusting a folder covers the whole repository", async () => {
    const why = "the folder-trust check: does its account trust /src/widgets?";
    const note = "Trusting it covers the whole repository: later jobs in this repo on this account won't ask again.";
    installFakeApi({
      repos: [],
      jobs: [job({ id: "b", numbers: [4], status: "needs-you", waiting: why })],
      needsYou: [{ job: "b", name: "widgets-spec-4", repo: "acme/widgets", why, waitKind: "trust", note }],
    });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    const list = await screen.findByRole("region", { name: "Needs you" });
    const row = within(list).getByRole("listitem");
    expect(row).toHaveTextContent(why);
    expect(row).toHaveTextContent(note);
  });

  it("shows no Needs you list when nothing waits on you", async () => {
    installFakeApi({ repos: [], jobs: [job({ id: "a", numbers: [3] })] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await jobRows();
    expect(screen.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument();
  });
});
