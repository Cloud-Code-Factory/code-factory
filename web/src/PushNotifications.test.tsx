import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { browserPush } from "./webPush";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { page } from "./token";
import { passkey, remote as remoteOf, repo } from "./test/builders";

const widgets = repo("acme/widgets");
const internet = remoteOf({ level: "Internet", remote: true, terminal: false, push: true });

beforeEach(() => window.localStorage.clear());

// openRemoteTab opens Settings' Remote access tab on a device signed in at the Internet level.
async function openRemoteTab() {
  vi.spyOn(page, "protocol").mockReturnValue("https:");
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  return dialog;
}

function onIPhone(standalone: boolean) {
  vi.spyOn(browserPush, "userAgent").mockReturnValue("Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) Safari");
  vi.spyOn(browserPush, "standalone").mockReturnValue(standalone);
}

const ENDPOINT = "https://fcm.googleapis.com/fcm/send/abc";

// onAndroid is a browser that can get push notifications: its subscription is ENDPOINT once it subscribes, and none
// once it unsubscribes.
function onAndroid(api: FakeApi) {
  vi.spyOn(browserPush, "userAgent").mockReturnValue("Mozilla/5.0 (Linux; Android 15) Chrome/140");
  vi.spyOn(browserPush, "standalone").mockReturnValue(false);
  vi.spyOn(browserPush, "canPush").mockReturnValue(true);
  vi.spyOn(browserPush, "register").mockResolvedValue();
  let current: string | null = null;
  vi.spyOn(browserPush, "endpoint").mockImplementation(async () => current);
  const subscribe = vi.spyOn(browserPush, "subscribe").mockImplementation(async () => {
    current = ENDPOINT;
    return { endpoint: ENDPOINT, keys: { p256dh: "BNcR", auth: "tBHI" } };
  });
  const unsubscribe = vi.spyOn(browserPush, "unsubscribe").mockImplementation(async () => {
    current = null;
  });
  return { subscribe, unsubscribe, api };
}

