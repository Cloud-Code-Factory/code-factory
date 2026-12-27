import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";
import type { VersionInfo } from "./api";
import { App } from "./App";
import { repo, terminal } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, type HeldRead, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { refusals } from "./test/refusals";
import { screenWidth } from "./test/screen";
import { showView } from "./test/views";

const reloadPage = vi.fn();
vi.mock("./reload", () => ({ reloadPage: () => reloadPage() }));

const widgets = repo("acme/widgets", { folder: "/repos/widgets" });
const lost = { status: 502, error: "the connection was lost" };

beforeEach(() => {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  resetTerminals();
  sizeTheDesk(1200, 800);
  reloadPage.mockClear();
  vi.useFakeTimers({ shouldAdvanceTime: true });
});
afterEach(() => vi.useRealTimers());

// open shows the console, its first read answered, and returns acme/widgets' panel.
async function open(): Promise<HTMLElement> {
  render(<App />);
  return screen.findByRole("region", { name: "acme/widgets" });
}

// tick lets the next of the reads every five seconds be made, and answered unless it is held.
const tick = () => act(() => vi.advanceTimersByTimeAsync(5000));

// readHeld holds the next of those reads, and returns once the page has made it.
async function readHeld(api: FakeApi): Promise<HeldRead> {
  const read = api.holdNextRead();
  await tick();
  expect(read.asked).toBe(true);
  return read;
}

// arrives lets a held read's answer reach the page.
const arrives = (answer: () => void) =>
  act(async () => {
    answer();
    await vi.advanceTimersByTimeAsync(0);
  });

const stateReads = (api: FakeApi) => api.calls.filter((c) => c.method === "GET" && c.path === "/api/state").length;
const auto = (panel: HTMLElement) => within(panel).getByRole("checkbox", { name: "Auto" });

describe("the console's reads on a slow connection", () => {
  it("keeps Auto on when an answer from before the click arrives", async () => {
    const api = installFakeApi({ repos: [widgets] });
    const panel = await open();
    const old = await readHeld(api);
    fireEvent.click(auto(panel));
    await waitFor(() => expect(auto(panel)).toBeChecked());
    await arrives(old.answer);
    expect(auto(panel)).toBeChecked();
  });

  it("keeps the console when a read from before a good one fails", async () => {
    const api = installFakeApi({ repos: [widgets] });
    const panel = await open();
    const old = await readHeld(api);
    await tick();
    await arrives(() => old.fail(lost));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(panel).toBeInTheDocument();
  });

  it("shows a slow answer though a later read is on its way", async () => {
    const api = installFakeApi({ repos: [widgets] });
    const panel = await open();
    api.state = { ...api.state, repos: [{ ...widgets, auto: true }] };
    const slow = await readHeld(api);
    const later = await readHeld(api);
    expect(auto(panel)).not.toBeChecked();
    await arrives(slow.answer);
    expect(auto(panel)).toBeChecked();
    await arrives(later.answer);
    expect(auto(panel)).toBeChecked();
  });

  it("doesn't ask to sign in for an old answer once a newer read worked, and does for the newest", async () => {
    const api = installFakeApi({ repos: [widgets] });
    const panel = await open();
    const noToken = { status: 401, error: "no passkey session, or it ended", signIn: "/login" };
    const old = await readHeld(api);
    await tick();
    await arrives(() => old.fail(noToken));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(panel).toBeInTheDocument();

    const newest = await readHeld(api);
    await arrives(() => newest.fail(noToken));
    expect(screen.getByRole("alert")).toHaveTextContent("Your passkey session ended.");
    expect(screen.getByRole("link", { name: "Sign in with your passkey" })).toHaveAttribute("href", "/login");
  });
});

describe("an old answer during an update's restart", () => {
  const update = (over: Partial<VersionInfo>): VersionInfo => ({
    current: "v0.1.0",
    latest: "v0.2.0",
    newer: true,
    updatable: true,
    command: "",
    upgrade: { state: "idle" },
    ...over,
  });
  const updated = update({ current: "v0.2.0", newer: false });

  // startUpdate clicks the banner's button, with a read from before the click still on its way.
  async function startUpdate(api: FakeApi, button: string): Promise<HeldRead> {
    await open();
    const old = await readHeld(api);
    fireEvent.click(screen.getByRole("button", { name: button }));
    await screen.findByRole("button", { name: "Updating…" });
    return old;
  }

  it("doesn't load the page again before Code Factory is back", async () => {
    const api = installFakeApi({ repos: [widgets], update: update({}) });
    const old = await startUpdate(api, "Update");
    api.fail = lost; // it is away
    await tick();
    await arrives(old.answer);
    expect(reloadPage).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Updating…" })).toBeInTheDocument();

    api.fail = undefined;
    api.state = { ...api.state, update: updated };
    await tick();
    expect(reloadPage).toHaveBeenCalledTimes(1);
  });

  it("doesn't stop the page from loading again once Code Factory is back", async () => {
    const api = installFakeApi({ repos: [widgets], update: update({ upgrade: { state: "failed" } }) });
    const old = await startUpdate(api, "Try again");
    await arrives(old.answer); // it says the update before this one failed
    expect(screen.getByRole("button", { name: "Updating…" })).toBeInTheDocument();

    api.state = { ...api.state, update: updated };
    await tick();
    expect(reloadPage).toHaveBeenCalledTimes(1);
  });
});

