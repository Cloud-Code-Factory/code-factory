import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { jobRows, showView } from "./test/views";
import { job } from "./test/builders";

const working = job({ id: "j1", numbers: [3] });
const failed = job({ id: "j2", numbers: [5], status: "failed" });
const stopped = job({ id: "j3", numbers: [7], status: "stopped" });
const merged = job({ id: "j4", numbers: [9], status: "merged" });

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

// row is the Jobs list's entry for the job named name.
async function row(name: string): Promise<HTMLElement> {
  const rows = await jobRows();
  const r = rows.find((li) => li.textContent?.includes(name));
  if (!r) throw new Error(`no job ${name} in the Jobs list`);
  return r;
}

describe("dismissing finished jobs", () => {
  it("offers Dismiss on finished jobs only", async () => {
    installFakeApi({ repos: [], jobs: [working, failed, stopped, merged] });
    openLink();
    render(<App />);
    const w = await row("widgets-spec-3");
    const f = await row("widgets-spec-5");
    const s = await row("widgets-spec-7");
    const m = await row("widgets-spec-9");
    expect(within(w).queryByRole("button", { name: /Dismiss/ })).not.toBeInTheDocument();
    expect(within(f).getByRole("button", { name: "Dismiss widgets-spec-5" })).toBeInTheDocument();
    expect(within(s).getByRole("button", { name: "Dismiss widgets-spec-7" })).toBeInTheDocument();
    expect(within(m).getByRole("button", { name: "Dismiss widgets-spec-9" })).toBeInTheDocument();
  });

  it("dismisses a failed job: the API is called and the job leaves the list", async () => {
    const api = installFakeApi({ repos: [], jobs: [working, failed] });
    openLink();
    render(<App />);
    const f = await row("widgets-spec-5");
    fireEvent.click(within(f).getByRole("button", { name: "Dismiss widgets-spec-5" }));

    await row("widgets-spec-3");
    await expect.poll(() => screen.queryByText("widgets-spec-5")).toBeNull();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/dismiss", token: FAKE_TOKEN, body: { id: "j2" } });
  });

  it("Clear finished dismisses every finished job and leaves the running one", async () => {
    const api = installFakeApi({ repos: [], jobs: [working, failed, stopped, merged] });
    openLink();
    render(<App />);
    const panel = await showView("Terminals");
    await within(panel).findAllByRole("list", { name: "Jobs" });
    fireEvent.click(within(panel).getByRole("button", { name: "Clear finished" }));

    await expect.poll(() => within(panel).queryAllByRole("listitem").length).toBe(1);
    expect(within(panel).getByRole("listitem")).toHaveTextContent("widgets-spec-3");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/clear-finished", token: FAKE_TOKEN, body: {} });
    expect(within(panel).queryByRole("button", { name: "Clear finished" })).not.toBeInTheDocument();
  });

  it("says why a dismiss was refused", async () => {
    const api = installFakeApi({ repos: [], jobs: [failed] });
    api.dismissRefusal = refusals.dismissNotFinished;
    openLink();
    render(<App />);
    const f = await row("widgets-spec-5");
    fireEvent.click(within(f).getByRole("button", { name: "Dismiss widgets-spec-5" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.dismissNotFinished.error);
  });
});
