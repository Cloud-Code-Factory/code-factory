import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { StrictMode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { LoginState, RepoState } from "./api";
import { App } from "./App";
import { followPoll } from "./follow";
import { SignIn } from "./SignIn";
import { takeToken } from "./token";
import { FAKE_LOGIN_URL, FAKE_TOKEN, type FakeApi, installFakeApi, loginKey } from "./test/fakeApi";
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

// signedInHere gives the browser the console's token, for a Sign in shown without the App that takes it from the link.
function signedInHere() {
  openLink();
  takeToken();
}

// opensNoTab is for the Mac's own accounts: claude opens the browser there itself.
function opensNoTab() {
  const open = vi.spyOn(window, "open").mockReturnValue(null);
  return () => expect(open).not.toHaveBeenCalled();
}

describe("Sign in", () => {
  it("signs an account whose login ended in from Settings: the link, a code, then its plan with no reload", async () => {
    const noTab = opensNoTab();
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

    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "abc#123" } });
    fireEvent.click(within(w).getByRole("button", { name: "Send code" }));
    expect(api.calls).toContainEqual({
      method: "POST",
      path: "/api/login/code",
      token: FAKE_TOKEN,
      body: { configDir: "/Users/me/.claude-work", code: "abc#123" },
    });
    await waitFor(() => expect(w).toHaveTextContent("pro"));
    expect(w).not.toHaveTextContent("isn't signed in");
    expect(within(w).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
    noTab();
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
    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "abc#123" } });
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
    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "bad#code" } });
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
    fireEvent.change(within(w).getByRole("textbox", { name: "Code" }), { target: { value: "abc#123" } });
    const reads = () => api.calls.filter((c) => c.method === "GET" && c.path === "/api/login").length;
    api.fail = { status: 409, error: "not now" };
    fireEvent.click(within(w).getByRole("button", { name: button }));
    await waitFor(() => expect(within(w).getByRole("button", { name: button })).toBeEnabled());
    api.fail = undefined;
    const refused = reads();
    await waitFor(() => expect(reads()).toBeGreaterThan(refused + 3));
    expect(within(w).getByRole("alert")).toHaveTextContent("not now");
    expect(within(w).getByRole("textbox", { name: "Code" })).toHaveValue("abc#123");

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

