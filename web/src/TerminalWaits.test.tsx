import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { BlankTerminal, NeedsYou } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { needsYouList, repoCard, showView } from "./test/views";
import { job, repo, terminal } from "./test/builders";

// A blank or triage Claude terminal with a prompt on its screen waits on you everywhere a job does.

const note = "Trusting it covers the whole repository.";
const idle = terminal({ id: "t7", kind: "claude", issue: 9 });
const triage: BlankTerminal = { ...idle, waiting: "a question on its screen", waitKind: "screen", waitSince: "2026-12-17T12:01:00Z" };
const plain = terminal({ id: "t8", kind: "claude", worker: "mini", waiting: "the folder-trust check", waitKind: "trust" });
const waits = (t: BlankTerminal, more: Partial<NeedsYou> = {}): NeedsYou => ({ terminal: t.id, name: t.name, repo: t.repo, why: t.waiting!, waitKind: t.waitKind, ...more });
const waitingJob = job({ id: "j1", numbers: [3], status: "needs-you", waitsOnYou: true });
const jobWaits: NeedsYou = { job: "j1", name: waitingJob.name, repo: waitingJob.repo, why: "a prompt on its screen" };

const widgets = (needsYou: boolean) => repo("acme/widgets", { triage: [{ number: 9, title: "Crash on save", terminal: "t7", needsYou }] });

