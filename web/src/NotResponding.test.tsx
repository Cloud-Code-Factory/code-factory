import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import { job, terminal } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { showView } from "./test/views";

// The mark on a job or terminal whose screen can't be read, with when it last was, beside its last known status.

const at = new Date(2026, 11, 17, 15, 40, 5); // the page's own time zone
const notResponding = { lastRead: at.toISOString() };
const MARK = /Not responding, last read 3:40:05\sPM/;

const slow = job({ id: "j1", notResponding });
const fine = job({ id: "j2" });
const claude = terminal({ id: "t1", kind: "claude", name: "widgets-claude-1", notResponding });

const heading = async (name: string) => (await screen.findByRole("article", { name })).querySelector("header")!;

function open(state: Parameters<typeof installFakeApi>[0]) {
  const api = installFakeApi(state);
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return api;
}

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("a job or terminal that isn't responding", () => {
  it("says so in its title bar, beside its status, and goes back to normal by itself", async () => {
    const api = open({ repos: [], jobs: [slow, fine], terminals: [claude] });
    expect(await heading("widgets-spec-1")).toHaveTextContent(MARK);
    expect((await heading("widgets-spec-1")).querySelector("[data-status]")).toHaveTextContent("working");
    expect(await heading("widgets-claude-1")).toHaveTextContent(MARK);
    expect(await heading("widgets-spec-2")).not.toHaveTextContent(/not responding/i);

    api.state = { ...api.state, jobs: [{ ...slow, notResponding: undefined }, fine], terminals: [{ ...claude, notResponding: undefined }] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" })); // reads the state again
    await waitFor(() => expect(screen.queryByText(/not responding/i)).not.toBeInTheDocument());
  });

  it("says so in the Terminals view", async () => {
    open({ repos: [], jobs: [slow, fine], terminals: [claude] });
    const view = await showView("Terminals");
    const jobs = within(await within(view).findByRole("list", { name: "Jobs" })).getAllByRole("listitem");
    expect(jobs[0]).toHaveTextContent("working");
    expect(jobs[0]).toHaveTextContent(MARK);
    expect(jobs[1]).not.toHaveTextContent(/not responding/i);
    expect(within(view).getByRole("list", { name: "Terminals" })).toHaveTextContent(MARK);
  });

  it("says when its screen hasn't been read yet", async () => {
    open({ repos: [], jobs: [job({ id: "j1", notResponding: {} })] });
    expect(await heading("widgets-spec-1")).toHaveTextContent("Not responding, not read yet");
  });

  it("says so on a phone, in Overview and in the Windows list", async () => {
    screenWidth(390);
    const asks = job({ id: "j3", status: "needs-you", waitsOnYou: true, notResponding });
    const waits = { ...claude, waiting: "a prompt on its screen", waitKind: "screen" };
    open({
      repos: [],
      jobs: [slow, asks],
      terminals: [waits],
      needsYou: [
        { job: "j3", name: asks.name, repo: asks.repo, why: "asks a question" },
        { terminal: "t1", name: waits.name, repo: waits.repo, why: waits.waiting },
      ],
    });
    const running = within(await screen.findByRole("region", { name: "Running now" })).getByRole("listitem");
    expect(running).toHaveTextContent("working");
    expect(running).toHaveTextContent(MARK);
    for (const row of within(screen.getByRole("region", { name: "Needs you" })).getAllByRole("listitem")) expect(row).toHaveTextContent(MARK);

    fireEvent.click(screen.getByRole("tab", { name: /^Windows/ }));
    const rows = within(await screen.findByRole("list", { name: "Windows" })).getAllByRole("listitem");
    expect(rows).toHaveLength(3);
    for (const row of rows) expect(row).toHaveTextContent(MARK);
  });
});
