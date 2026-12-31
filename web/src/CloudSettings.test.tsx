import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { DOCS } from "./docs";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { remote as remoteOf, state } from "./test/builders";

const noRepos = state({ accounts: [] });
const alice = { login: "alice", id: 1234, relay: true, relayHostname: "alice.relay.example", workers: true, workerLimit: 3 };

beforeEach(() => window.localStorage.clear());

// openCloudSettings opens Settings at the Cloud tab.
async function openCloudSettings() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/cloud`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  return within(dialog).findByRole("region", { name: "Code Factory Cloud" });
}

const item = (section: HTMLElement, name: string) => within(section).getByRole("listitem", { name });

const poll = () => act(() => new Promise((r) => setTimeout(r, 1100)));

describe("Code Factory Cloud settings", () => {
  it("says first that Code Factory is free, and what is paid, signed out too", async () => {
    installFakeApi(noRepos);
    const section = await openCloudSettings();
    await within(section).findByRole("button", { name: "Sign in" });
    expect(section.querySelector("p")).toHaveTextContent("Code Factory is free and needs no account.");
    expect(item(section, "Relay")).toHaveTextContent("Paid · subscription");
    expect(item(section, "Cloud workers")).toHaveTextContent("Paid · subscription plus usage");
    expect(section).not.toHaveTextContent("$"); // prices are on the pricing page only
    expect(item(section, "Relay")).toHaveTextContent("Open the console from anywhere");
    expect(item(section, "Cloud workers")).toHaveTextContent("Workers that Code Factory Cloud runs for you.");
    expect(section).not.toHaveTextContent(/included/i);
  });

  it("says nothing about the GitHub App or spend without cloud workers", async () => {
    const api = installFakeApi(noRepos);
    const account = { login: "bob", id: 2, relay: true, usageCents: 100, spendCapCents: 5000, app: { installed: false, repos: [], installUrl: "https://github.com/apps/x" } };
    api.cloud = { signedIn: true, account, accountPage: "https://cloud.example.net/account" };
    const section = await openCloudSettings();
    await within(section).findByText("bob");
    expect(section).not.toHaveTextContent(/GitHub App|repos|spend|this month/i);
    expect(within(section).queryByRole("link", { name: "Select repos" })).not.toBeInTheDocument();
  });

  it("shows a signed-in account as rows, without the text for someone deciding whether to sign up", async () => {
    const api = installFakeApi(noRepos);
    api.cloud = { signedIn: true, account: { ...alice, usageCents: 114, spendCapCents: 2500 }, accountPage: "https://cloud.example.net/account" };
    const section = await openCloudSettings();
    const account = await within(section).findByRole("listitem", { name: "Account" });
    expect(account).toHaveTextContent("alice");
    const link = within(account).getByRole("link", { name: "Your account" });
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(within(account).getByRole("button", { name: "Sign out" })).toBeInTheDocument();
    expect(within(section).getAllByRole("listitem").map((li) => li.getAttribute("aria-label"))).toEqual(["Account", "Relay", "Cloud workers"]);
    expect(section).not.toHaveTextContent(/is free|Paid|from anywhere|runs for you|Signed in as|Workers tab|to subscribe/);
  });

  it("doesn't say what the account includes when it couldn't be read", async () => {
    installFakeApi(noRepos).cloud = { signedIn: true, accountPage: "https://cloud.example.net/account", error: "connection refused" };
    const section = await openCloudSettings();
    expect(await within(section).findByRole("alert")).toHaveTextContent("connection refused");
    expect(within(section).getByRole("button", { name: "Sign out" })).toBeInTheDocument();
    expect(section).not.toHaveTextContent(/included/i);
  });

  it("says when signing out failed, and stays signed in", async () => {
    const api = installFakeApi(noRepos);
    api.cloud = { signedIn: true, account: alice, accountPage: "https://cloud.example.net/account" };
    const section = await openCloudSettings();
    const signOut = await within(section).findByRole("button", { name: "Sign out" });
    api.fail = { status: 500, error: "no answer" };
    fireEvent.click(signOut);
    expect(await within(section).findByRole("alert")).toHaveTextContent("no answer");
    expect(within(section).getByText("alice")).toBeInTheDocument();
    expectStatusLink(section);
  });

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
    expect(item(section, "Relay")).toHaveTextContent("alice.relay.example");
    expect(item(section, "Cloud workers")).toHaveTextContent("Up to 3 at once");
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
    expect(item(section, "Relay")).toHaveTextContent("Not included");
    expect(item(section, "Cloud workers")).toHaveTextContent("Not included");
    fireEvent.click(within(section).getByRole("button", { name: "Sign out" }));
    expect(await within(section).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(within(section).queryByText("bob")).not.toBeInTheDocument();
    expect(api.calls.some((c) => c.method === "POST" && c.path === "/api/cloud/sign-out")).toBe(true);
  });

  it("on a remote device only links to the account page, while the Mac is signed in", async () => {
    const accountPage = "https://cloud.example.net/account";
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false, cloudAccountPage: accountPage }) });
    const section = await openCloudSettings();
    expect(within(section).getByRole("link", { name: "Your account" })).toHaveAttribute("href", accountPage);
    expect(within(section).queryByRole("button")).not.toBeInTheDocument();
    expect(section).toHaveTextContent("Sign out on your Mac");
    expect(section).not.toHaveTextContent(/signed in/i); // the token may have been revoked since
    expect(api.calls.some((c) => c.path.startsWith("/api/cloud"))).toBe(false);
  });

  it("isn't on a remote device while the Mac is signed out, which never asks for it", async () => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    await within(dialog).findByRole("region", { name: "Remote access" });
    expect(within(dialog).queryByRole("tab", { name: "Cloud" })).not.toBeInTheDocument();
    await waitFor(() => expect(api.calls.some((c) => c.path.startsWith("/api/cloud"))).toBe(false));
  });
});

// expectStatusLink checks that the tab's last line links to the status page, in a new tab.
function expectStatusLink(section: HTMLElement) {
  const link = within(section).getByRole("link", { name: "Service status" });
  expect(link).toHaveAttribute("href", "https://status.codefactory.cloud");
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  expect(section.lastElementChild).toHaveTextContent(/^Service status$/);
  expect(section.lastElementChild).toContainElement(link);
}

describe("The link to Code Factory Cloud's status page", () => {
  const accountPage = "https://cloud.example.net/account";

  it("is there signed out, and during a sign-in", async () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    installFakeApi(noRepos);
    const section = await openCloudSettings();
    const signIn = await within(section).findByRole("button", { name: "Sign in" });
    expectStatusLink(section);
    fireEvent.click(signIn);
    await within(section).findByText("WDJB-MJHT");
    expectStatusLink(section);
    open.mockRestore();
  });

  it("is there signed in", async () => {
    installFakeApi(noRepos).cloud = { signedIn: true, account: alice, accountPage };
    const section = await openCloudSettings();
    await within(section).findByText("alice");
    expectStatusLink(section);
  });

  it("is there when Code Factory Cloud didn't answer", async () => {
    installFakeApi(noRepos).cloud = { signedIn: true, account: alice, accountPage, error: "connection refused" };
    const section = await openCloudSettings();
    expect(await within(section).findByRole("alert")).toHaveTextContent("Code Factory Cloud didn't answer: connection refused");
    expectStatusLink(section);
  });

  it("is there while the status loads, and when it couldn't be read", async () => {
    let fail = (_: Error) => {};
    installFakeApi(noRepos).holdCloud = new Promise((_, reject) => (fail = reject));
    const section = await openCloudSettings();
    expect(section).toHaveTextContent("Loading…");
    expectStatusLink(section);
    fail(new Error("no answer"));
    await within(section).findByRole("alert");
    expectStatusLink(section);
  });

  it("is there on a remote device", async () => {
    installFakeApi({ ...noRepos, remote: remoteOf({ level: "LAN", remote: true, terminal: false, cloudAccountPage: accountPage }) });
    expectStatusLink(await openCloudSettings());
  });
});

describe("The link to the cloud worker guide", () => {
  const accountPage = "https://cloud.example.net/account";
  const guide = { name: "How to set up a cloud worker" };

  it("is in the Cloud workers row of an account that includes them", async () => {
    installFakeApi(noRepos).cloud = { signedIn: true, account: alice, accountPage };
    const section = await openCloudSettings();
    await within(section).findByText("alice");
    const link = within(item(section, "Cloud workers")).getByRole("link", guide);
    expect(link).toHaveAttribute("href", `${DOCS}set-up-a-cloud-worker/`);
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("isn't there for an account without them", async () => {
    installFakeApi(noRepos).cloud = { signedIn: true, account: { ...alice, workers: false, workerLimit: 0 }, accountPage };
    const section = await openCloudSettings();
    await within(section).findByText("alice");
    expect(within(section).queryByRole("link", guide)).not.toBeInTheDocument();
  });

  it("isn't there signed out", async () => {
    installFakeApi(noRepos);
    const section = await openCloudSettings();
    await within(section).findByRole("button", { name: "Sign in" });
    expect(within(section).queryByRole("link", guide)).not.toBeInTheDocument();
  });
});

// What nothing may say while Code Factory Cloud has no address.
const mentions = /relay|Code Factory Cloud|Paid/i;

describe("Code Factory Cloud without an address", () => {
  const open = async (cloudAvailable: boolean, remote = false) => {
    const api = installFakeApi({ ...noRepos, remote: remoteOf({ cloudAvailable, remote, level: remote ? "LAN" : "" }) });
    if (remote) api.remoteAccess = { ...api.remoteAccess, canEdit: false };
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    await within(dialog).findByRole("switch", { name: /On this network/ });
    return { api, dialog };
  };

  it("isn't mentioned in Remote access, nor asked for", async () => {
    const { api, dialog } = await open(false);
    expect(within(dialog).queryByRole("tab", { name: "Cloud" })).not.toBeInTheDocument();
    expect(dialog).not.toHaveTextContent(mentions);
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

  it("has its tab once it has one", async () => {
    const { dialog } = await open(true);
    fireEvent.click(within(dialog).getByRole("tab", { name: "Cloud" }));
    expect(await within(dialog).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });
});
