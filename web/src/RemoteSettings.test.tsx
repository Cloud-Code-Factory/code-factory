import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { remote as remoteOf, state } from "./test/builders";

const noRepos = state({ accounts: [] });

beforeEach(() => window.localStorage.clear());

// openRemoteSettings opens the console at the link the menu bar's Internet access settings… opens.
async function openRemoteSettings() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  const section = await within(dialog).findByRole("region", { name: "Remote access" });
  await within(section).findByLabelText("Internet hostname");
  return section;
}

const lastPost = (api: FakeApi) => api.calls.filter((c) => c.method === "POST" && c.path === "/api/remote-access").at(-1);

describe("Remote access settings", () => {
  it("opens from the menu bar's Internet access settings… link", async () => {
    installFakeApi(noRepos);
    await openRemoteSettings();
    expect(window.location.hash).toBe("#/settings/remote");
  });

  it("proposes a hostname, then waits for confirmation in the menu bar or the CLI", async () => {
    const api = installFakeApi(noRepos);
    const section = await openRemoteSettings();
    fireEvent.change(within(section).getByLabelText("Internet hostname"), { target: { value: "cf.example.net" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("status")).toHaveTextContent(/Waiting for confirmation in the menu bar or the CLI/);
    expect(within(section).getByRole("status")).toHaveTextContent("This turns on LAN + Internet");
    expect(lastPost(api)?.body).toEqual({ level: "", hostname: "cf.example.net", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false });

    // Confirmed in the menu bar: the settings change, and with no approved passkey the console offers Add a passkey.
    api.remoteAccess = {
      ...api.remoteAccess,
      pending: null,
      internet: true,
      settings: { ...api.remoteAccess.settings, level: "LAN and Internet", hostname: "cf.example.net" },
    };
    await act(() => new Promise((r) => setTimeout(r, 2100)));
    await waitFor(() => expect(within(section).queryByText(/Waiting for confirmation/)).not.toBeInTheDocument());
    fireEvent.click(await within(section).findByRole("button", { name: "Add a passkey" }));
    const passkeys = await screen.findByRole("dialog", { name: "Passkeys" });
    fireEvent.click(within(passkeys).getByRole("button", { name: "Add a passkey" }));
    expect(await within(passkeys).findByRole("link", { name: /cf\.example\.net\/enroll/ })).toBeInTheDocument();
  });

  it("proposes a port on the Mac apart from the public port, and lists it in the change", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess = {
      ...api.remoteAccess,
      settings: { level: "LAN and Internet", hostname: "cf.example.net", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      internet: true,
      approvedPasskeys: 1,
      passkeys: 1,
    };
    const section = await openRemoteSettings();
    fireEvent.change(within(section).getByLabelText("Port on the Mac"), { target: { value: "8443" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    const waiting = await within(section).findByRole("status");
    expect(waiting).toHaveTextContent(/Waiting for confirmation/);
    expect(waiting).toHaveTextContent("Port on the Mac: 443 (the same) → 8443");
    expect(waiting).not.toHaveTextContent("will stop signing in"); // the public port is unchanged: passkeys still work
    expect(lastPost(api)?.body).toMatchObject({ port: 443, listenPort: 8443 });
  });

  it("proposes trusting X-Forwarded-For behind a tunnel, which waits for the Mac either way", async () => {
    const api = installFakeApi(noRepos);
    const settings = { level: "LAN and Internet", hostname: "cf.example.net", port: 443, listenPort: 8443, certFile: "/c.pem", keyFile: "/k.pem", allowTerminal: false, trustForwardedFor: false };
    api.remoteAccess = { ...api.remoteAccess, settings, ownCert: true, internet: true, approvedPasskeys: 1, passkeys: 1 };
    const section = await openRemoteSettings();
    fireEvent.click(within(section).getByLabelText(/Behind a tunnel on the Mac/));
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    const waiting = await within(section).findByRole("status");
    expect(waiting).toHaveTextContent(/Waiting for confirmation/);
    expect(waiting).toHaveTextContent("Client address from X-Forwarded-For: not trusted → trusted");
    expect(lastPost(api)?.body).toMatchObject({ trustForwardedFor: true, listenPort: 8443 });

    // Turning it off again isn't a narrowing change either: the Internet level listens on every interface again.
    api.remoteAccess = { ...api.remoteAccess, pending: null, settings: { ...settings, trustForwardedFor: true } };
    await act(() => new Promise((r) => setTimeout(r, 2100)));
    await waitFor(() => expect(within(section).getByLabelText(/Behind a tunnel on the Mac/)).toBeChecked());
    fireEvent.click(within(section).getByLabelText(/Behind a tunnel on the Mac/));
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByText("Client address from X-Forwarded-For: trusted → not trusted")).toBeInTheDocument();
    expect(api.remoteAccess.settings.trustForwardedFor).toBe(true);
  });

  it("offers the tunnel setting only at the Internet level, with a certificate Code Factory makes and no files to give", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess.settings = { level: "LAN", hostname: "cf.example.net", port: 443, listenPort: 8443, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false };
    const section = await openRemoteSettings();
    const box = () => within(section).queryByLabelText(/Behind a tunnel on the Mac/);
    expect(box()).not.toBeInTheDocument();
    fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "" } });
    expect(box()).not.toBeInTheDocument();
    fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "LAN and Internet" } });
    expect(within(section).getByLabelText(/Let's Encrypt/)).toBeChecked();

    fireEvent.click(box()!);
    expect(within(section).getByLabelText(/Made by Code Factory/)).toBeChecked();
    expect(within(section).queryByLabelText(/Let's Encrypt/)).not.toBeInTheDocument();
    expect(within(section).queryByRole("alert")).not.toBeInTheDocument();
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    const waiting = await within(section).findByRole("status");
    expect(waiting).toHaveTextContent("Certificate: Let's Encrypt → made by Code Factory");
    expect(lastPost(api)?.body).toMatchObject({ trustForwardedFor: true, certFile: "", keyFile: "" });
  });

  it("shows the tunnel's config entry the server gives, and copies it", async () => {
    const api = installFakeApi(noRepos);
    const section = await openRemoteSettings();
    expect(within(section).queryByRole("group", { name: "Tunnel config" })).not.toBeInTheDocument();
    cleanup();

    const entry = "  - hostname: cf.example.net\n    service: https://localhost:8443\n";
    api.remoteAccess.tunnelIngress = entry;
    const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("no"));
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    const config = within(await openRemoteSettings()).getByRole("group", { name: "Tunnel config" });
    expect(config.querySelector("pre")?.textContent).toBe(entry);
    fireEvent.click(within(config).getByRole("button", { name: "Copy" }));
    expect(await within(config).findByText("Copied")).toBeInTheDocument();
    expect(writeText).toHaveBeenCalledWith(entry);
    fireEvent.click(within(config).getByRole("button", { name: "Copy" }));
    expect(await within(config).findByText(/Couldn't copy/)).toBeInTheDocument();
  });

  it("says which loopback address the Internet level left out", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess.notice = "the Internet level doesn't listen on [::1]:8443 (cannot assign requested address): point a tunnel at 127.0.0.1:8443 instead";
    const section = await openRemoteSettings();
    expect(within(section).getByRole("alert")).toHaveTextContent("doesn't listen on [::1]:8443");
  });

  it("applies a narrowing change at once", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess.settings = { level: "LAN", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: true, trustForwardedFor: false };
    const section = await openRemoteSettings();
    fireEvent.click(within(section).getByLabelText("Allow the live terminal from other devices"));
    fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("status")).toHaveTextContent("Saved.");
    expect(api.remoteAccess.settings).toMatchObject({ level: "", allowTerminal: false });
    expect(api.remoteAccess.pending).toBeNull();
  });

  it("asks for both certificate files and shows the server's refusal", async () => {
    const api = installFakeApi(noRepos);
    api.remoteRefusal = refusals.remoteNotAHostname;
    const section = await openRemoteSettings();
    fireEvent.change(within(section).getByLabelText("Internet hostname"), { target: { value: "https://cf.example.net" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.remoteNotAHostname.error);
    api.remoteRefusal = refusals.remoteCertWithoutKey;
    fireEvent.change(within(section).getByLabelText("Internet hostname"), { target: { value: "cf.example.net" } });
    fireEvent.click(within(section).getByLabelText("My own certificate and key files"));
    fireEvent.change(within(section).getByLabelText("Certificate file"), { target: { value: "/etc/cf/cert.pem" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.remoteCertWithoutKey.error);
  });

  it("warns before proposing a hostname that stops existing passkeys", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess = {
      ...api.remoteAccess,
      settings: { level: "LAN and Internet", hostname: "old.example.com", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      passkeys: 2,
      approvedPasskeys: 2,
      internet: true,
    };
    const section = await openRemoteSettings();
    fireEvent.change(within(section).getByLabelText("Internet hostname"), { target: { value: "new.example.com" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent("2 passkeys made for old.example.com will stop signing in");
    expect(lastPost(api)).toBeUndefined();
    fireEvent.click(within(section).getByRole("button", { name: "Save anyway" }));
    expect(await within(section).findByRole("status")).toHaveTextContent(/Waiting for confirmation/);
    expect(lastPost(api)?.body).toMatchObject({ hostname: "new.example.com" });
  });

  it("says beside the LAN level that it sends the remote token unencrypted, for a network you trust", async () => {
    installFakeApi(noRepos);
    const section = await openRemoteSettings();
    const warning = () => within(section).queryByText(/sends the remote token unencrypted.*network you trust/);
    expect(warning()).not.toBeInTheDocument();
    fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "LAN" } });
    expect(warning()).toBeInTheDocument();
    fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "LAN and Internet" } });
    expect(warning()).toBeInTheDocument();
  });

  it("says a change leaving the LAN level on with the live terminal gives anyone who takes the token a shell", async () => {
    installFakeApi(noRepos);
    const section = await openRemoteSettings();
    fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "LAN" } });
    fireEvent.click(within(section).getByLabelText("Allow the live terminal from other devices"));
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("status")).toHaveTextContent(
      "anyone on the network who takes the remote token gets a shell on the Mac",
    );
  });

  it("is read-only on a remote device", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    api.remoteAccess.canEdit = false;
    const section = await openRemoteSettings();
    expect(within(section).getByLabelText("Internet hostname")).toBeDisabled();
    expect(within(section).queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
    expect(section).toHaveTextContent("Only the Mac's console can change remote access");
  });

  it("doesn't call a change confirmed when the key file applied isn't the one it asked for", async () => {
    const api = installFakeApi(noRepos);
    const own = { level: "LAN and Internet", hostname: "cf.example.net", port: 443, listenPort: 0, certFile: "/etc/cf/cert.pem", keyFile: "/etc/cf/key.pem", allowTerminal: false, trustForwardedFor: false };
    api.remoteAccess = { ...api.remoteAccess, settings: own, ownCert: true, internet: true, approvedPasskeys: 1 };
    const section = await openRemoteSettings();
    fireEvent.change(within(section).getByLabelText("Key file"), { target: { value: "/etc/cf/new-key.pem" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("status")).toHaveTextContent(/Waiting for confirmation/);

    // Replaced by another change with another key file, and that one confirmed: not the change this console asked for.
    api.remoteAccess = { ...api.remoteAccess, pending: null, settings: { ...own, keyFile: "/etc/cf/other-key.pem" } };
    await act(() => new Promise((r) => setTimeout(r, 2100)));
    expect(await within(section).findByRole("status")).toHaveTextContent("Not confirmed");
  });

  it("shows a remote device that a change waits, and that own certificate files are used, but not which", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    api.remoteAccess = {
      ...api.remoteAccess,
      canEdit: false,
      ownCert: true,
      settings: { level: "LAN", hostname: "cf.example.net", port: 8443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false },
      pending: { expires: "2026-12-18T12:05:00Z" },
    };
    const section = await openRemoteSettings();
    expect(within(section).getByLabelText("My own certificate and key files")).toBeChecked();
    expect(within(section).queryByLabelText("Certificate file")).not.toBeInTheDocument();
    expect(within(section).getByRole("status")).toHaveTextContent(/Waiting for confirmation/);
    expect(within(section).queryByRole("listitem")).not.toBeInTheDocument();
  });

  it("says when a level didn't start", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess.error = "remote access, the Internet level: listen tcp :443: address already in use";
    const section = await openRemoteSettings();
    expect(within(section).getByRole("alert")).toHaveTextContent("address already in use");
  });

  describe("the Relay level", () => {
    const relayAccount = { login: "alice", id: 1234, relay: true, relayHostname: "alice.relay.test" };
    const lan = { level: "LAN", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false };
    const levelOptions = (section: HTMLElement) =>
      within(within(section).getByLabelText("Level")).getAllByRole("option").map((o) => o.textContent);

    it("is offered once this Mac's account has the relay, and proposing it waits for the Mac", async () => {
      const api = installFakeApi(noRepos);
      api.remoteAccess.settings = lan;
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      const section = await openRemoteSettings();
      await waitFor(() => expect(levelOptions(section)).toEqual(["Off", "LAN", "LAN + Internet", "Relay", "LAN + Relay"]));
      fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "LAN and Relay" } });
      fireEvent.click(within(section).getByRole("button", { name: "Save" }));
      const waiting = await within(section).findByRole("status");
      expect(waiting).toHaveTextContent(/Waiting for confirmation in the menu bar or the CLI/);
      expect(waiting).toHaveTextContent("Level: LAN → LAN + Relay");
      expect(lastPost(api)?.body).toMatchObject({ level: "LAN and Relay" });
    });

    it("says why it isn't available: signed out of Code Factory Cloud", async () => {
      const api = installFakeApi(noRepos);
      const section = await openRemoteSettings();
      expect(await within(section).findByText(/The Relay level isn't available: this Mac isn't signed in to Code Factory Cloud/)).toBeInTheDocument();
      expect(levelOptions(section)).not.toContain("Relay");
      expect(api.calls.some((c) => c.path === "/api/cloud")).toBe(true);
    });

    it("follows a sign-in and a sign-out under Code Factory Cloud, without reopening Settings", async () => {
      vi.spyOn(window, "open").mockReturnValue(null);
      const api = installFakeApi(noRepos);
      api.remoteAccess.settings = lan;
      const section = await openRemoteSettings();
      expect(await within(section).findByText(/this Mac isn't signed in to Code Factory Cloud/)).toBeInTheDocument();
      const cloud = within(screen.getByRole("dialog", { name: "Settings" })).getByRole("region", { name: "Code Factory Cloud" });
      fireEvent.click(await within(cloud).findByRole("button", { name: "Sign in" }));
      await within(cloud).findByText("WDJB-MJHT");
      api.cloud = { signedIn: true, account: relayAccount, accountPage: api.cloud.accountPage };
      await act(() => new Promise((r) => setTimeout(r, 1100)));
      await waitFor(() => expect(levelOptions(section)).toEqual(["Off", "LAN", "LAN + Internet", "Relay", "LAN + Relay"]));
      expect(section).not.toHaveTextContent("isn't available");

      fireEvent.click(within(cloud).getByRole("button", { name: "Sign out" }));
      expect(await within(section).findByText(/this Mac isn't signed in to Code Factory Cloud/)).toBeInTheDocument();
      expect(levelOptions(section)).not.toContain("Relay");
    });

    it("shows the Relay level off after a sign-out under Code Factory Cloud turns it off", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteAccess = {
        ...api.remoteAccess,
        settings: { ...lan, level: "Relay" },
        relay: { state: "connected", hostname: "alice.relay.test" },
      };
      const section = await openRemoteSettings();
      expect(within(section).getByLabelText("Level")).toHaveValue("Relay");
      expect(within(section).getByRole("group", { name: "Relay level" })).toHaveTextContent("Connected");
      const cloud = within(screen.getByRole("dialog", { name: "Settings" })).getByRole("region", { name: "Code Factory Cloud" });
      fireEvent.click(await within(cloud).findByRole("button", { name: "Sign out" }));
      await waitFor(() => expect(within(section).getByLabelText("Level")).toHaveValue(""));
      expect(levelOptions(section)).not.toContain("Relay");
      expect(section).not.toHaveTextContent("Connected");
    });

    it("says why it isn't available: no relay on the account", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: { login: "bob", id: 2, relay: false } };
      const section = await openRemoteSettings();
      expect(await within(section).findByText(/The Relay level isn't available: the Code Factory Cloud account bob doesn't include the relay/)).toBeInTheDocument();
      expect(within(section).getByRole("link", { name: "your account page" })).toHaveAttribute("href", "https://cloud.example.net/account");
      expect(levelOptions(section)).not.toContain("LAN + Relay");
    });

    it("shows the server's refusal when the account lost the relay meanwhile", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteRefusal = refusals.remoteRelayNoRelay;
      const section = await openRemoteSettings();
      await waitFor(() => expect(levelOptions(section)).toContain("Relay"));
      fireEvent.change(within(section).getByLabelText("Level"), { target: { value: "Relay" } });
      fireEvent.click(within(section).getByRole("button", { name: "Save" }));
      expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.remoteRelayNoRelay.error);
    });

    it("shows its status, the relay link and its QR code", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteAccess = {
        ...api.remoteAccess,
        settings: { ...lan, level: "LAN and Relay" },
        internet: true,
        approvedPasskeys: 1,
        relay: { state: "connected", hostname: "alice.relay.test" },
        relayQr: `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
      };
      const section = await openRemoteSettings();
      const relay = within(section).getByRole("group", { name: "Relay level" });
      expect(relay).toHaveTextContent("Connected");
      expect(within(relay).getByRole("link", { name: "https://alice.relay.test" })).toHaveAttribute("href", "https://alice.relay.test");
      expect(within(relay).getByRole("img", { name: /QR code of the relay link/ })).toHaveAttribute("src", expect.stringMatching(/^data:image\/svg\+xml/));
      expect(section).not.toHaveTextContent("isn't available");
    });

    it("says it is down, and why", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteAccess = {
        ...api.remoteAccess,
        settings: { ...lan, level: "Relay" },
        relay: { state: "down", code: "subscription_lapsed", error: "The Code Factory Cloud subscription has lapsed: renew it on the account page." },
      };
      const section = await openRemoteSettings();
      const relay = within(section).getByRole("group", { name: "Relay level" });
      expect(relay).toHaveTextContent("Down: The Code Factory Cloud subscription has lapsed");
      expect(within(relay).queryByRole("img")).not.toBeInTheDocument();

    });

    it("says it is reconnecting, with the last error", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteAccess = {
        ...api.remoteAccess,
        settings: { ...lan, level: "Relay" },
        relay: { state: "reconnecting", hostname: "alice.relay.test", error: "dial tcp: connection refused" },
      };
      const section = await openRemoteSettings();
      expect(within(section).getByRole("group", { name: "Relay level" })).toHaveTextContent(
        "Reconnecting. The last error: dial tcp: connection refused",
      );
    });

    it("is shown but can't be turned on or proposed from a remote device, which never asks about the account", async () => {
      const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN and Relay", remote: true, terminal: false }) });
      api.remoteAccess = {
        ...api.remoteAccess,
        canEdit: false,
        settings: { ...lan, level: "LAN and Relay" },
        relay: { state: "reconnecting", hostname: "alice.relay.test" },
      };
      const section = await openRemoteSettings();
      expect(within(section).getByRole("group", { name: "Relay level" })).toHaveTextContent("Reconnecting");
      expect(within(section).getByLabelText("Level")).toBeDisabled();
      expect(within(section).getByLabelText("Level")).toHaveValue("LAN and Relay");
      expect(within(section).queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
      expect(section).not.toHaveTextContent("isn't available");
      expect(api.calls.some((c) => c.path === "/api/cloud")).toBe(false);
    });
  });
});
