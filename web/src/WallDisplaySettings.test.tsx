import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { RemoteSettings, Worker } from "./api";
import { followPoll } from "./follow";
import { remote as remoteOf, state, worker, workers } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";

const noRepos = state({ accounts: [] });
const linux = { status: "ready", os: "linux", arch: "arm64", cpus: 4, checked: "2026-12-18T12:00:00Z" } as const;

beforeEach(() => {
  window.localStorage.clear();
  followPoll.ms = 10;
});

async function openTab() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/wall-display`);
  render(<App />);
  const section = await screen.findByRole("region", { name: "Wall display" });
  await waitFor(() => expect(within(section).queryByText("Loading…")).not.toBeInTheDocument());
  return section;
}
const settingsOf = (more: Partial<RemoteSettings> = {}): RemoteSettings => ({
  level: "", hostname: "", port: 443, listenPort: 0, certFile: "", keyFile: "", allowTerminal: false, trustForwardedFor: false, ...more,
});
const lanOn = (api: FakeApi, displayTokenMade?: string) => {
  api.remoteAccess = { ...api.remoteAccess, settings: settingsOf({ level: "LAN" }), displayTokenMade };
};
const press = (section: HTMLElement, name: string) => fireEvent.click(within(section).getByRole("button", { name }));
const poll = () => act(() => new Promise((r) => setTimeout(r, 2100)));
const posts = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "POST" && c.path === path).map((c) => c.body);

describe("what every wall display shares", () => {
  it("needs the LAN level, though a token there can still be revoked", async () => {
    const api = installFakeApi(noRepos);
    let section = await openTab();
    expect(section).toHaveTextContent("It needs On this network: turn that on and save it in Remote access first.");
    expect(within(section).queryByRole("button")).not.toBeInTheDocument();
    expect(within(section).queryByRole("switch")).not.toBeInTheDocument();
    cleanup();
    api.remoteAccess = { ...api.remoteAccess, displayTokenMade: "2026-12-18T12:00:00Z" };
    section = await openTab();
    expect(within(section).getAllByRole("button").map((b) => b.textContent)).toEqual(["Revoke the display link"]);
    expect(within(section).queryByRole("link", { name: /Show the display link/ })).not.toBeInTheDocument();
  });

  it("sends the new link to the workers that have an old one, and names one it couldn't reach", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    api.remoteAccess = { ...api.remoteAccess, oldDisplays: ["pi", "shelf"] };
    api.displayLinksSent = { sent: ["pi"], failed: [{ worker: "shelf", error: "No route to host" }] };
    const section = await openTab();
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
    const section = await openTab();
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
    const section = await openTab();
    press(section, "Replace the display link");
    expect(await within(section).findByRole("status")).toHaveTextContent(/every wall display stops/);
    api.remoteAccess = { ...api.remoteAccess, pending: null };
    await poll();
    expect(await within(section).findByText(/Not confirmed/)).toBeInTheDocument();
  });

  it("revokes at once, a waiting replacement with it", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    const section = await openTab();
    press(section, "Replace the display link");
    await within(section).findByText(/Waiting for confirmation/);
    press(section, "Revoke the display link");
    expect(await within(section).findByText(/^Revoked:/)).toBeInTheDocument();
    expect(within(section).queryByText(/Waiting for confirmation/)).not.toBeInTheDocument();
    expect(within(section).getByRole("button", { name: "Create a display link" })).toBeInTheDocument();
    expect(api.calls.filter((c) => c.method === "POST").at(-1)?.path).toBe("/api/display-token/revoke");
  });

  it("doesn't say a replacement was confirmed when another tab revoked the link", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    const section = await openTab();
    press(section, "Replace the display link");
    await within(section).findByText(/Waiting for confirmation/);
    api.remoteAccess = { ...api.remoteAccess, pending: null, displayTokenMade: undefined };
    await poll();
    expect(await within(section).findByText(/Not confirmed/)).toBeInTheDocument();
  });

  it("shows a remote access change that waits, which a new link would drop", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api, "2026-12-18T12:00:00Z");
    api.remoteAccess = { ...api.remoteAccess, pending: { id: "c1", from: settingsOf({ level: "LAN" }), to: settingsOf({ level: "LAN", allowTerminal: true }) } };
    const section = await openTab();
    expect(within(section).getByText("Live terminal from other devices: not allowed → allowed")).toBeVisible();
    expect(section).toHaveTextContent("Replace the display link and this one, from Remote access, is dropped.");
    press(section, "Replace the display link");
    expect(await within(section).findByText(/every wall display stops/)).toBeVisible();
    expect(section).not.toHaveTextContent("is dropped");
  });

  it("has the night hours, which turn on without a confirmation", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api);
    const section = await openTab();
    fireEvent.click(within(section).getByRole("switch", { name: "Night hours" }));
    expect(await within(section).findByLabelText("From")).toHaveValue("22:00");
    expect(within(section).queryByText(/Waiting for confirmation/)).not.toBeInTheDocument();
  });

  it("has one Light or dark for every display, saved as it is picked, and says when it can't be", async () => {
    const api = installFakeApi(noRepos);
    lanOn(api);
    const section = await openTab();
    const theme = within(section).getByLabelText("Light or dark");
    expect(within(theme).getAllByRole("option").map((o) => o.textContent)).toEqual(["Match each screen's device", "Light", "Dark"]);
    expect(theme).toHaveDisplayValue("Match each screen's device");
    expect(section).toHaveTextContent("On a worker, the device is its desktop's light or dark setting.");
    fireEvent.change(theme, { target: { value: "dark" } });
    await waitFor(() => expect(theme).toBeEnabled());
    expect(theme).toHaveDisplayValue("Dark");
    expect(posts(api, "/api/display-theme")).toEqual([{ theme: "dark" }]);
    expect(within(section).queryByText(/Waiting for confirmation/)).not.toBeInTheDocument();
    api.fail = { status: 500, error: "the config can't be written" };
    fireEvent.change(theme, { target: { value: "light" } });
    expect(await within(section).findByText("the config can't be written")).toBeVisible();
    expect(theme).toHaveDisplayValue("Dark");
  });

  it("follows On this network turned on in Remote access meanwhile", async () => {
    const api = installFakeApi(noRepos);
    const section = await openTab();
    fireEvent.click(within(section).getByRole("link", { name: "Remote access" }));
    lanOn(api);
    fireEvent.click(screen.getByRole("tab", { name: "Wall display" }));
    expect(await within(section).findByRole("button", { name: "Create a display link" })).toBeVisible();
  });

  it("has no tab on a remote device, where its address opens the first", async () => {
    const api = installFakeApi(state({ accounts: [], remote: remoteOf({ level: "LAN", remote: true }) }));
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/wall-display`);
    render(<App />);
    expect(await screen.findByRole("tabpanel", { name: "Accounts" })).toBeVisible();
    await waitFor(() => expect(api.calls.some((c) => c.path === "/api/state")).toBe(true));
    await act(async () => {});
    expect(screen.getByRole("tab", { selected: true })).toHaveAccessibleName("Accounts");
    expect(screen.queryByRole("tab", { name: "Wall display" })).not.toBeInTheDocument();
  });
});

