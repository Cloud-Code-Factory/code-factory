import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { remote as remoteOf, state } from "./test/builders";

const noRepos = state({ accounts: [] });
const alice = { login: "alice", id: 1234, relay: true, relayHostname: "alice.relay.example", workers: true, workerLimit: 3 };

beforeEach(() => window.localStorage.clear());

// openCloudSettings opens Settings at Remote access, where the Code Factory Cloud section is.
async function openCloudSettings() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  return within(dialog).findByRole("region", { name: "Code Factory Cloud" });
}

const poll = () => act(() => new Promise((r) => setTimeout(r, 1100)));

describe("Code Factory Cloud settings", () => {
  it("signs in: shows GitHub's code, opens its page, then the account once signed in", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const api = installFakeApi(noRepos);
    const section = await openCloudSettings();
    expect(within(section).queryByText(/alice/)).not.toBeInTheDocument();
    fireEvent.click(await within(section).findByRole("button", { name: "Sign in" }));
    expect(await within(section).findByText("WDJB-MJHT")).toBeInTheDocument();
    expect(within(section).getByRole("link", { name: "https://github.com/login/device" })).toHaveAttribute("href", "https://github.com/login/device");
    expect(open).toHaveBeenCalledWith("https://github.com/login/device", "_blank", "noopener");
    expect(api.calls.some((c) => c.method === "POST" && c.path === "/api/cloud/sign-in")).toBe(true);

    // The operator enters the code on GitHub: signed in.
    api.cloud = { signedIn: true, account: alice, accountPage: api.cloud.accountPage };
    await poll();
    expect(await within(section).findByText("alice")).toBeInTheDocument();
    expect(section).toHaveTextContent("Includes the relay, at alice.relay.example");
    expect(section).toHaveTextContent("Includes cloud workers, up to 3 at once");
    expect(within(section).getByRole("link", { name: "Your account" })).toHaveAttribute("href", "https://cloud.example.net/account");
    expect(within(section).getByRole("button", { name: "Sign out" })).toBeInTheDocument();
    expect(within(section).queryByText("WDJB-MJHT")).not.toBeInTheDocument();
    open.mockRestore();
  });

  it("says when the sign-in was denied, and offers it again", async () => {
    vi.spyOn(window, "open").mockReturnValue(null);
    const api = installFakeApi(noRepos);
    const section = await openCloudSettings();
    fireEvent.click(await within(section).findByRole("button", { name: "Sign in" }));
    await within(section).findByText("WDJB-MJHT");
    api.cloud = { signedIn: false, accountPage: api.cloud.accountPage, signIn: { state: "denied", error: "The sign-in to Code Factory Cloud was denied on GitHub." } };
    await poll();
    expect(await within(section).findByRole("alert")).toHaveTextContent("denied on GitHub");
    expect(within(section).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(within(section).queryByText("WDJB-MJHT")).not.toBeInTheDocument();
  });

  it("shows a signed-in account without the relay, and signs out", async () => {
    const api = installFakeApi(noRepos);
    api.cloud = { signedIn: true, account: { login: "bob", id: 2, relay: false, workers: false, workerLimit: 0 }, accountPage: "https://cloud.example.net/account" };
    const section = await openCloudSettings();
    expect(await within(section).findByText("bob")).toBeInTheDocument();
    expect(section).toHaveTextContent("Doesn't include the relay");
    expect(section).toHaveTextContent("Doesn't include cloud workers");
    fireEvent.click(within(section).getByRole("button", { name: "Sign out" }));
    expect(await within(section).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(within(section).queryByText("bob")).not.toBeInTheDocument();
    expect(api.calls.some((c) => c.method === "POST" && c.path === "/api/cloud/sign-out")).toBe(true);
  });

  it("isn't on a remote device, which never asks for it", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    await within(dialog).findByRole("region", { name: "Remote access" });
    expect(within(dialog).queryByRole("region", { name: "Code Factory Cloud" })).not.toBeInTheDocument();
    await waitFor(() => expect(api.calls.some((c) => c.path.startsWith("/api/cloud"))).toBe(false));
  });
});
