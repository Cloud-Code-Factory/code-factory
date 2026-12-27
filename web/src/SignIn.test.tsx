import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { StrictMode } from "react";
import { beforeEach, describe, expect, it } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { followPoll } from "./follow";
import { SignIn } from "./SignIn";
import { FAKE_LOGIN_URL, FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { account, account as accountOf, repo as repoOf } from "./test/builders";

const repo: RepoState = repoOf("acme/widgets", { account: "work", auto: true, sessionsAtOnce: 1, slotsHeld: 0, pauses: [] });

const personal = account({ plan: "max" });

const ended = account({
  name: "work",
  configDir: "/Users/me/.claude-work",
  loggedIn: false,
  loginEnded: "the work account isn't signed in: use Sign in beside it in the console, and Auto resumes by itself",
  signIn: "the work account isn't signed in: use Sign in beside it in the console, and Auto resumes by itself",
});

// apiKey is signed in, but not with claude.ai: Sign in is offered, though its login hasn't ended (Auto doesn't pause).
const apiKey = account({
  name: "work",
  configDir: "/Users/me/.claude-work",
  signIn: 'the work account signs in with "api_key", not a claude.ai login, so no job runs on it: use Sign in beside it in the console',
});

function openSettingsLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings`);
}

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

async function workInSettings(): Promise<HTMLElement> {
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  return within(dialog).getByRole("listitem", { name: "work" });
}

beforeEach(() => {
  followPoll.ms = 10;
});

describe("Sign in", () => {
  it("signs an account whose login ended in from Settings: the link, a code, then its plan with no reload", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    expect(w).toHaveTextContent("isn't signed in");
    expect(w).not.toHaveTextContent("/login");
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));

    const link = await within(w).findByRole("link", { name: /sign-in page/ });
    expect(link).toHaveAttribute("href", FAKE_LOGIN_URL);
    expect(link).toHaveAttribute("target", "_blank");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/login", token: FAKE_TOKEN, body: { configDir: "/Users/me/.claude-work" } });

    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "abc-123" } });
    fireEvent.click(within(w).getByRole("button", { name: "Send code" }));
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/login/code",
      token: FAKE_TOKEN,
      body: { configDir: "/Users/me/.claude-work", code: "abc-123" },
    });
    await waitFor(() => expect(w).toHaveTextContent("pro"));
    expect(w).not.toHaveTextContent("isn't signed in");
    expect(within(w).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
  });

  it("rejoins the first Sign in when Settings is opened again and Sign in clicked a second time", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openLink();
    const first = render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Settings" }));
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });

    // Another tab, or the page loaded again, signs the same account in: it joins the run already going.
    first.unmount();
    openSettingsLink();
    render(<App />);
    const again = await workInSettings();
    fireEvent.click(within(again).getByRole("button", { name: "Sign in" }));
    await within(again).findByRole("link", { name: /sign-in page/ });
    expect(api.loginRuns).toBe(1);
  });

  it("offers Sign in, with its notice, for an account not signed in with claude.ai", async () => {
    installFakeApi({ repos: [repo], accounts: [personal, apiKey] });
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    expect(w).toHaveTextContent("not a claude.ai login");
    expect(within(w).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  it("takes no code and no Cancel once claude has signed in, while the account is checked", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    api.loginChecks = true;
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });
    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "abc-123" } });
    fireEvent.click(within(w).getByRole("button", { name: "Send code" }));
    expect(await within(w).findByText(/Checking the account/)).toBeInTheDocument();
    expect(within(w).queryByRole("textbox", { name: "Code" })).not.toBeInTheDocument();
    expect(within(w).queryByRole("button", { name: "Cancel sign-in" })).not.toBeInTheDocument();
    api.loginChecks = false;
    await waitFor(() => expect(w).toHaveTextContent("pro"));
  });

  it("shows why a sign-in failed, with claude's output, and offers Sign in again", async () => {
    installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });
    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "bad" } });
    fireEvent.click(within(w).getByRole("button", { name: "Send code" }));
    expect(await within(w).findByRole("alert")).toHaveTextContent("Invalid code");
    expect(within(w).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(within(w).queryByRole("link", { name: /sign-in page/ })).not.toBeInTheDocument();
  });

  it("reports a sign-in that timed out", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });
    api.logins = { "/Users/me/.claude-work": { configDir: "/Users/me/.claude-work", phase: "failed", error: "the sign-in timed out" } };
    expect(await within(w).findByRole("alert")).toHaveTextContent("the sign-in timed out");
  });

  it("reports a login that couldn't start", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    api.loginRefusal = "claude gave no sign-in link within 1m0s: claude: command not found";
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    expect(await within(w).findByRole("alert")).toHaveTextContent("no sign-in link within 1m0s");
  });

  it("takes a failed read's error away once the sign-in is read again", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });
    const reads = () => api.calls.filter((c) => c.method === "GET" && c.path === "/api/login").length;
    api.fail = { status: 502, error: "the connection dropped" };
    expect(await within(w).findByRole("alert")).toHaveTextContent("the connection dropped");
    const failing = reads();
    await waitFor(() => expect(reads()).toBeGreaterThan(failing + 1));
    expect(within(w).getByRole("alert")).toHaveTextContent("the connection dropped");
    api.fail = undefined;
    await waitFor(() => expect(within(w).queryByRole("alert")).not.toBeInTheDocument());
    expect(within(w).getByRole("link", { name: /sign-in page/ })).toBeInTheDocument();
  });

  it.each([
    ["a code", "Send code"],
    ["a Cancel", "Cancel sign-in"],
  ])("keeps saying why %s was refused through good reads, until the operator acts again", async (_, button) => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });
    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "abc-123" } });
    const reads = () => api.calls.filter((c) => c.method === "GET" && c.path === "/api/login").length;
    api.fail = { status: 409, error: "not now" };
    fireEvent.click(within(w).getByRole("button", { name: button }));
    await waitFor(() => expect(within(w).getByRole("button", { name: button })).toBeEnabled());
    api.fail = undefined;
    const refused = reads();
    await waitFor(() => expect(reads()).toBeGreaterThan(refused + 3));
    expect(within(w).getByRole("alert")).toHaveTextContent("not now");
    expect(within(w).getByRole("textbox", { name: "Code" })).toHaveValue("abc-123");

    fireEvent.click(within(w).getByRole("button", { name: "Send code" }));
    expect(within(w).queryByRole("alert")).not.toBeInTheDocument();
    await waitFor(() => expect(w).toHaveTextContent("pro"));
  });

  it("cancels a sign-in", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openSettingsLink();
    render(<App />);
    const w = await workInSettings();
    fireEvent.click(within(w).getByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });
    fireEvent.click(within(w).getByRole("button", { name: "Cancel sign-in" }));
    expect(await within(w).findByRole("alert")).toHaveTextContent("canceled");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/login/cancel", token: FAKE_TOKEN, body: { configDir: "/Users/me/.claude-work" } });
  });

  it("offers Sign in for an account just added in Settings, with no command to run", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal] });
    openSettingsLink();
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add account" }));
    const form = within(dialog).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    expect(form).not.toHaveTextContent("/login");
    expect(form).not.toHaveTextContent("CLAUDE_CONFIG_DIR=");
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "home" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "~/.claude-home" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    const added = await within(dialog).findByRole("group", { name: "Sign in home" });
    // Sign in shows once the check of the folder (GET /api/login/check) has answered: wait for it.
    fireEvent.click(await within(added).findByRole("button", { name: "Sign in" }));
    expect(await within(added).findByRole("link", { name: /sign-in page/ })).toHaveAttribute("href", FAKE_LOGIN_URL);
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/login", token: FAKE_TOKEN, body: { configDir: "~/.claude-home" } });
    fireEvent.click(within(added).getByRole("button", { name: "Done" }));
    await waitFor(() => expect(within(dialog).queryByRole("group", { name: "Sign in home" })).not.toBeInTheDocument());
  });
});

describe("Sign in that starts by itself", () => {
  it("starts once, also in StrictMode, which shows it twice", async () => {
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    openLink();
    render(
      <StrictMode>
        <App />
        <SignIn configDir="~/.claude-home" autoStart />
      </StrictMode>,
    );
    expect(await screen.findByRole("link", { name: /sign-in page/ })).toBeInTheDocument();
    expect(api.calls.filter((c) => c.method === "POST" && c.path === "/api/login")).toHaveLength(1);
  });
});

describe("Sign in in the setup wizard", () => {
  it("signs the default login (~/.claude) in when it isn't, then says it found it", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    api.defaultAccount = accountOf({ loggedIn: false });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    const notice = await within(wizard).findByText(/isn't signed in/);
    expect(notice).not.toHaveTextContent("/login");
    fireEvent.click(within(wizard).getByRole("button", { name: "Sign in" }));
    await within(wizard).findByRole("link", { name: /sign-in page/ });
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/login", token: FAKE_TOKEN, body: { configDir: "" } });
    fireEvent.change(within(wizard).getByRole("textbox", { name: "Code" }), { target: { value: "abc" } });
    fireEvent.click(within(wizard).getByRole("button", { name: "Send code" }));
    expect(await within(wizard).findByText(/Found your Claude login \(~\/\.claude\), on the pro plan/)).toBeInTheDocument();
  });

  it("signs a named account being added in, by its config folder", async () => {
    const api = installFakeApi({ config: { status: "missing" }, repos: [], accounts: [] });
    openLink();
    render(<App />);
    const wizard = await screen.findByRole("region", { name: "Set up Code Factory" });
    fireEvent.click(within(wizard).getByRole("button", { name: "Add another account" }));
    const form = within(wizard).getByRole("form", { name: "Add account" });
    fireEvent.click(within(form).getByRole("checkbox", { name: "Use a folder that's already signed in" }));
    expect(form).not.toHaveTextContent("/login");
    fireEvent.change(within(form).getByRole("textbox", { name: "Name" }), { target: { value: "work" } });
    fireEvent.change(within(form).getByRole("textbox", { name: "Config folder" }), { target: { value: "~/.claude-work" } });
    fireEvent.click(within(form).getByRole("button", { name: "Add" }));
    const w = within(wizard).getByRole("listitem", { name: "work" });
    fireEvent.click(await within(w).findByRole("button", { name: "Sign in" }));
    await within(w).findByRole("link", { name: /sign-in page/ });
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/login", token: FAKE_TOKEN, body: { configDir: "~/.claude-work" } });
  });
});
