import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { remote, repo, state } from "./test/builders";
import { account } from "./test/builders";
import { screenWidth } from "./test/screen";
import { repoCard } from "./test/views";

const work = account({
  name: "work",
  configDir: "/Users/me/.claude-work",
  plan: "team",
  loginEndsAt: "2027-02-01T00:00:00Z",
});

const twoRepos = state({ repos: [repo("acme/widgets"), repo("acme/gears")], accounts: [work] });

const settings = () => screen.queryByRole("dialog", { name: "Settings" });

describe("Settings", () => {
  it("opens from the link the menu bar's Settings… opens, with the token taken and kept", async () => {
    const api = installFakeApi(twoRepos);
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    expect(dialog).toHaveAttribute("open");
    expect(window.location.hash).toBe("#/settings");
    expect(api.calls[0]).toEqual({ method: "GET", path: "/api/state", token: FAKE_TOKEN });
  });

  it("stays shut on its route when there is no token, or the page failed to load, so the reason shows", async () => {
    installFakeApi(twoRepos);
    window.history.replaceState(null, "", "/#/settings");
    const first = render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/open the link Code Factory printed/i);
    expect(settings()).not.toBeInTheDocument();
    first.unmount();

    const api = installFakeApi(twoRepos);
    api.fail = { status: 500, error: "config: unreadable" };
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings`);
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent("config: unreadable");
    expect(settings()).not.toBeInTheDocument();
  });

  it("shows the accounts and lists the repos, each opening its own Settings modal", async () => {
    installFakeApi(twoRepos);
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    expect(within(dialog).getByRole("region", { name: "Accounts" })).toHaveTextContent("work");
    fireEvent.click(within(dialog).getByRole("tab", { name: "Repos" }));
    const repos = within(dialog).getByRole("list", { name: "Repos" });
    expect(within(repos).getAllByRole("listitem").map((li) => li.textContent)).toEqual([
      expect.stringContaining("acme/widgets"),
      expect.stringContaining("acme/gears"),
    ]);
    fireEvent.click(within(repos).getByRole("button", { name: "Settings for acme/gears" }));
    const inner = screen.getByRole("dialog", { name: "Settings for acme/gears" });
    expect(within(inner).getByLabelText("Folder")).toHaveValue("/code/gears");

    // Esc in the repo's modal closes only that one.
    fireEvent(inner, new Event("cancel", { cancelable: true }));
    expect(screen.queryByRole("dialog", { name: "Settings for acme/gears" })).not.toBeInTheDocument();
    await act(() => new Promise((r) => setTimeout(r, 10)));
    expect(window.location.hash).toBe("#/settings/repos");
    expect(settings()).toBeInTheDocument();
  });

  it.each([1280, 390])("shows Code Factory's version whichever tab is open, %ipx wide", async (width) => {
    screenWidth(width);
    installFakeApi({ ...twoRepos, version: "v1.2.3" });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    expect(await within(dialog).findByText("Code Factory v1.2.3")).toBeVisible();
    fireEvent.click(within(dialog).getByRole("tab", { name: "Repos" }));
    expect(within(dialog).getByText("Code Factory v1.2.3")).toBeVisible();
  });

  it("shows the header's button as a gear named Settings, with no text", async () => {
    installFakeApi(twoRepos);
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await repoCard("acme/widgets");

    const button = within(screen.getByRole("banner")).getByRole("button", { name: "Settings" });
    expect(button).toHaveAttribute("title", "Settings");
    expect(button.querySelector("svg")).toBeInTheDocument();
    expect(button).toHaveTextContent(/^$/);
  });

  it("opens from the header's button, which sets the route, and closing clears it", async () => {
    const api = installFakeApi(twoRepos);
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await repoCard("acme/widgets");
    expect(settings()).not.toBeInTheDocument();

    fireEvent.click(within(screen.getByRole("banner")).getByRole("button", { name: "Settings" }));
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    expect(window.location.hash).toBe("#/settings");

    fireEvent.click(within(dialog).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(settings()).not.toBeInTheDocument());
    expect(window.location.hash).not.toContain("settings");

    // Esc closes it too, and the token is still sent after going in and out.
    fireEvent.click(within(screen.getByRole("banner")).getByRole("button", { name: "Settings" }));
    fireEvent(await screen.findByRole("dialog", { name: "Settings" }), new Event("cancel", { cancelable: true }));
    await waitFor(() => expect(settings()).not.toBeInTheDocument());
    expect(window.location.hash).not.toContain("settings");
    fireEvent.click(within(screen.getByRole("banner")).getByRole("button", { name: "Pause all starting" }));
    await act(async () => {});
    expect(api.calls.length).toBeGreaterThan(1);
    expect(api.calls.every((c) => c.token === FAKE_TOKEN)).toBe(true);
  });

  it("reads the Code Factory Cloud status again on reopening, rather than show the last one", async () => {
    const api = installFakeApi(twoRepos);
    api.cloud = { ...api.cloud, signedIn: true, account: { login: "alice", id: 1, relay: true } };
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/cloud`);
    render(<App />);
    const cloud = () => within(screen.getByRole("dialog", { name: "Settings" })).getByRole("region", { name: "Code Factory Cloud" });
    await within(await screen.findByRole("dialog", { name: "Settings" })).findByRole("region", { name: "Code Factory Cloud" });
    expect(await within(cloud()).findByText("alice")).toBeInTheDocument();
    fireEvent.click(within(screen.getByRole("dialog", { name: "Settings" })).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(settings()).not.toBeInTheDocument());

    let answer = () => {};
    api.holdCloud = new Promise((r) => (answer = r));
    api.cloud = { signedIn: false, accountPage: api.cloud.accountPage };
    fireEvent.click(within(screen.getByRole("banner")).getByRole("button", { name: "Settings" }));
    const reopened = await screen.findByRole("dialog", { name: "Settings" });
    fireEvent.click(within(reopened).getByRole("tab", { name: "Cloud" }));
    await within(reopened).findByRole("region", { name: "Code Factory Cloud" });
    expect(cloud()).toHaveTextContent("Loading…");
    expect(cloud()).not.toHaveTextContent("alice");
    await act(async () => answer());
    expect(await within(cloud()).findByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  it("reopens on a reload with the route, and the plain console link opens the main page", async () => {
    installFakeApi(twoRepos);
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    const first = render(<App />);
    await repoCard("acme/widgets");
    expect(settings()).not.toBeInTheDocument();
    first.unmount();

    window.history.replaceState(null, "", "/#/settings");
    const api = installFakeApi(twoRepos);
    render(<App />);
    expect(await screen.findByRole("dialog", { name: "Settings" })).toHaveAttribute("open");
    await repoCard("acme/widgets");
    expect(api.calls.every((c) => c.token === FAKE_TOKEN)).toBe(true);
  });
  it("adds a repo from its Repos section, the new repo listed and Settings left open", async () => {
    const api = installFakeApi(twoRepos);
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    fireEvent.click(await within(dialog).findByRole("button", { name: "Add repo" }));
    const adding = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.change(within(adding).getByLabelText("GitHub name"), { target: { value: "acme/sprockets" } });
    fireEvent.click(within(adding).getByRole("button", { name: "Add" }));

    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Add repo" })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual(expect.objectContaining({ method: "POST", path: "/api/repos" }));
    const repos = within(screen.getByRole("dialog", { name: "Settings" })).getByRole("list", { name: "Repos" });
    expect(within(repos).getByText(/acme\/sprockets/)).toBeInTheDocument();
    expect(window.location.hash).toBe("#/settings/repos");
  });

  it("keeps Add repo open with the reason when the add is refused", async () => {
    const api = installFakeApi(twoRepos);
    api.addRepoRefusal = refusals.addRepoNotOnGitHub;
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    fireEvent.click(await within(dialog).findByRole("button", { name: "Add repo" }));
    const adding = screen.getByRole("dialog", { name: "Add repo" });
    fireEvent.change(within(adding).getByLabelText("GitHub name"), { target: { value: "acme/typo" } });
    fireEvent.click(within(adding).getByRole("button", { name: "Add" }));
    expect(await within(adding).findByRole("alert")).toHaveTextContent(refusals.addRepoNotOnGitHub.error);
    expect(screen.getByRole("dialog", { name: "Add repo" })).toBeInTheDocument();
    expect(settings()).toBeInTheDocument();
  });

  it("offers Add repo under the note when there are no repos", async () => {
    installFakeApi({ repos: [], accounts: [work] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    expect(await within(dialog).findByText("No repos in the config yet.")).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "Add repo" }));
    expect(screen.getByRole("dialog", { name: "Add repo" })).toBeInTheDocument();
  });
});