describe("a refusal", () => {
  it("of a button stays at the top of the page through later reads, until something else is done there", async () => {
    const api = installFakeApi({ repos: [widgets] });
    api.terminalRefusal = refusals.terminalFolderMissing;
    const panel = await open();
    const before = stateReads(api);
    fireEvent.click(within(panel).getByRole("button", { name: "Open a shell in acme/widgets" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.terminalFolderMissing.error);
    await waitFor(() => expect(stateReads(api)).toBe(before + 1)); // read again, though it was refused
    await tick();
    await tick();
    expect(screen.getByRole("alert")).toHaveTextContent(refusals.terminalFolderMissing.error);

    fireEvent.click(auto(panel));
    await waitFor(() => expect(auto(panel)).toBeChecked());
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("of a form shows in the form, and not at the top of the page", async () => {
    const api = installFakeApi({ repos: [widgets] });
    api.addRepoRefusal = refusals.addRepoNotACheckout;
    await open();
    fireEvent.click(screen.getByRole("button", { name: "Add repo" }));
    const dialog = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.change(within(dialog).getByLabelText("Folder"), { target: { value: "/tmp/not-a-repo" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add" }));
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(refusals.addRepoNotACheckout.error);
    expect(screen.getAllByRole("alert")).toHaveLength(1); // the form's
  });
});

describe("opening a terminal", () => {
  const busy = repo("acme/widgets", {
    folder: "/repos/widgets",
    triage: [{ number: 9, title: "Crash on save" }],
    pullRequests: [{ number: 52, title: "Fix it", author: "sam", branch: "fix" }],
  });
  // each way to open one: its button, and the section that has it
  const ways = [
    { button: "Open a shell in acme/widgets" },
    { section: /^Triage/, button: "Start triage #9" },
    { section: /^Open pull requests/, button: "Review #52" },
  ];

  function click(panel: HTMLElement, { section, button }: (typeof ways)[number]) {
    if (section) fireEvent.click(within(panel).getByRole("button", { name: section }));
    fireEvent.click(within(panel).getByRole("button", { name: button }));
  }

  it.each(ways)("reads the state once, then shows its window in front with the keyboard: $button", async (way) => {
    const other = terminal({ id: "t1" });
    const api = installFakeApi({ repos: [busy], terminals: [other] });
    const panel = await open();
    const before = stateReads(api);
    const read = api.holdNextRead();
    click(panel, way);
    await waitFor(() => expect(read.asked).toBe(true));
    const { name } = api.state.terminals[1]!;
    expect(screen.queryByRole("article", { name })).not.toBeInTheDocument(); // not before that read ended
    await arrives(read.answer);
    const win = screen.getByRole("article", { name });
    await waitFor(() => expect(win.querySelector("textarea")).toHaveFocus());
    const z = (w: HTMLElement) => Number(w.style.zIndex);
    expect(z(win)).toBeGreaterThan(z(screen.getByRole("article", { name: other.name })));
    expect(stateReads(api)).toBe(before + 1);
  });

  it("leaves the keyboard on a phone, where the window shows full screen", async () => {
    screenWidth(390);
    const api = installFakeApi({ repos: [busy] });
    render(<App />);
    fireEvent.click(await screen.findByRole("tab", { name: "Repos" }));
    click(await screen.findByRole("region", { name: "acme/widgets" }), ways[0]!);
    const win = await screen.findByRole("article", { name: /widgets/ });
    expect(api.state.terminals).toHaveLength(1);
    await tick();
    expect(win.querySelector("textarea")).not.toHaveFocus();
  });

  it.each(ways)("says why it was refused, and shows no window: $button", async (way) => {
    const api = installFakeApi({ repos: [busy] });
    api.terminalRefusal = refusals.terminalFolderMissing;
    const panel = await open();
    click(panel, way);
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.terminalFolderMissing.error);
    await tick();
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    expect(await showView("Terminals")).toHaveTextContent("Nothing is running.");
  });
});
