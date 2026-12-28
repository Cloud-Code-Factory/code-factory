import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { PendingButton, usePendingSubmit } from "./Pending";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { jobRows, showView } from "./test/views";
import { job, repo as repoOf } from "./test/builders";

// A button whose click awaits a server call is disabled while the call runs, says what it's doing, and comes back
// when the call settles, whether it succeeded or failed.

const repo: RepoState = repoOf("acme/widgets", {
  queue: [
    { kind: "spec", number: 3, title: "Spec: gears" },
    { kind: "spec", number: 4, title: "Spec: cogs" },
  ],
});

const working = job({
  id: "j1",
  numbers: [3],
  canMerge: true,
  worktree: "/repos/widgets-spec-3",
  branch: "code-factory/widgets-spec-3",
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

// hold keeps POSTs to path open until the returned release is called.
function hold(api: FakeApi, path: string): () => Promise<void> {
  let release!: () => void;
  api.hold[path] = new Promise<void>((r) => (release = r));
  return async () => {
    await act(async () => release());
  };
}

function calls(api: FakeApi, path: string) {
  return api.calls.filter((c) => c.method === "POST" && c.path === path);
}

async function panel() {
  return screen.findByRole("region", { name: "acme/widgets" });
}

describe("a button with a call in flight", () => {
  it("Start is disabled and says Starting… until the job shows, and a second click sends nothing", async () => {
    const api = installFakeApi({ repos: [repo] });
    const release = hold(api, "/api/start");
    openLink();
    render(<App />);
    const start = within(await panel()).getByRole("button", { name: "Start #3" });
    fireEvent.click(start);
    fireEvent.click(start);

    expect(start).toBeDisabled();
    expect(start).toHaveAttribute("aria-busy", "true");
    expect(start).toHaveTextContent("Starting…");
    // Only the clicked item's Start is pending.
    const other = within(await panel()).getByRole("button", { name: "Start #4" });
    expect(other).toBeEnabled();
    expect(other).toHaveTextContent("Start");
    expect(calls(api, "/api/start")).toHaveLength(1);

    await release();
    expect((await jobRows())[0]).toHaveTextContent("widgets-spec-3");
    expect(calls(api, "/api/start")).toHaveLength(1);
  });

  it("comes back with its own label after a refusal, and the refusal shows as before", async () => {
    const api = installFakeApi({ repos: [repo] });
    api.startRefusal = refusals.startBeingStarted;
    const release = hold(api, "/api/start");
    openLink();
    render(<App />);
    const start = within(await panel()).getByRole("button", { name: "Start #3" });
    fireEvent.click(start);
    expect(start).toBeDisabled();

    await release();
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.startBeingStarted.error);
    expect(start).toBeEnabled();
    expect(start).not.toHaveAttribute("aria-busy");
    expect(start).toHaveTextContent("Start");
  });

  it("Finish setup is disabled and says Finishing setup… while the setup is saved", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    const release = hold(api, "/api/setup");
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Next" }));
    fireEvent.change(within(wizard).getByLabelText("Folder"), { target: { value: "/code/gears" } });
    const finish = within(wizard).getByRole("button", { name: "Finish setup" });
    await waitFor(() => expect(finish).toBeEnabled());
    fireEvent.click(finish);

    expect(finish).toBeDisabled();
    expect(finish).toHaveAttribute("aria-busy", "true");
    expect(finish).toHaveTextContent("Finishing setup…");
    fireEvent.click(finish);
    expect(calls(api, "/api/setup")).toHaveLength(1);

    await release();
    expect(await screen.findByRole("region", { name: "acme/gears" })).toBeInTheDocument();
  });

  it.each([
    ["/api/skip", "Skip #3", "Skipping…"],
    ["/api/stop", "Stop widgets-spec-3", "Stopping…"],
    ["/api/merge", "Merge widgets-spec-3", "Merging…"],
    ["/api/pause", "Pause all starting", "Pausing…"],
  ])("%s: %s says %s and takes no second click", async (path, name, busy) => {
    const api = installFakeApi({ repos: [repo], jobs: [working] });
    const release = hold(api, path);
    openLink();
    render(<App />);
    await panel();
    if (path === "/api/stop" || path === "/api/merge") await showView("Terminals");
    const button = await screen.findByRole("button", { name });
    fireEvent.click(button);
    fireEvent.click(button);

    expect(button).toBeDisabled();
    expect(button).toHaveAttribute("aria-busy", "true");
    // An icon button (the global Pause) keeps its icon and says it in its hover instead.
    if (button.classList.contains("icon-button")) expect(button).toHaveAttribute("title", busy);
    else expect(button).toHaveTextContent(busy);
    expect(calls(api, path)).toHaveLength(1);
    await release();
  });
  it("a form's submit button (Add repo's Add) says Adding… and takes no second submit", async () => {
    const api = installFakeApi({ repos: [repo] });
    const release = hold(api, "/api/repos");
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.change(within(dialog).getByLabelText("GitHub name"), { target: { value: "acme/gears" } });
    const add = within(dialog).getByRole("button", { name: "Add" });
    fireEvent.click(add);
    fireEvent.submit(add.closest("form")!);

    expect(add).toBeDisabled();
    expect(add).toHaveAttribute("aria-busy", "true");
    expect(add).toHaveTextContent("Adding…");
    expect(calls(api, "/api/repos")).toHaveLength(1);
    await release();
    expect(await screen.findByRole("region", { name: "acme/gears" })).toBeInTheDocument();
  });

  it("the Auto switch takes no change while one is being saved", async () => {
    const api = installFakeApi({ repos: [repo] });
    const release = hold(api, "/api/auto");
    openLink();
    render(<App />);
    const auto = within(await panel()).getByRole("checkbox", { name: "Auto" });
    fireEvent.click(auto);
    expect(auto).toBeDisabled();
    fireEvent.click(auto);
    expect(calls(api, "/api/auto")).toHaveLength(1);
    await release();
    expect(await within(await panel()).findByRole("checkbox", { name: "Auto" })).toBeEnabled();
  });
});

describe("a failed call nobody reported", () => {
  it("a PendingButton whose call rejects shows why, and the next click clears it", async () => {
    let fail = true;
    render(
      <PendingButton busyLabel="Going…" onClick={async () => (fail ? Promise.reject(new Error("the server said no")) : undefined)}>
        Go
      </PendingButton>,
    );
    const go = screen.getByRole("button", { name: "Go" });
    await act(async () => fireEvent.click(go));
    expect(screen.getByRole("alert")).toHaveTextContent("the server said no");
    expect(go).toBeEnabled();
    fail = false;
    await act(async () => fireEvent.click(go));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("a form whose submit throws shows why through onProblem, with nothing left unhandled", async () => {
    function Form() {
      const [problem, setProblem] = useState<string | null>(null);
      const [saving, onSubmit] = usePendingSubmit(async () => {
        throw new Error("could not save");
      }, setProblem);
      return (
        <form aria-label="F" onSubmit={onSubmit}>
          {problem && <p role="alert">{problem}</p>}
          <PendingButton type="submit" pending={saving} busyLabel="Saving…">
            Save
          </PendingButton>
        </form>
      );
    }
    render(<Form />);
    await act(async () => fireEvent.submit(screen.getByRole("form", { name: "F" })));
    expect(screen.getByRole("alert")).toHaveTextContent("could not save");
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });
});
