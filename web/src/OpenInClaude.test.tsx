import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { job, terminal } from "./test/builders";

// Open in Claude: every Claude window's title bar links to its Remote Control session in the Claude app, as
// the server finds it (GET /api/remote-control); a shell has no link.

const working = job({ id: "j1", numbers: [3] });
const claude = terminal({ id: "t1", kind: "claude" });
const shell = terminal({ id: "t2" });

function openLink(route = "") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route ? `&${route}` : ""}`);
}

const titleBar = async (name: string) => within((await screen.findByRole("article", { name })).querySelector("header")!);

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("Open in Claude", () => {
  it("links a job's window and a Claude terminal's to their Remote Control sessions, and a shell's to nothing", async () => {
    const api = installFakeApi({ repos: [], jobs: [working], terminals: [claude, shell] });
    api.remoteControl = { "job:j1": "https://claude.ai/code/session_01job", "terminal:t1": "https://claude.ai/code/session_01term" };
    openLink();
    render(<App />);

    const jobLink = (await titleBar(working.name)).getByRole("link", { name: `Open ${working.name} in Claude` });
    await waitFor(() => expect(jobLink).toHaveAttribute("href", "https://claude.ai/code/session_01job"));
    expect(jobLink).toHaveAttribute("target", "_blank");
    expect(jobLink).toHaveTextContent("Open in Claude");

    const termLink = (await titleBar(claude.name)).getByRole("link", { name: `Open ${claude.name} in Claude` });
    await waitFor(() => expect(termLink).toHaveAttribute("href", "https://claude.ai/code/session_01term"));

    expect((await titleBar(shell.name)).queryByRole("link", { name: /in Claude/ })).not.toBeInTheDocument();
    expect(api.calls.some((c) => c.path === "/api/remote-control")).toBe(true);
  });

  it("links to the session list while the session can't be found", async () => {
    installFakeApi({ repos: [], jobs: [working] });
    openLink();
    render(<App />);
    const link = (await titleBar(working.name)).getByRole("link", { name: `Open ${working.name} in Claude` });
    expect(link).toHaveAttribute("href", "https://claude.ai/code");
  });

  it("sits with the window's actions in the full-screen bar on a phone", async () => {
    screenWidth(390);
    const api = installFakeApi({ repos: [], jobs: [working] });
    api.remoteControl = { "job:j1": "https://claude.ai/code/session_01job" };
    openLink();
    render(<App />);
    fireEvent.click(await screen.findByRole("tab", { name: /^Windows/ }));
    fireEvent.click(within(await screen.findByRole("list", { name: "Windows" })).getAllByRole("button")[0]!);
    const win = await screen.findByRole("article", { name: working.name });
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    const link = within(win.querySelector("header")!).getByRole("link", { name: `Open ${working.name} in Claude` });
    await waitFor(() => expect(link).toHaveAttribute("href", "https://claude.ai/code/session_01job"));
  });
});