// open opens the console at route (after the token) and waits for the Settings modal.
async function open(route: string) {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&${route}`);
  render(<App />);
  return screen.findByRole("dialog", { name: "Settings" });
}

const selected = (dialog: HTMLElement) => within(dialog).getByRole("tab", { selected: true });

describe("Settings tabs", () => {
  it.each([
    ["/settings", "Accounts"],
    ["/settings/accounts", "Accounts"],
    ["/settings/foo", "Accounts"],
    ["/settings/repos", "Repos"],
    ["/settings/workers", "Workers"],
    ["/settings/remote", "Remote access"],
    ["/settings/wall-display", "Wall display"],
    ["/settings/cloud", "Cloud"],
  ])("opens %s on its tab, %s", async (route, tab) => {
    installFakeApi(twoRepos);
    const dialog = await open(route);
    await waitFor(() => expect(selected(dialog)).toHaveAccessibleName(tab)); // Cloud: once the state says it is there
    expect(selected(dialog)).toHaveFocus();
    expect(await within(dialog).findByRole("tabpanel", { name: tab })).toBeInTheDocument();
  });

  it.each([
    ["on a remote device while the Mac is signed out", remote({ level: "LAN", remote: true, terminal: false }), "Remote access"],
    ["while Code Factory Cloud has no address", remote({ cloudAvailable: false }), "Wall display"],
  ])("has no Cloud tab %s: its route opens the first", async (_, r, last) => {
    const api = installFakeApi({ ...twoRepos, remote: r });
    const dialog = await open("/settings/cloud");
    expect(await within(dialog).findByRole("region", { name: "Accounts" })).toBeInTheDocument();
    await waitFor(() => expect(api.calls.some((c) => c.path === "/api/state")).toBe(true));
    await act(async () => {});
    expect(selected(dialog)).toHaveAccessibleName("Accounts");
    expect(within(dialog).getAllByRole("tab").map((t) => t.textContent)).toEqual(["Accounts", "Repos", "Workers", ...new Set(["Remote access", last])]);
    fireEvent.keyDown(selected(dialog), { key: "End" });
    expect(selected(dialog)).toHaveAccessibleName(last);
    expect(api.calls.some((c) => c.path.startsWith("/api/cloud"))).toBe(false);
  });

  it("has a tablist of Accounts, Repos, Workers, Remote access, Wall display and Cloud, each tab controlling the one panel", async () => {
    installFakeApi(twoRepos);
    const dialog = await open("/settings/workers");
    await within(dialog).findByRole("tab", { name: "Cloud" });
    const tabs = within(within(dialog).getByRole("tablist")).getAllByRole("tab");
    expect(tabs.map((t) => t.textContent)).toEqual(["Accounts", "Repos", "Workers", "Remote access", "Wall display", "Cloud"]);
    const panels = within(dialog).getAllByRole("tabpanel");
    expect(panels).toHaveLength(1);
    const panel = panels[0]!;
    const workers = tabs[2]!;
    expect(workers).toHaveAttribute("aria-controls", panel.id);
    expect(panel).toHaveAttribute("aria-labelledby", workers.id);
    expect(tabs.map((t) => t.tabIndex)).toEqual([-1, -1, 0, -1, -1, -1]);
    // Only the open tab's section is there.
    expect(await within(panel).findByRole("region", { name: "Workers" })).toBeInTheDocument();
    expect(within(dialog).queryByRole("region", { name: "Accounts" })).not.toBeInTheDocument();
    expect(within(dialog).queryByRole("region", { name: "Remote access" })).not.toBeInTheDocument();
    // Opening puts focus on the open tab, not the first.
    expect(workers).toHaveFocus();
  });

  it("keeps an edit not yet saved across a switch to another tab and back, by click or by swipe", async () => {
    installFakeApi(twoRepos);
    const dialog = await open("/settings/workers");
    fireEvent.click(await within(dialog).findByRole("button", { name: "Add a machine" }));
    fireEvent.click(await within(dialog).findByRole("button", { name: "Use an SSH alias instead" }));
    const addWorker = await within(dialog).findByRole("form", { name: "Add worker" });
    fireEvent.change(within(addWorker).getByLabelText("SSH alias"), { target: { value: "cf-half-typed" } });

    fireEvent.click(within(dialog).getByRole("tab", { name: "Remote access" }));
    fireEvent.click(await within(dialog).findByRole("radio", { name: /^Your own hostname/ }));
    const hostname = within(dialog).getByLabelText("Hostname");
    fireEvent.change(hostname, { target: { value: "half.example.net" } });
    // The Workers panel is hidden, not gone: one panel shown, still the tab's own.
    expect(within(dialog).getAllByRole("tabpanel")).toEqual([within(dialog).getByRole("tabpanel", { name: "Remote access" })]);
    expect(within(dialog).queryByRole("form", { name: "Add worker" })).not.toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole("tab", { name: "Workers" }));
    const panel = within(dialog).getByRole("tabpanel", { name: "Workers" });
    expect(within(panel).getByLabelText("SSH alias")).toHaveValue("cf-half-typed");
    fireEvent.touchStart(panel, { touches: [{ clientX: 200, clientY: 300 }] });
    fireEvent.touchEnd(panel, { changedTouches: [{ clientX: 120, clientY: 300 }] });
    expect(window.location.hash).toBe("#/settings/remote");
    expect(within(within(dialog).getByRole("tabpanel", { name: "Remote access" })).getByLabelText("Hostname")).toHaveValue("half.example.net");
  });

  it("switches tab on a click, replacing the route, so Back closes Settings", async () => {
    installFakeApi(twoRepos);
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await repoCard("acme/widgets");
    fireEvent.click(within(screen.getByRole("banner")).getByRole("button", { name: "Settings" }));
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    const depth = window.history.length;

    fireEvent.click(within(dialog).getByRole("tab", { name: "Workers" }));
    expect(window.location.hash).toBe("#/settings/workers");
    expect(selected(dialog)).toHaveAccessibleName("Workers");
    fireEvent.click(within(dialog).getByRole("tab", { name: "Remote access" }));
    expect(window.location.hash).toBe("#/settings/remote");
    expect(await within(dialog).findByRole("region", { name: "Remote access" })).toBeInTheDocument();
    expect(window.history.length).toBe(depth);
  });

  it("moves between tabs with the arrow keys, Home and End, without wrapping", async () => {
    installFakeApi(twoRepos);
    const dialog = await open("/settings");
    const tablist = within(dialog).getByRole("tablist");
    const key = (k: string) => fireEvent.keyDown(document.activeElement!, { key: k });
    within(tablist).getByRole("tab", { name: "Accounts" }).focus();

    key("ArrowLeft");
    expect(selected(dialog)).toHaveAccessibleName("Accounts");
    key("ArrowRight");
    expect(selected(dialog)).toHaveAccessibleName("Repos");
    expect(selected(dialog)).toHaveFocus();
    expect(window.location.hash).toBe("#/settings/repos");
    await within(tablist).findByRole("tab", { name: "Cloud" });
    key("End");
    expect(selected(dialog)).toHaveAccessibleName("Cloud");
    expect(selected(dialog)).toHaveFocus();
    key("ArrowRight");
    expect(selected(dialog)).toHaveAccessibleName("Cloud");
    key("ArrowLeft");
    expect(selected(dialog)).toHaveAccessibleName("Wall display");
    key("Home");
    expect(selected(dialog)).toHaveAccessibleName("Accounts");
    expect(within(tablist).getAllByRole("tab").filter((t) => t.tabIndex === 0)).toEqual([selected(dialog)]);
  });

  it("shows the tab bar and the other tabs while the repos load, the Repos tab saying Loading…", async () => {
    const api = installFakeApi(twoRepos);
    let loaded = () => {};
    api.holdState = new Promise((r) => (loaded = r));
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/workers`);
    render(<App />);
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    expect(await within(dialog).findByRole("list", { name: "Machines" })).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("tab", { name: "Remote access" }));
    expect(await within(dialog).findByRole("switch", { name: /On this network/ })).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("tab", { name: "Repos" }));
    expect(within(dialog).getByRole("tabpanel", { name: "Repos" })).toHaveTextContent("Loading…");

    await act(async () => loaded());
    expect(await within(dialog).findByRole("list", { name: "Repos" })).toBeInTheDocument();
  });

  it("swipes to the next or previous tab on the panel, not from a field, a sideways scroller or a mostly vertical move", async () => {
    installFakeApi(twoRepos);
    const dialog = await open("/settings/workers");
    const panel = () => within(dialog).getByRole("tabpanel");
    const swipe = (on: Element, dx: number, dy = 0) => {
      fireEvent.touchStart(on, { touches: [{ clientX: 200, clientY: 300 }] });
      fireEvent.touchEnd(on, { changedTouches: [{ clientX: 200 + dx, clientY: 300 + dy }] });
    };
    await within(panel()).findByRole("list", { name: "Machines" });

    swipe(panel(), -80);
    expect(window.location.hash).toBe("#/settings/remote");
    await within(dialog).findByRole("tab", { name: "Cloud" });
    swipe(panel(), -80);
    expect(window.location.hash).toBe("#/settings/wall-display");
    swipe(panel(), -80);
    expect(window.location.hash).toBe("#/settings/cloud");
    swipe(panel(), -80); // the last tab: no wrap-around
    expect(window.location.hash).toBe("#/settings/cloud");
    swipe(panel(), 80);
    swipe(panel(), 80);
    expect(window.location.hash).toBe("#/settings/remote");
    swipe(panel(), 30); // too short
    expect(window.location.hash).toBe("#/settings/remote");
    swipe(panel(), 60, -90); // more up than sideways: a scroll
    expect(window.location.hash).toBe("#/settings/remote");
    fireEvent.click(await within(panel()).findByRole("radio", { name: /^Your own hostname/ }));
    swipe(within(panel()).getByLabelText("Hostname"), 80);
    expect(window.location.hash).toBe("#/settings/remote");
    swipe(within(dialog).getByRole("tablist"), 80);
    expect(window.location.hash).toBe("#/settings/remote");

    const wide = within(panel()).getByText(/Through your router, or a tunnel/);
    wide.style.overflowX = "auto";
    Object.defineProperty(wide, "scrollWidth", { value: 900 });
    Object.defineProperty(wide, "clientWidth", { value: 300 });
    swipe(wide, 80);
    expect(window.location.hash).toBe("#/settings/remote");

    swipe(panel(), 80);
    expect(window.location.hash).toBe("#/settings/workers");
  });

  it("fits the space above the on-screen keyboard, the focused field scrolled into view", async () => {
    installFakeApi(twoRepos);
    const vv = Object.assign(new EventTarget(), { height: 800, offsetTop: 0 });
    Object.defineProperty(window, "visualViewport", { value: vv, configurable: true });
    try {
      const dialog = await open("/settings/remote");
      expect(dialog.style.getPropertyValue("--vv-height")).toBe("800px");
      fireEvent.click(await within(dialog).findByRole("radio", { name: /^Your own hostname/ }));
      const field = within(dialog).getByLabelText("Hostname");
      let shown = 0;
      field.scrollIntoView = () => void shown++;
      field.focus();
      Object.assign(vv, { height: 420, offsetTop: 30 });
      act(() => void vv.dispatchEvent(new Event("resize")));
      expect(dialog.style.getPropertyValue("--vv-height")).toBe("420px");
      expect(dialog.style.getPropertyValue("--vv-top")).toBe("30px");
      expect(shown).toBe(1);

      fireEvent.click(within(dialog).getByRole("button", { name: "Close" }));
      await waitFor(() => expect(settings()).not.toBeInTheDocument());
      expect(dialog.style.getPropertyValue("--vv-height")).toBe("");
    } finally {
      Reflect.deleteProperty(window, "visualViewport");
    }
  });
});

