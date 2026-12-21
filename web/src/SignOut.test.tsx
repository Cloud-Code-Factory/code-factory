import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { browserPush } from "./webPush";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { page } from "./token";
import type { RemoteStatus } from "./api";
import { passkey, remote as remoteOf, repo } from "./test/builders";

const widgets = repo("acme/widgets");
const internet = remoteOf({ level: "Internet", remote: true, terminal: false, push: true });
const ENDPOINT = "https://fcm.googleapis.com/fcm/send/abc";

beforeEach(() => window.localStorage.clear());

async function openRemoteTab(remote: RemoteStatus) {
  const api = installFakeApi({ repos: [widgets], remote });
  vi.spyOn(page, "protocol").mockReturnValue("https:");
  const go = vi.spyOn(page, "go").mockImplementation(() => {});
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
  const { unmount } = render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  await within(dialog).findByRole("region", { name: "Remote access" });
  return { api, go, dialog, unmount };
}

describe("Sign out", () => {
  it("on a device at the Internet level turns this browser's push notifications off, ends the session and goes to sign in", async () => {
    const order: string[] = [];
    let current: string | null = ENDPOINT;
    vi.spyOn(browserPush, "endpoint").mockImplementation(async () => current);
    vi.spyOn(browserPush, "unsubscribe").mockImplementation(async () => {
      order.push("unsubscribe");
      current = null;
    });
    const { api, go, dialog } = await openRemoteTab(internet);
    api.push.endpoints = [ENDPOINT];
    const section = within(dialog).getByRole("region", { name: "This device" });
    fireEvent.click(within(section).getByRole("button", { name: "Sign out" }));
    await waitFor(() => expect(go).toHaveBeenCalledWith("/login"));
    const paths = api.calls.filter((c) => c.method === "POST").map((c) => c.path);
    expect([...order, ...paths]).toEqual(["unsubscribe", "/api/push/unsubscribe", "/api/passkey/signout"]);
    expect(api.calls.find((c) => c.path === "/api/push/unsubscribe")?.body).toEqual({ endpoint: ENDPOINT });
    expect(api.push.endpoints).toEqual([]);
  });

  it("still signs out when turning push notifications off fails", async () => {
    vi.spyOn(browserPush, "endpoint").mockResolvedValue(ENDPOINT);
    vi.spyOn(browserPush, "unsubscribe").mockRejectedValue(new Error("the push service is down"));
    const { api, go, dialog } = await openRemoteTab(internet);
    fireEvent.click(within(dialog).getByRole("button", { name: "Sign out" }));
    await waitFor(() => expect(go).toHaveBeenCalledWith("/login"));
    expect(api.calls.some((c) => c.path === "/api/passkey/signout")).toBe(true);
  });

  it("skips push notifications when this browser has none on", async () => {
    vi.spyOn(browserPush, "endpoint").mockResolvedValue(null);
    const unsubscribe = vi.spyOn(browserPush, "unsubscribe");
    const { api, go, dialog } = await openRemoteTab(internet);
    fireEvent.click(within(dialog).getByRole("button", { name: "Sign out" }));
    await waitFor(() => expect(go).toHaveBeenCalledWith("/login"));
    expect(unsubscribe).not.toHaveBeenCalled();
    expect(api.calls.some((c) => c.path === "/api/push/unsubscribe")).toBe(false);
  });

  it("isn't offered at the LAN level or on the Mac, which have no passkey session", async () => {
    for (const remote of [
      remoteOf({ level: "LAN", remote: true, terminal: false }),
      remoteOf({ level: "Internet", internet: true }),
    ]) {
      const { dialog, unmount } = await openRemoteTab(remote);
      expect(within(dialog).queryByRole("button", { name: "Sign out" })).not.toBeInTheDocument();
      unmount();
    }
  });
});

describe("Sign out its devices", () => {
  it("shows beside Revoke for each approved passkey on the Mac's console, and ends its sessions", async () => {
    const api = installFakeApi({ repos: [widgets], remote: remoteOf({ level: "Internet", internet: true }) });
    api.passkeys = [
      passkey({
        id: "a1", name: "iPhone", address: "203.0.113.9", hostname: "cf.example.net", added: "2026-12-17T12:00:00Z", approved: true, current: true,
        push: [{ device: "Safari on iPhone", added: "2026-12-18T12:00:00Z" }],
      }),
      passkey({ id: "b2", name: "Waiting iPad", address: "203.0.113.10", hostname: "cf.example.net", added: "2026-12-17T12:00:00Z", approved: false, current: true }),
    ];
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: /Remote access/ }));
    fireEvent.click(screen.getByRole("button", { name: "Passkeys" }));
    const dialog = await screen.findByRole("dialog", { name: "Passkeys" });
    const row = await within(dialog).findByRole("listitem", { name: "iPhone" });
    expect(within(row).getByRole("button", { name: "Revoke" })).toBeInTheDocument();
    expect(within(within(dialog).getByRole("listitem", { name: "Waiting iPad" })).queryByRole("button", { name: "Sign out its devices" })).not.toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: "Sign out its devices" }));
    await waitFor(() => expect(within(row).queryByRole("list", { name: "Devices that get push notifications" })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/passkeys/signout", token: FAKE_TOKEN, body: { id: "a1" } });
    expect(within(dialog).getByRole("listitem", { name: "iPhone" })).toBeInTheDocument();
  });
});