describe("The code claude.ai shows", () => {
  beforeEach(signedInHere);
  const codeBox = () => screen.getByRole("textbox", { name: "Code" });

  async function waiting(worker?: string) {
    vi.spyOn(window, "open").mockReturnValue(null);
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    render(<SignIn configDir="~/.claude-work" worker={worker} />);
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await screen.findByRole("link", { name: /sign-in page/ });
    const sent = () => api.calls.filter((c) => c.path === "/api/login/code").map((c) => (c.body as { code: string }).code);
    const send = (code: string) => {
      fireEvent.change(codeBox(), { target: { value: code } });
      fireEvent.click(screen.getByRole("button", { name: "Send code" }));
    };
    return { sent, send };
  }

  it.each(["abc", "#abc", "abc#", "a#b#c", "a b#c"])("isn't sent as %j, which stays in the box with why, until a good one is", async (code) => {
    const { sent, send } = await waiting();
    send(code);
    expect(await screen.findByRole("alert")).toHaveTextContent("isn't the full code. Copy all of it, including the # in the middle.");
    expect(codeBox()).toHaveValue(code);
    await waitFor(() => expect(screen.getByRole("button", { name: "Send code" })).toBeEnabled());
    expect(sent()).toEqual([]);

    send("abc#def");
    await waitFor(() => expect(sent()).toEqual(["abc#def"]));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("is checked on a worker too, and sent without the whitespace around it", async () => {
    const { sent, send } = await waiting("cf-linux");
    send("abc");
    expect(await screen.findByRole("alert")).toHaveTextContent("isn't the full code");
    await waitFor(() => expect(screen.getByRole("button", { name: "Send code" })).toBeEnabled());
    send(" abc#def ");
    await waitFor(() => expect(sent()).toEqual(["abc#def"]));
  });
});

// fakeTab is a tab window.open gives: where it goes is in went.
function fakeTab() {
  const went: string[] = [];
  const tab = {
    closed: false,
    opener: window as unknown,
    close: vi.fn(() => void (tab.closed = true)),
    location: {
      replace: (url: string) => {
        expect(tab.opener).toBeNull();
        went.push(url);
      },
    },
  };
  return { tab, went };
}

describe("The claude.ai page on a worker's Sign in", () => {
  beforeEach(signedInHere);
  const key = loginKey("cf-linux", "~/.claude-work");
  const starting: LoginState = { worker: "cf-linux", configDir: "~/.claude-work", phase: "starting" };
  const page = <SignIn configDir="~/.claude-work" worker="cf-linux" />;

  // clicked is Sign in clicked, on a sign-in under way that has no link yet: the tab is open, and blank.
  async function clicked() {
    const { tab, went } = fakeTab();
    const open = vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    const shown = render(page);
    const button = await screen.findByRole("button", { name: "Sign in" });
    api.logins = { [key]: starting };
    fireEvent.click(button);
    expect(open).toHaveBeenCalledTimes(1); // in the click itself, or a popup blocker stops it
    expect(await screen.findByText("Starting the sign-in…")).toBeInTheDocument();
    expect(went).toEqual([]);
    const reads = () => api.calls.filter((c) => c.method === "GET" && c.path === "/api/login").length;
    const readOn = async () => {
      const before = reads();
      await waitFor(() => expect(reads()).toBeGreaterThan(before + 2));
    };
    const linked = () => (api.logins = { [key]: { ...starting, phase: "waiting", url: FAKE_LOGIN_URL } });
    return { api, tab, went, open, shown, readOn, linked };
  }

  it("opens in one tab in the click, which goes to the link once it is known, with no opener", async () => {
    const { tab, went, open, readOn, linked } = await clicked();
    linked();
    expect(await screen.findByRole("link", { name: /sign-in page/ })).toHaveAttribute("href", FAKE_LOGIN_URL);
    expect(went).toEqual([FAKE_LOGIN_URL]);
    await readOn();
    expect(went).toEqual([FAKE_LOGIN_URL]);
    expect(open).toHaveBeenCalledTimes(1);

    // Once it has gone there the tab is the operator's: canceling leaves it.
    fireEvent.click(screen.getByRole("button", { name: "Cancel sign-in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("canceled");
    expect(tab.close).not.toHaveBeenCalled();
  });

  it("opens for a click that rejoins one already waiting, but not for one taken on again without a click", async () => {
    const { shown, open, went, linked } = await clicked();
    linked();
    await screen.findByRole("link", { name: /sign-in page/ });
    shown.unmount();
    render(page);
    await screen.findByRole("link", { name: /sign-in page/ });
    expect(open).toHaveBeenCalledTimes(1);
    expect(went).toHaveLength(1);
  });

  it("goes to the link at once when the click rejoins a sign-in that has it", async () => {
    const { tab, went } = fakeTab();
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    render(page);
    await waitFor(() => expect(api.calls).toHaveLength(1)); // it looked, and found none
    api.logins = { [key]: { ...starting, phase: "waiting", url: FAKE_LOGIN_URL } };
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(went).toEqual([FAKE_LOGIN_URL]));
    expect(api.loginRuns).toBe(0);
  });

  it("opens again for Sign in again after one that failed", async () => {
    const { api, went, open, linked } = await clicked();
    linked();
    await screen.findByRole("link", { name: /sign-in page/ });
    api.logins = { [key]: { ...starting, phase: "failed", url: FAKE_LOGIN_URL, error: "the sign-in timed out" } };
    const again = await screen.findByRole("button", { name: "Sign in" });
    const second = fakeTab();
    open.mockReturnValue(second.tab as unknown as Window);
    fireEvent.click(again);
    await waitFor(() => expect(second.went).toEqual([FAKE_LOGIN_URL]));
    expect(second.tab.close).not.toHaveBeenCalled();
    expect(went).toHaveLength(1);
  });

  it("closes the blank tab when the sign-in fails before its link", async () => {
    const { api, tab, went } = await clicked();
    api.logins = { [key]: { ...starting, phase: "failed", error: "ssh cf-linux didn't get through" } };
    expect(await screen.findByRole("alert")).toHaveTextContent("didn't get through");
    expect(tab.close).toHaveBeenCalledTimes(1);
    expect(went).toEqual([]);
  });

  it("closes the blank tab when the sign-in is canceled before its link", async () => {
    const { tab, went } = await clicked();
    fireEvent.click(screen.getByRole("button", { name: "Cancel sign-in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("canceled");
    expect(tab.close).toHaveBeenCalledTimes(1);
    expect(went).toEqual([]);
  });

  it.each([
    ["ended at once", (api: FakeApi) => void (api.loginRefusal = "no such worker")],
    ["was refused", (api: FakeApi) => void (api.fail = { status: 500, error: "no such worker" })],
  ])("closes the blank tab when the start %s", async (_, refuse) => {
    const { tab, went } = fakeTab();
    vi.spyOn(window, "open").mockReturnValue(tab as unknown as Window);
    const api = installFakeApi({ repos: [repo], accounts: [personal, ended] });
    render(page);
    await waitFor(() => expect(api.calls).toHaveLength(1));
    refuse(api);
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("no such worker");
    await waitFor(() => expect(tab.close).toHaveBeenCalledTimes(1));
    expect(went).toEqual([]);
  });

  it("closes the blank tab when Sign in goes from the page before the link", async () => {
    const { tab, shown } = await clicked();
    shown.unmount();
    expect(tab.close).toHaveBeenCalledTimes(1);
  });

  it("carries on when the operator closed the tab before the link", async () => {
    const { tab, went, linked } = await clicked();
    tab.closed = true;
    linked();
    expect(await screen.findByRole("textbox", { name: "Code" })).toBeInTheDocument();
    expect(went).toEqual([]);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("shows the link and the code box with no error when the browser gives no tab", async () => {
    vi.spyOn(window, "open").mockReturnValue(null);
    installFakeApi({ repos: [repo], accounts: [personal, ended] });
    render(page);
    fireEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("link", { name: /sign-in page/ })).toHaveAttribute("href", FAKE_LOGIN_URL);
    expect(screen.getByRole("textbox", { name: "Code" })).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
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
    const noTab = opensNoTab();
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
    fireEvent.change(within(wizard).getByRole("textbox", { name: "Code" }), { target: { value: "abc#def" } });
    fireEvent.click(within(wizard).getByRole("button", { name: "Send code" }));
    expect(await within(wizard).findByText(/Found your Claude login \(~\/\.claude\), on the pro plan/)).toBeInTheDocument();
    noTab();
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