describe("push notifications", () => {
  it("turn on and off from a device at the Internet level", async () => {
    const api = installFakeApi({ repos: [widgets], remote: internet });
    const { subscribe, unsubscribe } = onAndroid(api);
    const dialog = await openRemoteTab();
    const section = await within(dialog).findByRole("region", { name: "Push notifications" });
    fireEvent.click(await within(section).findByRole("button", { name: "Turn on notifications" }));
    await within(section).findByRole("button", { name: "Turn off notifications" });
    expect(subscribe).toHaveBeenCalledWith(api.push.publicKey);
    expect(api.push.endpoints).toEqual([ENDPOINT]);
    expect(api.calls.find((c) => c.path === "/api/push/subscribe")?.body).toEqual({
      endpoint: ENDPOINT,
      keys: { p256dh: "BNcR", auth: "tBHI" },
    });
    fireEvent.click(within(section).getByRole("button", { name: "Turn off notifications" }));
    await within(section).findByRole("button", { name: "Turn on notifications" });
    expect(unsubscribe).toHaveBeenCalled();
    expect(api.calls.find((c) => c.path === "/api/push/unsubscribe")?.body).toEqual({ endpoint: ENDPOINT });
    expect(api.push.endpoints).toEqual([]);
  });

  it("are this device's own, apart from another device on the same synced passkey", async () => {
    const other = "https://web.push.apple.com/ipad";
    const api = installFakeApi({ repos: [widgets], remote: internet });
    api.push.endpoints = [other];
    onAndroid(api);
    const dialog = await openRemoteTab();
    const section = await within(dialog).findByRole("region", { name: "Push notifications" });
    fireEvent.click(await within(section).findByRole("button", { name: "Turn on notifications" }));
    await within(section).findByRole("button", { name: "Turn off notifications" });
    expect(api.push.endpoints).toEqual([other, ENDPOINT]);
    fireEvent.click(within(section).getByRole("button", { name: "Turn off notifications" }));
    await within(section).findByRole("button", { name: "Turn on notifications" });
    expect(api.push.endpoints).toEqual([other]);
  });

  it("show the Add to Home Screen steps on an iPhone outside the Home Screen app", async () => {
    installFakeApi({ repos: [widgets], remote: internet });
    onIPhone(false);
    const dialog = await openRemoteTab();
    const section = await within(dialog).findByRole("region", { name: "Push notifications" });
    await waitFor(() => expect(section).toHaveTextContent(/Share/));
    expect(section).toHaveTextContent(/Add to Home Screen/);
    expect(within(section).queryByRole("button", { name: /Turn on/ })).not.toBeInTheDocument();
  });

  it("offer the button on an iPhone in the Home Screen app", async () => {
    const api = installFakeApi({ repos: [widgets], remote: internet });
    onAndroid(api);
    onIPhone(true);
    const dialog = await openRemoteTab();
    const section = await within(dialog).findByRole("region", { name: "Push notifications" });
    expect(await within(section).findByRole("button", { name: "Turn on notifications" })).toBeInTheDocument();
  });

  it("aren't offered at the LAN level or on the Mac", async () => {
    for (const remote of [
      remoteOf({ level: "LAN", remote: true, terminal: false }),
      remoteOf({ level: "Internet", internet: true }),
    ]) {
      const api = installFakeApi({ repos: [widgets], remote });
      onAndroid(api);
      window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/remote`);
      const { unmount } = render(<App />);
      const dialog = await screen.findByRole("dialog", { name: "Settings" });
      await within(dialog).findByRole("region", { name: "Remote access" });
      expect(within(dialog).queryByRole("region", { name: "Push notifications" })).not.toBeInTheDocument();
      expect(api.calls.some((c) => c.path.startsWith("/api/push"))).toBe(false);
      unmount();
    }
  });

  it("list on the Mac's passkeys which devices get them, by name and since when", async () => {
    const api = installFakeApi({ repos: [widgets], remote: remoteOf({ level: "Internet", internet: true }) });
    api.passkeys = [
      passkey({
        id: "a1", name: "Pixel", address: "203.0.113.9", hostname: "cf.example.net", added: "2026-12-18T12:00:00Z", approved: true, current: true,
        push: [{ device: "Chrome on Android", added: "2026-12-18T12:00:00Z" }],
      }),
      passkey({ id: "b2", name: "iPad", address: "203.0.113.10", hostname: "cf.example.net", added: "2026-12-18T12:00:00Z", approved: true, current: true, push: [] }),
      {
        id: "c3", name: "iPhone", address: "203.0.113.11", hostname: "cf.example.net", added: "2026-12-18T12:00:00Z", approved: true, current: true,
        // A synced passkey on two devices, and one subscription kept before device names were.
        push: [{ device: "Safari on iPhone", added: "2026-12-18T12:00:00Z" }, { device: "Safari on iPad", added: "2026-12-17T12:00:00Z" }, {}],
      },
    ];
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Remote access: Internet" }));
    fireEvent.click(await screen.findByRole("button", { name: "Passkeys" }));
    const dialog = await screen.findByRole("dialog", { name: "Passkeys" });
    const devices = (name: string) =>
      within(within(dialog).getByRole("listitem", { name }))
        .getByRole("list", { name: "Devices that get push notifications" })
        .querySelectorAll("li");
    await within(dialog).findByRole("listitem", { name: "Pixel" });
    expect([...devices("Pixel")].map((d) => d.textContent)).toEqual([
      `Chrome on Android, since ${new Date("2026-12-18T12:00:00Z").toLocaleDateString()}`,
    ]);
    expect([...devices("iPhone")].map((d) => d.textContent)).toEqual([
      `Safari on iPhone, since ${new Date("2026-12-18T12:00:00Z").toLocaleDateString()}`,
      `Safari on iPad, since ${new Date("2026-12-17T12:00:00Z").toLocaleDateString()}`,
      "A device that turned them on before Code Factory kept device names",
    ]);
    const ipad = within(dialog).getByRole("listitem", { name: "iPad" });
    expect(ipad).not.toHaveTextContent(/push notifications/);
    expect(dialog).not.toHaveTextContent(/fcm|endpoint|p256dh/i);
  });
});

describe("signing in again", () => {
  it("keeps the route a notification opened, through /login", async () => {
    vi.spyOn(page, "protocol").mockReturnValue("https:");
    const api = installFakeApi({ repos: [widgets] });
    api.signIn = "/login";
    window.history.replaceState(null, "", "/#/job/acme-widgets-7");
    render(<App />);
    const link = await screen.findByRole("link", { name: /sign in with your passkey/i });
    expect(link).toHaveAttribute("href", "/login#/job/acme-widgets-7");
  });
});
