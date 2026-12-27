import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { jobRows, showView } from "./test/views";
import { job, repo } from "./test/builders";

const working = job({
  id: "j1",
  numbers: [3],
  worktree: "/repos/widgets-spec-3",
  branch: "code-factory/widgets-spec-3",
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

describe("stopping a job", () => {
  it("stops a working job, which stays listed as stopped with its spec back in the queue", async () => {
    const api = installFakeApi({ repos: [repo("acme/widgets")], jobs: [working] });
    openLink();
    render(<App />);
    const row = (await jobRows())[0]!;
    fireEvent.click(within(row).getByRole("button", { name: "Stop widgets-spec-3" }));

    expect(await within(row).findByText("stopped")).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/stop", token: FAKE_TOKEN, body: { id: "j1" } });
    expect(within(row).queryByRole("button", { name: /Stop/ })).not.toBeInTheDocument();
    expect(within(row).queryByRole("button", { name: /^Show window/ })).not.toBeInTheDocument();
    await showView("Repos");
    expect(await screen.findByRole("button", { name: "Start #3" })).toBeInTheDocument();
  });

  it("says why a stop failed", async () => {
    const api = installFakeApi({ repos: [], jobs: [working] });
    api.stopRefusal = refusals.stopNotRunning;
    openLink();
    render(<App />);
    const row = (await jobRows())[0]!;
    fireEvent.click(within(row).getByRole("button", { name: "Stop widgets-spec-3" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.stopNotRunning.error);
  });
});

describe("windows Code Factory doesn't know", () => {
  it("lists them, with nothing to act on them", async () => {
    installFakeApi({ repos: [], unknownWindows: [{ id: "@7", name: "by-hand", dead: false }] });
    openLink();
    render(<App />);
    const panel = within(await showView("Terminals")).getByRole("region", { name: "Other windows" });
    expect(within(panel).getByRole("listitem")).toHaveTextContent("by-hand");
    expect(within(panel).queryByRole("button")).not.toBeInTheDocument();
  });

  it("says which worker a window is on, and nothing for the Mac's", async () => {
    installFakeApi({
      repos: [],
      unknownWindows: [
        { id: "@7", name: "by-hand", dead: false },
        { id: "@7", name: "by-hand-there", dead: false, worker: "cf-box" },
      ],
    });
    openLink();
    render(<App />);
    const panel = within(await showView("Terminals")).getByRole("region", { name: "Other windows" });
    const [here, there] = within(panel).getAllByRole("listitem");
    expect(here).toHaveTextContent("by-hand @7");
    expect(here).not.toHaveTextContent(" on ");
    expect(there).toHaveTextContent("by-hand-there @7 on cf-box");
  });

  it("shows no such list when there are none", async () => {
    installFakeApi({ repos: [] });
    openLink();
    render(<App />);
    await screen.findByText(/no repos in the config/i);
    expect(screen.queryByRole("region", { name: "Other windows" })).not.toBeInTheDocument();
  });
});
