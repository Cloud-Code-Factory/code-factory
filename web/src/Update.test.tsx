import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { VersionInfo } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repo } from "./test/builders";

const reloadPage = vi.fn();
vi.mock("./reload", () => ({ reloadPage: () => reloadPage() }));

const widgets = repo("acme/widgets", { folder: "/repos/widgets" });

function info(over: Partial<VersionInfo> = {}): VersionInfo {
  return {
    current: "v0.1.0",
    latest: "v0.2.0",
    url: "https://codefactory.cloud/docs/release-notes/#v0.2.0",
    newer: true,
    updatable: false,
    command: "brew upgrade --cask cloud-code-factory/tap/code-factory",
    upgrade: { state: "idle" },
    ...over,
  };
}

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  reloadPage.mockClear();
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

async function banner() {
  return screen.findByRole("note", { name: "Update" });
}

describe("the update banner", () => {
  it("says a newer release is out, with its notes and the command, when the install can't upgrade from here", async () => {
    installFakeApi({ repos: [widgets], update: info() });
    render(<App />);
    const b = await banner();
    expect(b).toHaveTextContent("Code Factory v0.2.0 is available (you have v0.1.0)");
    expect(within(b).getByRole("link", { name: "Release notes" })).toHaveAttribute(
      "href",
      "https://codefactory.cloud/docs/release-notes/#v0.2.0",
    );
    expect(within(b).getByText("brew upgrade --cask cloud-code-factory/tap/code-factory")).toBeInTheDocument();
    expect(within(b).queryByRole("button", { name: "Update" })).not.toBeInTheDocument();
  });

  it("isn't shown at the latest release", async () => {
    installFakeApi({ repos: [widgets], update: info({ current: "v0.2.0", newer: false }) });
    render(<App />);
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(screen.queryByRole("note", { name: "Update" })).not.toBeInTheDocument();
  });

  it("isn't shown for a dev build, which never checks", async () => {
    installFakeApi({ repos: [widgets], update: info({ current: "dev", latest: undefined, url: undefined, newer: false }) });
    render(<App />);
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(screen.queryByRole("note", { name: "Update" })).not.toBeInTheDocument();
  });

  it("offers Update on a cask install, and shows it running", async () => {
    const api = installFakeApi({ repos: [widgets], update: info({ updatable: true }) });
    render(<App />);
    const b = await banner();
    fireEvent.click(within(b).getByRole("button", { name: "Update" }));
    await waitFor(() => expect(api.calls.some((c) => c.method === "POST" && c.path === "/api/update")).toBe(true));
    expect(await within(b).findByRole("button", { name: "Updating…" })).toBeDisabled();
  });

  // The button is the console's primary one (accent fill, accent text), which each theme sets, so it reads in dark
  // mode too.
  it("makes Update the primary button", async () => {
    installFakeApi({ repos: [widgets], update: info({ updatable: true }) });
    render(<App />);
    expect(within(await banner()).getByRole("button", { name: "Update" })).toHaveClass("primary");
  });

  it("makes Try again the primary button", async () => {
    installFakeApi({
      repos: [widgets],
      update: info({ updatable: true, upgrade: { state: "failed", output: "Error: Download failed" } }),
    });
    render(<App />);
    expect(within(await banner()).getByRole("button", { name: "Try again" })).toHaveClass("primary");
  });

  it("shows brew's output when the upgrade fails, and offers it again", async () => {
    installFakeApi({
      repos: [widgets],
      update: info({ updatable: true, upgrade: { state: "failed", output: "Error: Download failed" } }),
    });
    render(<App />);
    const b = await banner();
    expect(b).toHaveTextContent("The update failed");
    expect(within(b).getByText("Error: Download failed")).toBeInTheDocument();
    expect(within(b).getByRole("button", { name: "Try again" })).toBeEnabled();
  });

  it("says on another device that the upgrade failed, without brew's output", async () => {
    installFakeApi({ repos: [widgets], update: info({ updatable: false, upgrade: { state: "failed" } }) });
    render(<App />);
    const b = await banner();
    expect(b).toHaveTextContent("The update failed; Code Factory carries on with this version. The Mac's console says why.");
    expect(b).not.toHaveTextContent("Brew said");
  });

  it("says it's restarting, keeps the console while the server is away, and reloads once it's back", async () => {
    const api = installFakeApi({ repos: [widgets], update: info({ updatable: true, upgrade: { state: "restarting" } }) });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    render(<App />);
    const b = await banner();
    expect(b).toHaveTextContent("Updated: Code Factory is restarting");
    // The server is away: the console stays, still saying it's restarting.
    api.fail = { status: 502, error: "connection refused" };
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(screen.queryByText("connection refused")).not.toBeInTheDocument();
    expect(screen.getByRole("note", { name: "Update" })).toHaveTextContent("restarting");
    expect(reloadPage).not.toHaveBeenCalled();
    // Back, on the new version: the page loads again, for the new version's page.
    api.fail = undefined;
    api.state = { ...api.state, version: "v0.2.0", update: info({ current: "v0.2.0", newer: false }) };
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await waitFor(() => expect(reloadPage).toHaveBeenCalledTimes(1));
  });

  it("reloads after the restart even when no poll saw it restarting", async () => {
    const api = installFakeApi({ repos: [widgets], update: info({ updatable: true, upgrade: { state: "running" } }) });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    render(<App />);
    await banner();
    api.fail = { status: 502, error: "connection refused" };
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(screen.queryByText("connection refused")).not.toBeInTheDocument();
    api.fail = undefined;
    api.state = { ...api.state, version: "v0.2.0", update: info({ current: "v0.2.0", newer: false }) };
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await waitFor(() => expect(reloadPage).toHaveBeenCalledTimes(1));
  });

  it("says it can't reach Code Factory when it stays away after a restart, and still reloads once it's back", async () => {
    const api = installFakeApi({ repos: [widgets], update: info({ updatable: true, upgrade: { state: "restarting" } }) });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    render(<App />);
    await banner();
    api.fail = { status: 502, error: "connection refused" };
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    expect(screen.queryByText(/connection refused/)).not.toBeInTheDocument();
    // Gone for minutes: the restart didn't come back, and the page says so.
    await act(() => vi.advanceTimersByTimeAsync(90_000));
    expect(await screen.findByText(/connection refused/)).toBeInTheDocument();
    expect(reloadPage).not.toHaveBeenCalled();
    api.fail = undefined;
    api.state = { ...api.state, version: "v0.2.0", update: info({ current: "v0.2.0", newer: false }) };
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await waitFor(() => expect(reloadPage).toHaveBeenCalledTimes(1));
  });

  it("doesn't reload when the upgrade fails", async () => {
    const api = installFakeApi({ repos: [widgets], update: info({ updatable: true, upgrade: { state: "running" } }) });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    render(<App />);
    await banner();
    api.state = { ...api.state, update: info({ updatable: true, upgrade: { state: "failed", output: "Error: boom" } }) };
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(await screen.findByText("Error: boom")).toBeInTheDocument();
    expect(reloadPage).not.toHaveBeenCalled();
  });
});