// open renders the console at route, as a notification's click or tap opens it.
function open(route = "") {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route ? `&${route}` : ""}`);
  return render(<App />);
}

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("a Claude terminal waiting on you", () => {
  it("is in Needs you with the jobs, in the server's order, with its issue, why, note and Show window", async () => {
    // a window that doesn't wait, last by name, opens in front, so the triage terminal has Show window
    const inFront = job({ id: "j9", repo: "acme/zebra" });
    installFakeApi({ repos: [], jobs: [waitingJob, inFront], terminals: [triage, plain], needsYou: [waits(triage), jobWaits, waits(plain, { note })] });
    open();
    const panel = await needsYouList();
    const rows = within(panel).getAllByRole("listitem");
    expect(rows).toHaveLength(3);
    expect(rows[0]).toHaveTextContent(/widgets-triage-9.*#9.*acme\/widgets.*a question on its screen/);
    expect(within(rows[0]!).getByRole("link", { name: "#9" })).toHaveAttribute("href", "https://github.com/acme/widgets/issues/9");
    expect(rows[1]).toHaveTextContent(jobWaits.name);
    expect(rows[2]).toHaveTextContent(/widgets-claude-t8.*the folder-trust check.*whole repository/);
    expect(within(rows[2]!).queryByRole("link")).not.toBeInTheDocument();

    const win = await screen.findByRole("article", { name: "widgets-triage-9" });
    fireEvent.click(within(rows[0]!).getByRole("button", { name: "Show window widgets-triage-9" }));
    await waitFor(() => expect(win).toContainElement(document.activeElement as HTMLElement));
  });

  it("marks its window, its taskbar button, its Terminals and Triage rows, the Overview button and the tab's icon, and flashes as it starts", async () => {
    const api = installFakeApi({ repos: [widgets(false)], jobs: [], terminals: [idle] });
    open();
    const win = await screen.findByRole("article", { name: "widgets-triage-9" });
    const bar = screen.getByRole("toolbar", { name: "Windows" });
    const overview = screen.getByRole("button", { name: "Overview" });
    const icon = () => document.querySelector<HTMLLinkElement>('link[rel="icon"]')!.href;
    const plainIcon = icon();
    expect(win.querySelector("[data-badge]")).toBeNull();
    expect(within(win).queryByText("needs you")).not.toBeInTheDocument();
    expect(within(overview).queryByRole("img", { name: "Needs you" })).not.toBeInTheDocument();
    fireEvent.click(within(await repoCard("acme/widgets")).getByRole("button", { name: "Triage (1)" }));
    const row = within(screen.getByRole("list", { name: "Triage" })).getByRole("listitem");
    expect(row).not.toHaveTextContent("needs you");

    api.state = { ...api.state, repos: [widgets(true)], terminals: [triage], needsYou: [waits(triage)] };
    fireEvent.click(screen.getByRole("checkbox", { name: "Auto" })); // reads the state again
    await waitFor(() => expect(win).toHaveAttribute("data-flash"));
    expect(win.querySelector("[data-badge]")).not.toBeNull();
    expect(within(win).getByText("needs you")).toHaveAttribute("data-status", "needs-you");
    expect(within(bar).getByRole("button", { name: "widgets-triage-9, needs you" })).toHaveAttribute("data-flash");
    expect(within(overview).getByRole("img", { name: "Needs you" })).toBeInTheDocument();
    expect(overview).toHaveAccessibleDescription("a terminal needs you");
    expect(screen.getByRole("button", { name: "Terminals" })).toHaveAccessibleDescription("1 running");
    expect(icon()).not.toBe(plainIcon);
    const waiting = within(screen.getByRole("list", { name: "Triage" })).getByRole("listitem");
    expect(waiting).toHaveTextContent("needs you");
    expect(within(waiting).getByRole("button", { name: "Open its terminal #9" })).toBeInTheDocument();
    await showView("Terminals");
    expect(within(screen.getByRole("list", { name: "Terminals" })).getByText("needs you")).toHaveAttribute("data-status", "needs-you");
  });

  it("is first in a phone's Windows list, with why and its issue, and in the Overview tab's badge, and opens at a tap", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [job({ id: "j2", numbers: [2] })], terminals: [plain], needsYou: [waits(plain, { note })] });
    open();
    await screen.findByRole("tab", { name: "Overview, 1 needs you" });
    fireEvent.click(screen.getByRole("tab", { name: "Windows" }));
    const rows = within(await screen.findByRole("list", { name: "Windows" })).getAllByRole("button");
    expect(rows[0]).toHaveTextContent(/widgets-claude-t8.*on mini.*the folder-trust check.*whole repository.*needs you/);
    expect(rows[0]).toHaveAttribute("data-attention", "true");
    expect(rows[1]).not.toHaveAttribute("data-attention");
    fireEvent.click(rows[0]!);
    await waitFor(() => expect(screen.getByRole("article", { name: /^widgets-claude-t8/ })).toHaveAttribute("data-full", "true"));
  });

  it("keeps its phone row, with its issue link, after its window ended, and a tap opens it again", async () => {
    screenWidth(390);
    installFakeApi({ repos: [], jobs: [], terminals: [triage], needsYou: [waits(triage)] });
    open("/job/term%3At7");
    await screen.findByRole("article", { name: "widgets-triage-9" });
    await waitFor(() => expect(sockets).toHaveLength(1));
    act(() => sockets[0]!.socket.onclose?.({ code: 4000 }));
    const list = await screen.findByRole("list", { name: "Windows" });
    const row = within(list).getByRole("listitem");
    expect(row).toHaveTextContent(/widgets-triage-9.*a question on its screen/);
    expect(within(row).getByRole("link", { name: "#9" })).toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button"));
    await waitFor(() => expect(screen.getByRole("article", { name: "widgets-triage-9" })).toHaveAttribute("data-full", "true"));
  });

  it.each([
    ["on the desktop", 1200],
    ["on a phone", 390],
  ])("opens full window at its notification's address %s", async (_where, width) => {
    screenWidth(width);
    installFakeApi({ repos: [], jobs: [waitingJob], terminals: [triage], needsYou: [waits(triage)] });
    // notify.Target's route for a terminal (TestClickURL, TestTargetPath)
    open("/job/term%3At7");
    const win = await screen.findByRole("article", { name: "widgets-triage-9" });
    await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    expect(window.location.hash).toBe("#/job/term%3At7");
  });
});
