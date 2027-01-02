import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import type { Machine } from "./api";
import { remote, repo, state } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { repoCard, showView } from "./test/views";

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

describe("the slow Mac banner", () => {
  const banner = "This Mac is slow. Running jobs carry on; Code Factory checks them less often.";

  it("shows once while the Mac is slow", async () => {
    installFakeApi(state({ repos: [repo("acme/widgets"), repo("acme/gadgets")], macSlow: true }));
    openLink();
    render(<App />);
    expect(await within(screen.getByRole("banner")).findByText(banner)).toBeVisible();
    expect(screen.getAllByText(/is slow/)).toHaveLength(1);
  });

  it("says the Mac on a remote device", async () => {
    installFakeApi(state({ macSlow: true, remote: remote({ level: "LAN", remote: true }) }));
    openLink();
    render(<App />);
    expect(await screen.findByText("The Mac is slow. Running jobs carry on; Code Factory checks them less often.")).toBeVisible();
    expect(screen.queryByText(/This Mac is slow/)).not.toBeInTheDocument();
  });

  it("says that Auto starts nothing new on it, in no line of its own", async () => {
    const api = installFakeApi(state({ repos: [repo("acme/widgets", { auto: true })], macSlow: true, autoHeld: true }));
    openLink();
    const { unmount } = render(<App />);
    expect(await within(screen.getByRole("banner")).findByText(`${banner} Auto starts nothing new here.`)).toBeVisible();
    expect(screen.getAllByText(/is slow/)).toHaveLength(1);
    expect(screen.queryByText(/Auto paused|Auto places/)).not.toBeInTheDocument();
    unmount();
    api.state = { ...api.state, remote: remote({ level: "LAN", remote: true }) };
    render(<App />);
    expect(await screen.findByText("The Mac is slow. Running jobs carry on; Code Factory checks them less often. Auto starts nothing new there.")).toBeVisible();
  });

  it("leaves Auto out when it wouldn't use the Mac anyway", async () => {
    installFakeApi(state({ repos: [repo("acme/widgets", { auto: true, autoRunsOn: ["my-workers"] }), repo("acme/gadgets")], macSlow: true }));
    openLink();
    render(<App />);
    expect(await screen.findByText(banner)).toBeVisible();
  });

  it("doesn't send jobs to other machines when the workers are memory-paused", async () => {
    installFakeApi(state({ repos: [repo("acme/widgets", { auto: true })], macSlow: true, autoHeld: true, memoryPausedOn: ["mini"] }));
    openLink();
    render(<App />);
    expect(await screen.findByText("Auto places nothing new on mini: its memory pressure is critical. Running jobs carry on.")).toBeVisible();
  });

  it("is why the repo's card passes the Mac over", async () => {
    const machines: Machine[] = [
      { worker: "", kind: "mac", sessionsAtOnce: 0, slotsHeld: 0, why: "it is slow" },
      { worker: "mini", kind: "my-workers", sessionsAtOnce: 1, slotsHeld: 1, why: "its 1 session at once is in use" },
    ];
    installFakeApi(state({ repos: [repo("acme/widgets", { auto: true, autoRunsOn: ["my-workers", "mac"], machines })], macSlow: true }));
    openLink();
    render(<App />);
    await showView("Repos");
    expect(screen.getByText(/no machine can take one \(mini: its 1 session at once is in use; The Mac: it is slow\)/)).toBeVisible();
  });

  it("leaves a memory pause its own line", async () => {
    installFakeApi(state({ macSlow: true, autoHeld: true, memoryPausedOn: [""] }));
    openLink();
    render(<App />);
    expect(await screen.findByText(banner)).toBeVisible();
    expect(screen.getByText("Auto paused: the Mac's memory pressure is critical. Running jobs carry on.")).toBeVisible();
  });

  it("is gone while the Mac keeps up", async () => {
    installFakeApi(state({ repos: [repo("acme/widgets")] }));
    openLink();
    render(<App />);
    expect(await repoCard("acme/widgets")).toBeInTheDocument();
    expect(screen.queryByText(/is slow/)).not.toBeInTheDocument();
  });
});
