import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import { remote, repo, state } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

describe("the slow Mac banner", () => {
  const banner = "This Mac is slow. Running jobs carry on.";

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
    expect(await screen.findByText("The Mac is slow. Running jobs carry on.")).toBeVisible();
    expect(screen.queryByText(/This Mac is slow/)).not.toBeInTheDocument();
  });

  it("leaves a memory pause its own line", async () => {
    installFakeApi(state({ macSlow: true, memoryPaused: true, memoryPausedOn: [""] }));
    openLink();
    render(<App />);
    expect(await screen.findByText(banner)).toBeVisible();
    expect(screen.getByText("Auto paused: the Mac's memory pressure is critical. Running jobs carry on.")).toBeVisible();
  });

  it("is gone while the Mac keeps up", async () => {
    installFakeApi(state({ repos: [repo("acme/widgets")] }));
    openLink();
    render(<App />);
    expect(await screen.findByRole("region", { name: "acme/widgets" })).toBeInTheDocument();
    expect(screen.queryByText(/is slow/)).not.toBeInTheDocument();
  });
});
