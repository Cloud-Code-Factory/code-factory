import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { remote as remoteOf, state } from "./test/builders";
import type { RemoteSettings } from "./api";

const noRepos = state({ accounts: [] });

beforeEach(() => window.localStorage.clear());

// openRemoteSettings opens the console at the link the menu bar's Internet access settings… opens.
async function openRemoteSettings() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  const section = await within(dialog).findByRole("region", { name: "Remote access" });
  await within(section).findByRole("switch", { name: /On this network/ });
  return section;
}

const network = (section: HTMLElement) => within(section).getByRole("switch", { name: /On this network/ });
const anywhere = (section: HTMLElement) => within(section).getByRole("group", { name: "From anywhere" });
const choice = (section: HTMLElement, name: "Off" | "Relay" | "Your own hostname") =>
  within(anywhere(section)).getByRole("radio", { name: new RegExp(`^${name}`) });
const pick = (section: HTMLElement, name: "Off" | "Relay" | "Your own hostname") => fireEvent.click(choice(section, name));
const save = (section: HTMLElement) => fireEvent.click(within(section).getByRole("button", { name: "Save" }));
const type = (section: HTMLElement, label: string, value: string) => fireEvent.change(within(section).getByLabelText(label), { target: { value } });
const through = (section: HTMLElement, value: "router" | "tunnel") => type(section, "Reaches the Mac through", value);
const advanced = (section: HTMLElement) => within(section).getByText("Advanced").closest("details")!;

