import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { Job } from "./api";
import { job, repo } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "./test/fakeTerminal";
import { refusals } from "./test/refusals";
import { screenWidth } from "./test/screen";
import { jobRows, showView } from "./test/views";

const working = job({ id: "j1", numbers: [3] });
const failed = job({ id: "j2", numbers: [5], status: "failed", error: "its session ended", canResume: true });
const stopped = job({ id: "j3", numbers: [7], status: "stopped", canResume: true });
const merged = job({ id: "j4", numbers: [9], status: "merged" });
const neverOpened = job({ id: "j5", numbers: [11], status: "failed", error: "sign-in check: signed out" });
const all = [working, failed, stopped, merged, neverOpened];

const resumeButtons = (within_: HTMLElement) =>
  within(within_)
    .queryAllByRole("button", { name: /^Resume widgets/ })
    .map((b) => b.getAttribute("aria-label"));

function open(jobs: Job[]) {
  const api = installFakeApi({ repos: [repo("acme/widgets")], jobs });
  render(<App />);
  return api;
}

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("resuming a failed or stopped job", () => {
  it("is offered in the Terminals view beside Dismiss, on the jobs the server says it applies to", async () => {
    open(all);
    await jobRows();
    const panel = await showView("Terminals");
    expect(resumeButtons(panel)).toEqual(["Resume widgets-spec-5", "Resume widgets-spec-7"]);
    const button = within(panel).getByRole("button", { name: "Resume widgets-spec-5" });
    expect(button.querySelector("svg.icon")).toBeInTheDocument();
    expect(button.nextElementSibling).toHaveAccessibleName("Dismiss widgets-spec-5");
  });

  it("is offered on a phone, in Finished and in Failed", async () => {
    screenWidth(390);
    open(all);
    const failedSection = await screen.findByRole("region", { name: "Failed" });
    expect(resumeButtons(failedSection)).toEqual(["Resume widgets-spec-5"]);
    fireEvent.click(screen.getByRole("tab", { name: /Windows/ }));
    const finished = await screen.findByRole("region", { name: "Finished" });
    expect(resumeButtons(finished)).toEqual(["Resume widgets-spec-5", "Resume widgets-spec-7"]);

    fireEvent.click(within(finished).getByRole("button", { name: "Resume widgets-spec-5" }));
    await waitFor(() => expect(screen.getByRole("list", { name: "Windows" })).toHaveTextContent("widgets-spec-5"));
    expect(within(finished).queryByText("widgets-spec-5")).not.toBeInTheDocument();
  });

  it("calls the API, and the job's window shows, in front", async () => {
    const api = open([failed, working]);
    await screen.findByRole("article", { name: working.name });
    const panel = await showView("Terminals");
    fireEvent.click(within(panel).getByRole("button", { name: "Resume widgets-spec-5" }));
    const win = await screen.findByRole("article", { name: failed.name });
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/resume", token: FAKE_TOKEN, body: { id: "j2" } });
    await waitFor(() => expect(Number(win.style.zIndex)).toBeGreaterThan(Number(screen.getByRole("article", { name: working.name }).style.zIndex)));
    expect(within(panel).queryByRole("button", { name: "Resume widgets-spec-5" })).not.toBeInTheDocument();
  });

  it("shows the window of a job that was minimized as it ended", async () => {
    const api = open([failed, working].map((j) => ({ ...j, status: "working", live: true, failed: false, canResume: false })));
    const win = await screen.findByRole("article", { name: failed.name });
    fireEvent.click(within(win).getByRole("button", { name: /^Minimize/ }));
    await waitFor(() => expect(screen.queryByRole("article", { name: failed.name })).not.toBeInTheDocument());
    api.state = { ...api.state, jobs: [failed, working] };
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Refresh from GitHub" })); // reads the state
    const panel = await showView("Terminals");
    fireEvent.click(await within(panel).findByRole("button", { name: "Resume widgets-spec-5" }));
    expect(await screen.findByRole("article", { name: failed.name })).toBeInTheDocument();
  });

  it("shows the window of a job whose terminal had ended", async () => {
    const running = [failed, working].map((j) => ({ ...j, status: "working", live: true, failed: false, canResume: false }));
    const api = open(running);
    await screen.findByRole("article", { name: failed.name });
    act(() => sockets.find((x) => x.job === "j2")!.socket.onclose?.({ code: 4000 }));
    await waitFor(() => expect(screen.queryByRole("article", { name: failed.name })).not.toBeInTheDocument());
    api.state = { ...api.state, jobs: [failed, working] };
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Refresh from GitHub" }));
    await within(await showView("Terminals")).findByRole("button", { name: "Resume widgets-spec-5" });
    api.state = { ...api.state, jobs: running }; // resumed on another device
    fireEvent.click(within(await showView("Repos")).getByRole("button", { name: "Refresh from GitHub" }));
    expect(await screen.findByRole("article", { name: failed.name })).toBeInTheDocument();
  });

  it("says why it was refused, and the job stays", async () => {
    const api = open([failed]);
    api.resumeRefusal = refusals.resumeIssueClosed;
    await jobRows();
    const panel = await showView("Terminals");
    await act(async () => fireEvent.click(within(panel).getByRole("button", { name: "Resume widgets-spec-5" })));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.resumeIssueClosed.error);
    expect(within(panel).getByRole("button", { name: "Resume widgets-spec-5" })).toBeEnabled();
  });
});