describe("the workers in Wall display", () => {
  const listed = () => within(screen.getByRole("region", { name: "Workers with a wall display" })).queryAllByRole("region").map((r) => r.getAttribute("aria-label"));
  const setup = () => screen.getByRole("region", { name: "Set up on a worker" });
  const fake = (...all: Worker[]) => {
    const api = installFakeApi(noRepos);
    api.workers = workers({ workers: all });
    return api;
  };

  it("lists each with a display, whatever its state, and offers only the others one can be set up on", async () => {
    fake(
      worker({ alias: "hall", readiness: linux, wallDisplay: "set-up" }),
      worker({ alias: "attic", readiness: { status: "unreachable", checked: linux.checked }, wallDisplay: "old-link" }),
      worker({ alias: "shed", readiness: linux, wallDisplay: "unfinished" }),
      worker({ alias: "pi", readiness: linux }),
      worker({ alias: "new", readiness: linux, settingUp: true }),
      worker({ alias: "mini", readiness: { ...linux, os: "darwin" } }),
      worker({ alias: "cloudy", readiness: linux, cloud: true }),
    );
    await openTab();
    expect(listed()).toEqual(["Wall display on hall", "Wall display on attic", "Wall display on shed"]);
    expect(within(within(setup()).getByLabelText("Worker")).getAllByRole("option").map((o) => o.textContent)).toEqual(["Choose a worker", "pi"]);
    expect(within(setup()).queryByRole("button")).not.toBeInTheDocument();
    fireEvent.change(within(setup()).getByLabelText("Worker"), { target: { value: "pi" } });
    expect(within(setup()).getByRole("button", { name: /^Set up/ })).toBeVisible();
  });

  it("says when one can't be asked how its display is", async () => {
    const api = fake(worker({ alias: "attic", readiness: { status: "unreachable", checked: linux.checked }, wallDisplay: "set-up" }));
    api.workerRefusal = { status: 502, error: "No route to host" };
    await openTab();
    expect(await screen.findByText(/^attic didn't say how its display is/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Check the display" }));
    expect(await screen.findByText("No route to host")).toBeVisible();
  });

  it("says what is needed with none to choose", async () => {
    fake(worker({ alias: "mini", readiness: { ...linux, os: "darwin" } }));
    await openTab();
    expect(setup()).toHaveTextContent(/There is no worker to set one up on\. It needs a Linux worker of your own with a screen/);
    expect(within(setup()).queryByLabelText("Worker")).not.toBeInTheDocument();
  });

  it("offers a worker once its first check is in", async () => {
    const api = fake(worker({ alias: "pi" }));
    await openTab();
    expect(within(setup()).queryByLabelText("Worker")).not.toBeInTheDocument();
    expect(setup()).toHaveTextContent("Checking the workers…");
    expect(setup()).not.toHaveTextContent("There is no");
    api.workers = workers({ workers: [worker({ alias: "pi", readiness: linux })] });
    expect(await within(setup()).findByRole("option", { name: "pi" }, { timeout: 3000 })).toBeInTheDocument();
  });
});
