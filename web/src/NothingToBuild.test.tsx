import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { Job } from "./api";
import { App } from "./App";
import { job } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { jobRows } from "./test/views";

// A job whose session says there is nothing to build waits on you with two ways to end it: Close, which names the
// issues it closes, and End job, which closes none.

const waiting = job({
  id: "j1",
  kind: "issues",
  numbers: [11, 12, 13],
  status: "nothing-to-build",
  waiting: "merged by hand in #9",
  nothingToBuild: true,
  built: [11, 13],
});
const needs = (j: Job, note?: string) => ({ job: j.id, name: j.name, repo: j.repo, why: j.waiting!, ...(note ? { note } : {}) });
const CLOSE = `Close #11, #13 and end ${waiting.name}`;
const END = `End job ${waiting.name}`;

function open() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
}

beforeEach(() => window.localStorage.clear());

describe("a job with nothing to build", () => {
  it("says why under Needs you and offers Close, naming its issues, and End job, not Merge or Stop", async () => {
    installFakeApi({ repos: [], jobs: [waiting], needsYou: [needs(waiting)] });
    open();
    const panel = await screen.findByRole("region", { name: "Needs you" });
    expect(panel).toHaveTextContent("merged by hand in #9");
    expect(within(panel).getByRole("button", { name: CLOSE })).toHaveTextContent("Close #11, #13");
    expect(within(panel).getByRole("button", { name: END })).toHaveTextContent("End job");
    const row = (await jobRows())[0]!;
    expect(within(row).getByText("nothing to build")).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: CLOSE })).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: END })).toBeInTheDocument();
    expect(within(row).queryByRole("button", { name: /^(Merge|Stop) / })).not.toBeInTheDocument();
  });

  it("Close sends the issues it named, and the job ends", async () => {
    const api = installFakeApi({ repos: [], jobs: [waiting], needsYou: [needs(waiting)] });
    open();
    const row = (await jobRows())[0]!;
    fireEvent.click(within(row).getByRole("button", { name: CLOSE }));
    expect(await within(row).findByText("stopped")).toBeInTheDocument();
    expect(within(row).getByText("closed #11 #13: merged by hand in #9")).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/close-built", token: FAKE_TOKEN, body: { id: "j1", numbers: [11, 13] } });
  });

  it("offers only End job when no issue is already built", async () => {
    const none = { ...waiting, built: undefined, waiting: "no ticket is ready" };
    const api = installFakeApi({ repos: [], jobs: [none], needsYou: [needs(none)] });
    open();
    const panel = await screen.findByRole("region", { name: "Needs you" });
    expect(within(panel).queryByRole("button", { name: /^Close / })).not.toBeInTheDocument();
    fireEvent.click(within(panel).getByRole("button", { name: END }));
    const row = (await jobRows())[0]!;
    expect(await within(row).findByText("stopped")).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/end-job", token: FAKE_TOKEN, body: { id: "j1" } });
  });

  it("shows what GitHub refused, and keeps both buttons", async () => {
    const refused = "closing #13: gh issue close: refused";
    const stuck = { ...waiting, error: refused };
    const api = installFakeApi({ repos: [], jobs: [stuck], needsYou: [needs(stuck, refused)] });
    api.closeBuiltRefusal = refusals.closeBuiltChanged;
    open();
    const panel = await screen.findByRole("region", { name: "Needs you" });
    expect(panel).toHaveTextContent(refused);
    fireEvent.click(within(panel).getByRole("button", { name: CLOSE }));
    expect(await screen.findByText(refusals.closeBuiltChanged.error)).toBeInTheDocument();
    expect(within(panel).getByRole("button", { name: CLOSE })).toBeEnabled();
    expect(within(panel).getByRole("button", { name: END })).toBeEnabled();
  });
});