const settingsOf = (more: Partial<RemoteSettings> = {}): RemoteSettings => ({
  level: "", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false, ...more,
});
const relayAccount = { login: "alice", id: 1234, relay: true, relayHostname: "alice.relay.test" };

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
    pick(section, "Your own hostname");
    type(section, "Hostname", "cf.example.net");
    save(section);
    expect(await within(section).findByRole("status")).toHaveTextContent(/Waiting for confirmation in the menu bar or the CLI/);
    expect(within(section).getByRole("status")).toHaveTextContent("Level: Off → Internet"); // the LAN level stays off
    expect(lastPost(api)?.body).toEqual({ level: "Internet", hostname: "cf.example.net", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false });

    // Confirmed in the menu bar: the settings change, and with no approved passkey the console offers Add a passkey.
    api.remoteAccess = {
      ...api.remoteAccess,
      pending: null,
      internet: true,
      settings: { ...api.remoteAccess.settings, level: "Internet", hostname: "cf.example.net" },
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

  it("proposes a tunnel, which waits for the Mac either way", async () => {
    const api = installFakeApi(noRepos);
    const settings = settingsOf({ level: "LAN and Internet", hostname: "cf.example.net", listenPort: 8443, certFile: "/c.pem", keyFile: "/k.pem" });
    api.remoteAccess = { ...api.remoteAccess, settings, ownCert: true, internet: true, approvedPasskeys: 1, passkeys: 1 };
    const section = await openRemoteSettings();
    expect(within(section).getByLabelText("Reaches the Mac through")).toHaveValue("router");
    expect(section).toHaveTextContent("Forward port 443 on your router to port 8443 on this Mac.");
    through(section, "tunnel");
    save(section);
    const waiting = await within(section).findByRole("status");
    expect(waiting).toHaveTextContent("Client address from X-Forwarded-For: not trusted → trusted");
    expect(lastPost(api)?.body).toMatchObject({ trustForwardedFor: true, listenPort: 8443, certFile: "/c.pem" });

    // Turning it off again isn't a narrowing change either: the Internet level listens on every interface again.
    api.remoteAccess = { ...api.remoteAccess, pending: null, settings: { ...settings, trustForwardedFor: true } };
    await act(() => new Promise((r) => setTimeout(r, 2100)));
    await waitFor(() => expect(within(section).getByText("Confirmed on the Mac: applied.")).toBeInTheDocument());
    through(section, "router");
    save(section);
    expect(await within(section).findByText("Client address from X-Forwarded-For: trusted → not trusted")).toBeInTheDocument();
    expect(api.remoteAccess.settings.trustForwardedFor).toBe(true);
  });

  const template = "  - hostname: {hostname}\n    service: https://localhost:{port}\n      originServerName: {hostname}\n      caPool: /cf/tunnel-ca.pem\n";
  const filled = (hostname: string, port: number) =>
    `  - hostname: ${hostname}\n    service: https://localhost:${port}\n      originServerName: ${hostname}\n      caPool: /cf/tunnel-ca.pem\n`;
  const config = (section: HTMLElement) => within(section).queryByRole("group", { name: "Tunnel config" });

  it("shows the tunnel's config as the hostname and port are typed, before saving, on a port the Mac can use", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess.tunnelIngress = template;
    const section = await openRemoteSettings();
    pick(section, "Your own hostname");
    expect(config(section)).not.toBeInTheDocument();
    through(section, "tunnel");
    expect(config(section)).toHaveTextContent("Type the hostname");
    expect(config(section)!.querySelector("pre")).toBeNull();
    type(section, "Hostname", "cf.example.net");
    // macOS refuses a loopback listener on 443: 8443 unless another is given, with Advanced left closed.
    expect(config(section)!.querySelector("pre")?.textContent).toBe(filled("cf.example.net", 8443));
    expect(config(section)).toHaveTextContent("Save and confirm first");
    expect(advanced(section).open).toBe(false);
    expect(within(section).getByLabelText("Port on the Mac")).toHaveAttribute("placeholder", "8443");
    save(section);
    expect(await within(section).findByRole("status")).toHaveTextContent("Port on the Mac: 443 (the same) → 8443");
    expect(lastPost(api)?.body).toEqual(settingsOf({ level: "Internet", hostname: "cf.example.net", listenPort: 8443, trustForwardedFor: true }));

    type(section, "Port on the Mac", "9443");
    expect(config(section)!.querySelector("pre")?.textContent).toBe(filled("cf.example.net", 9443));
    through(section, "router");
    expect(config(section)).not.toBeInTheDocument();
  });

  it("doesn't propose a tunnel on a port macOS refuses", async () => {
    const api = installFakeApi(noRepos);
    const section = await openRemoteSettings();
    pick(section, "Your own hostname");
    through(section, "tunnel");
    type(section, "Hostname", "cf.example.net");
    type(section, "Port on the Mac", "443");
    expect(within(section).getByRole("alert")).toHaveTextContent("macOS doesn't let Code Factory use port 443 behind a tunnel");
    save(section);
    await act(async () => {});
    expect(lastPost(api)).toBeUndefined();
    type(section, "Port on the Mac", "8444");
    expect(within(section).queryByRole("alert")).not.toBeInTheDocument();
    save(section);
    await within(section).findByRole("status");
    expect(lastPost(api)?.body).toMatchObject({ listenPort: 8444 });
  });

  it("opens Advanced again when Save finds a port there that isn't one", async () => {
    const api = installFakeApi(noRepos);
    const section = await openRemoteSettings();
    pick(section, "Your own hostname");
    type(section, "Hostname", "cf.example.net");
    type(section, "Port", "70000");
    expect(advanced(section).open).toBe(false);
    save(section);
    await waitFor(() => expect(advanced(section).open).toBe(true));
    expect(lastPost(api)).toBeUndefined();
  });

  it("says a saved tunnel's port can't work, and still turns the terminal off at once", async () => {
    const api = installFakeApi(noRepos);
    const saved = settingsOf({ level: "Internet", hostname: "cf.example.net", trustForwardedFor: true, allowTerminal: true });
    api.remoteAccess = { ...api.remoteAccess, settings: saved };
    const section = await openRemoteSettings();
    expect(within(section).getByRole("alert")).toHaveTextContent("Set Port on the Mac to 1024 or above");
    expect(advanced(section).open).toBe(true);
    fireEvent.click(within(section).getByLabelText("Allow the live terminal from other devices"));
    save(section);
    expect(await within(section).findByText("Saved.")).toBeInTheDocument();
    expect(api.remoteAccess.settings).toEqual({ ...saved, allowTerminal: false });
  });

  it("refuses another port macOS refuses, on a tunnel saved with one", async () => {
    const api = installFakeApi(noRepos);
    api.remoteAccess = { ...api.remoteAccess, settings: settingsOf({ level: "Internet", hostname: "cf.example.net", trustForwardedFor: true }) };
    const section = await openRemoteSettings();
    type(section, "Port on the Mac", "80");
    save(section);
    expect(within(section).getByRole("alert")).toHaveTextContent("port 80 behind a tunnel");
    expect(lastPost(api)).toBeUndefined();
    type(section, "Port on the Mac", "8443");
    save(section);
    await waitFor(() => expect(lastPost(api)?.body).toMatchObject({ listenPort: 8443 }));
  });

  it("copies the saved tunnel's config, and shows none with your own certificate files", async () => {
    const api = installFakeApi(noRepos);
    const saved = settingsOf({ level: "Internet", hostname: "cf.example.net", listenPort: 8443, trustForwardedFor: true });
    api.remoteAccess = { ...api.remoteAccess, settings: saved, tunnelIngress: template };
    const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("no"));
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    const section = await openRemoteSettings();
    const group = within(config(section)!);
    expect(advanced(section).open).toBe(false); // 8443 is a tunnel's default
    expect(config(section)).not.toHaveTextContent("Save and confirm first");
    fireEvent.click(group.getByRole("button", { name: "Copy" }));
    expect(await group.findByText("Copied")).toBeInTheDocument();
    expect(writeText).toHaveBeenCalledWith(filled("cf.example.net", 8443));
    fireEvent.click(group.getByRole("button", { name: "Copy" }));
    expect(await group.findByText(/Couldn't copy/)).toBeInTheDocument();
    fireEvent.click(within(section).getByLabelText("Use my own certificate files"));
    expect(config(section)).not.toBeInTheDocument();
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
    fireEvent.click(network(section));
    save(section);
    expect(await within(section).findByRole("status")).toHaveTextContent("Saved.");
    expect(api.remoteAccess.settings).toMatchObject({ level: "", allowTerminal: false });
    expect(api.remoteAccess.pending).toBeNull();
  });

  it("asks for both certificate files and shows the server's refusal", async () => {
    const api = installFakeApi(noRepos);
    api.remoteRefusal = refusals.remoteNotAHostname;
    const section = await openRemoteSettings();
    pick(section, "Your own hostname");
    fireEvent.change(within(section).getByLabelText("Hostname"), { target: { value: "https://cf.example.net" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.remoteNotAHostname.error);
    api.remoteRefusal = refusals.remoteCertWithoutKey;
    fireEvent.change(within(section).getByLabelText("Hostname"), { target: { value: "cf.example.net" } });
    fireEvent.click(within(section).getByLabelText("Use my own certificate files"));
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
    fireEvent.change(within(section).getByLabelText("Hostname"), { target: { value: "new.example.com" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent("2 passkeys made for old.example.com will stop signing in");
    expect(lastPost(api)).toBeUndefined();
    fireEvent.click(within(section).getByRole("button", { name: "Save anyway" }));
    expect(await within(section).findByRole("status")).toHaveTextContent(/Waiting for confirmation/);
    expect(lastPost(api)?.body).toMatchObject({ hostname: "new.example.com" });
  });

  it("says while On this network is on that it isn't encrypted, for a network you trust", async () => {
    installFakeApi(noRepos);
    const section = await openRemoteSettings();
    const warning = () => within(section).queryByText(/isn't encrypted.*network you trust/);
    expect(warning()).not.toBeInTheDocument();
    fireEvent.click(network(section));
    expect(warning()).toBeInTheDocument();
    expect(network(section)).toHaveAccessibleDescription(/isn't encrypted/);
  });

  it("says a change leaving the LAN level on with the live terminal gives anyone who takes the token a shell", async () => {
    installFakeApi(noRepos);
    const section = await openRemoteSettings();
    fireEvent.click(network(section));
    fireEvent.click(within(section).getByLabelText("Allow the live terminal from other devices"));
    fireEvent.click(within(section).getByRole("button", { name: "Save" }));
    expect(await within(section).findByRole("status")).toHaveTextContent(
      "anyone on the network who takes the remote token gets a shell on the Mac",
    );
  });

  it("is read-only on a remote device", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    api.remoteAccess = { ...api.remoteAccess, canEdit: false, settings: settingsOf({ level: "LAN and Internet", hostname: "cf.example.net" }) };
    const section = await openRemoteSettings();
    for (const control of [network(section), choice(section, "Off"), choice(section, "Your own hostname"), ...["Hostname", "Reaches the Mac through",
      "Port", "Port on the Mac", "Use my own certificate files", "Allow the live terminal from other devices"].map((l) => within(section).getByLabelText(l))]) {
      expect(control).toBeDisabled();
    }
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
      settings: settingsOf({ level: "LAN and Internet", hostname: "cf.example.net", port: 8443 }),
      pending: { expires: "2026-12-18T12:05:00Z" },
    };
    const section = await openRemoteSettings();
    expect(within(section).getByLabelText("Use my own certificate files")).toBeChecked();
    expect(advanced(section).open).toBe(true);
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

  describe("the two choices", () => {
    const levels = [
      ["", false, "Off"],
      ["LAN", true, "Off"],
      ["Internet", false, "Your own hostname"],
      ["LAN and Internet", true, "Your own hostname"],
      ["Relay", false, "Relay"],
      ["LAN and Relay", true, "Relay"],
    ] as const;

    it.each(levels)("opens the level %j on the matching ones, and saves it", async (level, lan, where) => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteAccess.settings = settingsOf({ level, hostname: "cf.example.net" });
      const section = await openRemoteSettings();
      expect((network(section) as HTMLInputElement).checked).toBe(lan);
      expect(choice(section, where)).toBeChecked();
      cleanup();

      // Reached from another level by the two choices alone.
      api.remoteAccess.settings = settingsOf({ level: level === "" ? "LAN and Internet" : "", hostname: "cf.example.net" });
      const other = await openRemoteSettings();
      if ((network(other) as HTMLInputElement).checked !== lan) fireEvent.click(network(other));
      await waitFor(() => expect(choice(other, where)).toBeEnabled());
      pick(other, where);
      save(other);
      await within(other).findByRole("status");
      expect(lastPost(api)?.body).toEqual(settingsOf({ level, hostname: "cf.example.net" }));
    });

    it("shows no hostname, port, certificate or tunnel field with Relay or Off, and keeps what was typed", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      const saved = settingsOf({ level: "LAN and Internet", hostname: "cf.example.net", port: 8443, listenPort: 9443, certFile: "/c.pem", keyFile: "/k.pem" });
      api.remoteAccess = { ...api.remoteAccess, settings: saved, ownCert: true, passkeys: 1 };
      const section = await openRemoteSettings();
      type(section, "Hostname", "half.example.net");
      await waitFor(() => expect(choice(section, "Relay")).toBeEnabled());
      for (const name of ["Relay", "Off"] as const) {
        pick(section, name);
        expect(within(section).queryByLabelText(/hostname$|^Port|certificate|Key file|through/i, { selector: "input:not([type=radio]), select" })).not.toBeInTheDocument();
        expect(within(section).queryByText("Advanced")).not.toBeInTheDocument();
      }
      pick(section, "Your own hostname");
      expect(within(section).getByLabelText("Hostname")).toHaveValue("half.example.net");

      // Saved with Off or Relay: the saved hostname, ports and files, not the half-typed one, which is still there after.
      pick(section, "Off");
      save(section);
      await within(section).findByText("Saved.");
      expect(api.remoteAccess.settings).toEqual({ ...saved, level: "LAN" });
      pick(section, "Your own hostname");
      expect(within(section).getByLabelText("Hostname")).toHaveValue("half.example.net");
      expect(within(section).getByLabelText("Certificate file")).toHaveValue("/c.pem");
      pick(section, "Relay");
      save(section);
      await within(section).findByText(/Waiting for confirmation/);
      expect(lastPost(api)?.body).toEqual({ ...saved, level: "LAN and Relay" });
    });

    it("opens your own certificate files visible, and saves them unchanged", async () => {
      const api = installFakeApi(noRepos);
      const saved = settingsOf({ level: "Internet", hostname: "cf.example.net", certFile: "/c.pem", keyFile: "/k.pem" });
      api.remoteAccess = { ...api.remoteAccess, settings: saved, ownCert: true };
      const section = await openRemoteSettings();
      expect(advanced(section).open).toBe(true);
      expect(within(section).getByLabelText("Certificate file")).toHaveValue("/c.pem");
      expect(within(section).getByLabelText("Key file")).toHaveValue("/k.pem");
      save(section);
      await within(section).findByText("Saved.");
      expect(lastPost(api)?.body).toEqual(saved);
    });

    it.each([
      ["all as they start", {}, false],
      ["another port", { port: 8443 }, true],
      ["another port on the Mac", { listenPort: 8443 }, true],
    ])("starts Advanced open only when something in it is set: %s", async (_, more, open) => {
      const api = installFakeApi(noRepos);
      api.remoteAccess.settings = settingsOf({ level: "Internet", hostname: "cf.example.net", ...more });
      expect(advanced(await openRemoteSettings()).open).toBe(open);
    });

    it("says what is free and what is paid, and links to the docs", async () => {
      installFakeApi(noRepos);
      const section = await openRemoteSettings();
      expect(network(section)).toHaveAccessibleName("On this network Free");
      expect(choice(section, "Relay")).toHaveAccessibleName("Relay Paid");
      expect(choice(section, "Your own hostname")).toHaveAccessibleName("Your own hostname Free");
      expect(within(section).getByRole("link", { name: "Learn more about remote access" })).toHaveAttribute("href", "https://codefactory.cloud/docs/remote-access/");
    });
  });

  describe("the Relay level", () => {
    const lan = { level: "LAN", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false };
    it("is offered once this Mac's account has the relay, and proposing it waits for the Mac", async () => {
      const api = installFakeApi(noRepos);
      api.remoteAccess.settings = lan;
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      const section = await openRemoteSettings();
      await waitFor(() => expect(choice(section, "Relay")).toBeEnabled());
      pick(section, "Relay");
      fireEvent.click(within(section).getByRole("button", { name: "Save" }));
      const waiting = await within(section).findByRole("status");
      expect(waiting).toHaveTextContent(/Waiting for confirmation in the menu bar or the CLI/);
      expect(waiting).toHaveTextContent("Level: LAN → LAN + Relay");
      expect(lastPost(api)?.body).toMatchObject({ level: "LAN and Relay" });
    });

    const openTab = (name: string) => fireEvent.click(screen.getByRole("tab", { name }));
    const cloudSection = () => within(screen.getByRole("dialog", { name: "Settings" })).findByRole("region", { name: "Code Factory Cloud" });

    it("is listed but can't be chosen signed out, with a link to the Cloud tab", async () => {
      installFakeApi(noRepos);
      const section = await openRemoteSettings();
      const link = await within(anywhere(section)).findByRole("link", { name: "Sign in on the Cloud tab" });
      expect(choice(section, "Relay")).toBeDisabled();
      expect(within(anywhere(section)).getAllByRole("link")).toHaveLength(1);
      fireEvent.click(link);
      expect(window.location.hash).toBe("#/settings/cloud");
      expect(screen.getByRole("tab", { name: "Cloud" })).toHaveFocus();
      expect(await within(await cloudSection()).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
    });

    it("follows a sign-in and a sign-out on the Cloud tab, without reopening Settings", async () => {
      vi.spyOn(window, "open").mockReturnValue(null);
      const api = installFakeApi(noRepos);
      api.remoteAccess.settings = lan;
      const section = await openRemoteSettings();
      await within(section).findByRole("link", { name: "Sign in on the Cloud tab" });
      openTab("Cloud");
      const cloud = await cloudSection();
      fireEvent.click(await within(cloud).findByRole("button", { name: "Sign in" }));
      await within(cloud).findByText("WDJB-MJHT");
      api.cloud = { signedIn: true, account: relayAccount, accountPage: api.cloud.accountPage };
      await act(() => new Promise((r) => setTimeout(r, 1100)));
      await within(cloud).findByRole("button", { name: "Sign out" });
      openTab("Remote access");
      expect(choice(section, "Relay")).toBeEnabled();
      expect(within(section).queryByRole("link", { name: "Sign in on the Cloud tab" })).not.toBeInTheDocument();

      openTab("Cloud");
      fireEvent.click(within(cloud).getByRole("button", { name: "Sign out" }));
      await within(cloud).findByRole("button", { name: "Sign in" });
      openTab("Remote access");
      expect(choice(section, "Relay")).toBeDisabled();
    });

    it("shows Relay off after a sign-out on the Cloud tab turns it off", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteAccess = { ...api.remoteAccess, settings: { ...lan, level: "Relay" }, relay: { state: "connected", hostname: "alice.relay.test" } };
      const section = await openRemoteSettings();
      expect(choice(section, "Relay")).toBeChecked();
      expect(section).toHaveTextContent("Connected");
      openTab("Cloud");
      fireEvent.click(await within(await cloudSection()).findByRole("button", { name: "Sign out" }));
      openTab("Remote access");
      await waitFor(() => expect(choice(section, "Off")).toBeChecked());
      expect(choice(section, "Relay")).toBeDisabled();
      expect(section).not.toHaveTextContent("Connected");
    });

    it("can't be chosen with no relay on the account, with a link to the account page", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: { login: "bob", id: 2, relay: false } };
      const section = await openRemoteSettings();
      expect(await within(anywhere(section)).findByRole("link", { name: "Subscribe on your account page" })).toHaveAttribute("href", "https://cloud.example.net/account");
      expect(choice(section, "Relay")).toBeDisabled();
      expect(within(anywhere(section)).getAllByRole("link")).toHaveLength(1);
    });

    it("isn't listed while Code Factory Cloud has no address, unless it is on, and nothing says Paid", async () => {
      const api = installFakeApi({ ...noRepos, remote: remoteOf({ cloudAvailable: false }) });
      const section = await openRemoteSettings();
      expect(within(anywhere(section)).getAllByRole("radio")).toHaveLength(2);
      expect(section).not.toHaveTextContent(/Paid|Relay/);
      cleanup();
      api.remoteAccess = { ...api.remoteAccess, settings: { ...lan, level: "Relay" }, relay: { state: "down", error: "No address." } };
      const on = await openRemoteSettings();
      expect(choice(on, "Relay")).toBeChecked();
      expect(on).not.toHaveTextContent("Paid");
    });

    it("shows the server's refusal when the account lost the relay meanwhile", async () => {
      const api = installFakeApi(noRepos);
      api.cloud = { ...api.cloud, signedIn: true, account: relayAccount };
      api.remoteRefusal = refusals.remoteRelayNoRelay;
      const section = await openRemoteSettings();
      await waitFor(() => expect(choice(section, "Relay")).toBeEnabled());
      pick(section, "Relay");
      fireEvent.click(within(section).getByRole("button", { name: "Save" }));
      expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.remoteRelayNoRelay.error);
    });

    it("shows its status and the relay link to copy, and its QR code only after Show QR code", async () => {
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
      const writeText = vi.fn().mockResolvedValue(undefined);
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
      fireEvent.click(within(relay).getByRole("button", { name: "Copy" }));
      expect(await within(relay).findByText("Copied")).toBeInTheDocument();
      expect(writeText).toHaveBeenCalledWith("https://alice.relay.test");
      expect(within(relay).queryByRole("img")).not.toBeInTheDocument();
      const show = within(relay).getByRole("button", { name: "Show QR code" });
      expect(show).toHaveAttribute("aria-expanded", "false");
      fireEvent.click(show);
      expect(within(relay).getByRole("link", { name: "https://alice.relay.test" })).toHaveAttribute("href", "https://alice.relay.test");
      expect(within(relay).getByRole("img", { name: /QR code of the relay link/ })).toHaveAttribute("src", expect.stringMatching(/^data:image\/svg\+xml/));
      fireEvent.click(within(relay).getByRole("button", { name: "Hide QR code" }));
      expect(within(relay).queryByRole("img")).not.toBeInTheDocument();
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
      expect(choice(section, "Relay")).toBeDisabled();
      expect(choice(section, "Relay")).toBeChecked();
      expect(within(section).queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
      expect(within(within(section).getByRole("group", { name: "Relay level" })).getByRole("button", { name: "Copy" })).toBeEnabled();
      expect(within(section).getAllByRole("link").map((l) => l.textContent)).toEqual(["Learn more about remote access", "https://alice.relay.test"]);
      expect(api.calls.some((c) => c.path === "/api/cloud")).toBe(false);
    });
  });
});

describe("the wall display in Remote access settings", () => {
  const lanOn = (api: FakeApi, displayTokenMade?: string) => {
    api.remoteAccess = { ...api.remoteAccess, settings: settingsOf({ level: "LAN" }), displayTokenMade };
  };
  const display = (section: HTMLElement) => within(section).getByRole("region", { name: "Wall display" });
  const press = (section: HTMLElement, name: string) => fireEvent.click(within(display(section)).getByRole("button", { name }));
  const poll = () => act(() => new Promise((r) => setTimeout(r, 2100)));

  it("needs the LAN level, though a token there can still be revoked", async () => {
    const api = installFakeApi(noRepos);
    let section = await openRemoteSettings();
    expect(display(section)).toHaveTextContent("It needs On this network: turn that on and save it first.");
    expect(within(display(section)).queryByRole("button")).not.toBeInTheDocument();
    expect(within(display(section)).queryByRole("switch")).not.toBeInTheDocument();
    cleanup();
    api.remoteAccess = { ...api.remoteAccess, displayTokenMade: "2026-12-18T12:00:00Z" };
    section = await openRemoteSettings();
    expect(within(display(section)).getAllByRole("button").map((b) => b.textContent)).toEqual(["Revoke the display link"]);
    expect(within(display(section)).queryByRole("link", { name: /Show the display link/ })).not.toBeInTheDocument();
  });

  it("sends the new link to the workers that have an old one, and names one it couldn't reach", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    api.remoteAccess = { ...api.remoteAccess, oldDisplays: ["pi", "shelf"] };
    api.displayLinksSent = { sent: ["pi"], failed: [{ worker: "shelf", error: "No route to host" }] };
    const section = await openRemoteSettings();
    press(section, "Send the new link to pi and shelf");
    expect(await within(section).findByText("Not sent to shelf: No route to host")).toBeVisible();
    expect(within(section).getByText("Sent to pi.")).toBeVisible();
    expect(await within(section).findByRole("button", { name: "Send the new link to shelf" })).toBeVisible();
    // What was sent was the link before: once that is revoked too, it isn't said any more.
    press(section, "Revoke the display link");
    await waitFor(() => expect(within(section).queryByText("Sent to pi.")).not.toBeInTheDocument());
  });

  it("creates the display link once the Mac confirms it, and then opens its page", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api);
    const section = await openRemoteSettings();
    expect(within(section).getByRole("link", { name: "Learn more about the wall display" })).toHaveAttribute("href", "https://codefactory.cloud/docs/wall-display/");
    press(section, "Create a display link");
    const waiting = await within(section).findByRole("status");
    expect(waiting).toHaveTextContent(/Waiting for confirmation/);
    expect(waiting).toHaveTextContent(/Create a display token.*private repos' titles included.*unencrypted/);
    expect(within(section).queryByRole("link", { name: /Show the display link/ })).not.toBeInTheDocument();
    api.remoteAccess = { ...api.remoteAccess, pending: null, displayTokenMade: "2026-12-18T12:00:00Z" };
    await poll();
    expect(await within(section).findByText("Confirmed on the Mac: the display link is ready.")).toBeInTheDocument();
    expect(within(section).getByRole("link", { name: /Show the display link/ })).toHaveAttribute("href", `/display-link?token=${FAKE_TOKEN}`);
  });

  it("says a replacement that was declined changed nothing", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    const section = await openRemoteSettings();
    press(section, "Replace the display link");
    expect(await within(section).findByRole("status")).toHaveTextContent(/every wall display stops/);
    api.remoteAccess = { ...api.remoteAccess, pending: null };
    await poll();
    expect(await within(section).findByText(/Not confirmed/)).toBeInTheDocument();
  });

  it("revokes at once, a waiting replacement with it", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    const section = await openRemoteSettings();
    press(section, "Replace the display link");
    await within(section).findByText(/Waiting for confirmation/);
    press(section, "Revoke the display link");
    expect(await within(section).findByText(/^Revoked:/)).toBeInTheDocument();
    expect(within(section).queryByText(/Waiting for confirmation/)).not.toBeInTheDocument();
    expect(within(display(section)).getByRole("button", { name: "Create a display link" })).toBeInTheDocument();
    expect(api.calls.at(-2)).toMatchObject({ method: "POST", path: "/api/display-token/revoke" });
  });

  it("doesn't say a replacement was confirmed when another tab revoked the link", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    const section = await openRemoteSettings();
    press(section, "Replace the display link");
    await within(section).findByText(/Waiting for confirmation/);
    api.remoteAccess = { ...api.remoteAccess, pending: null, displayTokenMade: undefined };
    await poll();
    expect(await within(section).findByText(/Not confirmed/)).toBeInTheDocument();
  });

  it("has the night hours, which turn on without a confirmation", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api);
    const section = await openRemoteSettings();
    fireEvent.click(within(display(section)).getByRole("switch", { name: "Night hours" }));
    expect(await within(display(section)).findByLabelText("From")).toHaveValue("22:00");
    expect(within(section).queryByText(/Waiting for confirmation/)).not.toBeInTheDocument();
  });

  it("isn't there on a remote device", async () => {
    const api = installFakeApi(state({ accounts: [], remote: remoteOf({ level: "LAN", remote: true }) }));
    lanOn(api);
    api.remoteAccess = { ...api.remoteAccess, canEdit: false };
    const section = await openRemoteSettings();
    expect(within(section).queryByRole("region", { name: "Wall display" })).not.toBeInTheDocument();
  });
});
