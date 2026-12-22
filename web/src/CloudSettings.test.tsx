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

  it("says what the account will list this Mac as, before Sign in and while the code is shown, as text", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const api = installFakeApi(noRepos);
    const line = "Your account will list this Mac as Zoë's <b>Mac</b> & Büro.";
    api.cloud = { ...api.cloud, macName: "Zoë's <b>Mac</b> & Büro" };
    const section = await openCloudSettings();
    const signIn = await within(section).findByRole("button", { name: "Sign in" });
    expect(section).toHaveTextContent(line);
    fireEvent.click(signIn);
    await within(section).findByText("WDJB-MJHT");
    expect(section).toHaveTextContent(line);

    api.cloud = { signedIn: true, account: alice, accountPage: api.cloud.accountPage };
    await poll();
    await within(section).findByText("alice");
    expect(section).not.toHaveTextContent("list this Mac");
    open.mockRestore();
  });

  it("says nothing of a name when the Mac has none to send", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    installFakeApi(noRepos);
    const section = await openCloudSettings();
    fireEvent.click(await within(section).findByRole("button", { name: "Sign in" }));
    await within(section).findByText("WDJB-MJHT");
    expect(section).not.toHaveTextContent("list this Mac");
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

// What nothing may say while Code Factory Cloud has no address.
const mentions = /relay|Code Factory Cloud/i;

describe("Code Factory Cloud without an address", () => {
  const open = async (cloudAvailable: boolean, remote = false) => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ cloudAvailable, remote, level: remote ? "LAN" : "" }) });
    if (remote) api.remoteAccess = { ...api.remoteAccess, canEdit: false };
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    await within(dialog).findByLabelText("Internet hostname");
    return { api, dialog };
  };

  it("isn't mentioned in Remote access, nor asked for", async () => {
    const { api, dialog } = await open(false);
    expect(within(dialog).queryByRole("region", { name: "Code Factory Cloud" })).not.toBeInTheDocument();
    expect(dialog).not.toHaveTextContent(mentions);
    expect(within(dialog).getByRole("region", { name: "Remote access" })).toHaveTextContent("through your router (Internet). A change");
    expect(api.calls.some((c) => c.path.startsWith("/api/cloud"))).toBe(false);
  });

  it("isn't mentioned on a remote device", async () => {
    const { dialog } = await open(false, true);
    expect(dialog).not.toHaveTextContent(mentions);
  });

  it("isn't mentioned in Passkeys", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ cloudAvailable: false, level: "Internet", internet: true }) });
    api.remoteAccess = { ...api.remoteAccess, internet: true };
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Add a passkey" }));
    const passkeys = await screen.findByRole("dialog", { name: "Passkeys" });
    expect(passkeys).toHaveTextContent("At the Internet level a device signs in with a passkey");
    expect(passkeys).not.toHaveTextContent(mentions);
  });

  it("is shown once it has one", async () => {
    const { dialog } = await open(true);
    expect(await within(dialog).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
    const remote = within(dialog).getByRole("region", { name: "Remote access" });
    expect(remote).toHaveTextContent("through your router (Internet), or through Code Factory's relay with a Code Factory Cloud account (Relay). A change");
    expect(await within(remote).findByText(/The Relay level isn't available: this Mac isn't signed in/)).toBeInTheDocument();
  });
});