describe("The model settings", () => {
  const reposTab = async () => {
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/repos`);
    render(<App />);
    return screen.findByRole("dialog", { name: "Settings" });
  };
  const modelOf = (name: string) => {
    fireEvent.click(within(settings()!).getByRole("button", { name: `Settings for ${name}` }));
    return screen.getByRole("dialog", { name: `Settings for ${name}` });
  };

  it("saves the default model as it is picked, and a repo's Default names it", async () => {
    const api = installFakeApi(twoRepos);
    const dialog = await reposTab();
    const pick = await within(dialog).findByRole("combobox", { name: "Default model" });
    expect(pick).toHaveValue("opus");
    let form = modelOf("acme/gears");
    expect(within(form).getByRole("combobox", { name: "Model" })).toHaveDisplayValue("Default (Opus)");
    fireEvent.click(within(form).getByRole("button", { name: "Cancel" }));

    fireEvent.change(pick, { target: { value: "sonnet" } });
    await waitFor(() => expect(pick).toBeEnabled());
    expect(pick).toHaveValue("sonnet");
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/default-model", token: FAKE_TOKEN, body: { model: "sonnet" } });
    form = modelOf("acme/gears");
    expect(within(form).getByRole("combobox", { name: "Model" })).toHaveDisplayValue("Default (Sonnet)");
  });

  it("pins a repo to a model, and takes it back to Default", async () => {
    const api = installFakeApi(twoRepos);
    await reposTab();
    for (const model of ["sonnet", ""] as const) {
      const form = modelOf("acme/gears");
      fireEvent.change(within(form).getByRole("combobox", { name: "Model" }), { target: { value: model } });
      fireEvent.click(within(form).getByRole("button", { name: "Save" }));
      await waitFor(() => expect(screen.queryByRole("dialog", { name: "Settings for acme/gears" })).not.toBeInTheDocument());
      expect(api.state.repos.find((r) => r.name === "acme/gears")?.model).toBe(model);
      expect(api.state.defaultModel).toBe("opus");
    }
  });

  it("can change both from a remote device", async () => {
    const api = installFakeApi({ ...twoRepos, remote: remote({ level: "LAN", remote: true, terminal: false }) });
    const dialog = await reposTab();
    const pick = await within(dialog).findByRole("combobox", { name: "Default model" });
    fireEvent.change(pick, { target: { value: "sonnet" } });
    await waitFor(() => expect(api.state.defaultModel).toBe("sonnet"));
    const form = modelOf("acme/gears");
    fireEvent.change(within(form).getByRole("combobox", { name: "Model" }), { target: { value: "opus" } });
    fireEvent.click(within(form).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.state.repos.find((r) => r.name === "acme/gears")?.model).toBe("opus"));
  });

  it("says why the default model was refused, and shows the one it still is", async () => {
    const api = installFakeApi(twoRepos);
    api.defaultModelRefusal = refusals.defaultModelUnknown;
    const dialog = await reposTab();
    const pick = await within(dialog).findByRole("combobox", { name: "Default model" });
    fireEvent.change(pick, { target: { value: "sonnet" } });
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(refusals.defaultModelUnknown.error);
    expect(pick).toHaveValue("opus");
  });
});
