import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { remote as remoteOf, repo } from "./test/builders";
import { page } from "./token";
import { browserInstall, type ConsoleLevel, installSupport, resetInstallForTests } from "./webInstall";
import { browserPush } from "./webPush";

const widgets = repo("acme/widgets");
const mac = remoteOf({ level: "", remote: false });
const lan = remoteOf({ level: "LAN", remote: true, terminal: false });
const internet = remoteOf({ level: "Internet", remote: true, terminal: false, push: true });

const CHROME = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36";
const EDGE = `${CHROME} Edg/140.0.0.0`;
const SAFARI = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Safari/605.1.15";
const OLD_SAFARI = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/16.6 Safari/605.1.15";
const FIREFOX = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14.7; rv:133.0) Gecko/20100101 Firefox/133.0";
const IPHONE = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.2 Mobile/15E148 Safari/604.1";
const ANDROID = "Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36";

beforeEach(() => resetInstallForTests());

function browser(ua: string, { standalone = false, touchMac = false } = {}) {
  vi.spyOn(browserPush, "userAgent").mockReturnValue(ua);
  vi.spyOn(browserPush, "standalone").mockReturnValue(standalone);
  vi.spyOn(browserPush, "touchMac").mockReturnValue(touchMac);
}

// offerInstall is Chrome's beforeinstallprompt, as the browser fires it: prompt() opens its dialog, and userChoice
// settles to the outcome.
function offerInstall(outcome: "accepted" | "dismissed" = "accepted") {
  const e = new Event("beforeinstallprompt", { cancelable: true }) as Event & {
    prompt: () => Promise<void>;
    userChoice: Promise<{ outcome: string }>;
  };
  const prompt = vi.fn(async () => {});
  e.prompt = prompt;
  e.userChoice = Promise.resolve({ outcome });
  act(() => {
    window.dispatchEvent(e);
  });
  return { prompt, event: e };
}

describe("installSupport", () => {
  const cases: [string, string, ConsoleLevel, { standalone?: boolean; touchMac?: boolean; prompt?: boolean }, string][] = [
    ["Chrome on the Mac's console, offered the prompt", CHROME, "mac", { prompt: true }, "prompt"],
    ["Edge at the Internet level, offered the prompt", EDGE, "internet", { prompt: true }, "prompt"],
    ["Chrome on Android at the Internet level, offered the prompt", ANDROID, "internet", { prompt: true }, "prompt"],
    ["Chrome never offered the prompt", CHROME, "mac", {}, "none"],
    ["Safari on macOS Sonoma or later at the Internet level", SAFARI, "internet", {}, "safari-mac"],
    ["Safari on this Mac's own console, whose Dock app would have no token", SAFARI, "mac", {}, "none"],
    ["Safari before Add to Dock", OLD_SAFARI, "internet", {}, "none"],
    ["Safari on an iPhone at the Internet level", IPHONE, "internet", {}, "ios-home-screen"],
    ["an iPad that says it is a Mac", SAFARI, "internet", { touchMac: true }, "ios-home-screen"],
    ["Chrome on an iPhone, whose share menu isn't Safari's", IPHONE.replace("Version/18.2", "CriOS/140.0"), "internet", {}, "none"],
    ["Firefox on an iPhone", IPHONE.replace("Version/18.2", "FxiOS/133.0"), "internet", {}, "none"],
    ["Firefox", FIREFOX, "mac", {}, "none"],
    ["the installed app", IPHONE, "internet", { standalone: true }, "installed"],
    ["the installed app on the Mac", CHROME, "mac", { standalone: true, prompt: true }, "installed"],
    ["Chrome at the LAN level", CHROME, "lan", { prompt: true }, "none"],
    ["Safari at the LAN level", SAFARI, "lan", {}, "none"],
    ["an iPhone at the LAN level", IPHONE, "lan", {}, "none"],
  ];
  it.each(cases)("%s", (_, ua, level, { standalone, touchMac, prompt }, want) => {
    browser(ua, { standalone, touchMac });
    if (prompt) offerInstall();
    expect(installSupport(level)).toBe(want);
  });

  it("keeps the event from showing Chrome's own mini-infobar", () => {
    const { event } = offerInstall();
    expect(event.defaultPrevented).toBe(true);
  });

  it("is installed once the browser says so, after a reload too", () => {
    browser(CHROME);
    offerInstall();
    act(() => {
      window.dispatchEvent(new Event("appinstalled"));
    });
    expect(installSupport("mac")).toBe("installed");
    resetInstallForTests();
    expect(browserInstall.installed()).toBe(true);
    expect(installSupport("mac")).toBe("installed");
  });
});

// openConsole opens the console at remote, at #/settings/remote with settings.
async function openConsole(remote = mac, settings = false) {
  if (remote.push) vi.spyOn(page, "protocol").mockReturnValue("https:");
  installFakeApi({ repos: [widgets], remote });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${settings ? "&/settings/remote" : ""}`);
  const view = render(<App />);
  if (settings) {
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    await within(dialog).findByRole("region", { name: "Remote access" });
    return { ...view, dialog };
  }
  await screen.findByRole("heading", { name: "Code Factory" });
  await screen.findByText("acme/widgets");
  return { ...view, dialog: null };
}

const banner = () => screen.queryByRole("note", { name: "Install the console" });

describe("the install banner", () => {
  it("offers Chrome's Install on the Mac's console, and goes once it's accepted", async () => {
    browser(CHROME);
    await openConsole();
    expect(banner()).not.toBeInTheDocument();
    const { prompt } = offerInstall("accepted");
    const note = await screen.findByRole("note", { name: "Install the console" });
    expect(note).toHaveTextContent(/without the browser's toolbar/);
    fireEvent.click(within(note).getByRole("button", { name: "Install" }));
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
    expect(prompt).toHaveBeenCalledTimes(1);
    window.location.hash = "#/settings/remote";
    const dialog = await screen.findByRole("dialog", { name: "Settings" });
    const section = await within(dialog).findByRole("region", { name: "Install the console" });
    expect(section).toHaveTextContent(/installed as an app/);
    expect(within(section).queryByRole("button", { name: "Install" })).not.toBeInTheDocument();
  });

  it("stays when Chrome's prompt is turned down, and offers nothing it can't do again", async () => {
    browser(CHROME);
    await openConsole();
    offerInstall("dismissed");
    const note = await screen.findByRole("note", { name: "Install the console" });
    fireEvent.click(within(note).getByRole("button", { name: "Install" }));
    // The event works once: without a new one, Chrome can't prompt again, so the banner has nothing to offer.
    await waitFor(() => expect(banner()).not.toBeInTheDocument());
    expect(browserInstall.installed()).toBe(false);
  });

  it("gives Safari on macOS the File › Add to Dock steps", async () => {
    browser(SAFARI);
    await openConsole(internet);
    const note = await screen.findByRole("note", { name: "Install the console" });
    expect(note).toHaveTextContent(/File › Add to Dock/);
    expect(note).toHaveTextContent(/Click Add/);
    expect(within(note).queryByRole("button", { name: "Install" })).not.toBeInTheDocument();
  });

  it("gives Safari on an iPhone the Home Screen steps, the same as push notifications'", async () => {
    browser(IPHONE);
    const { dialog } = await openConsole(internet, true);
    const note = await screen.findByRole("note", { name: "Install the console" });
    expect(note).toHaveTextContent(/Tap Share in Safari's toolbar/);
    expect(note).toHaveTextContent(/Add to Home Screen, then Add/);
    expect(note).toHaveTextContent(/push notifications/);
    const push = await within(dialog!).findByRole("region", { name: "Push notifications" });
    const steps = (el: HTMLElement) => [...el.querySelectorAll("ol li")].slice(0, 2).map((li) => li.textContent);
    expect(steps(push)).toEqual(steps(note));
  });

  it("isn't offered at the LAN level, in Firefox or in the installed app, nor in Settings", async () => {
    for (const [ua, remote, standalone] of [
      [SAFARI, lan, false],
      [IPHONE, lan, false],
      [FIREFOX, mac, false],
      [IPHONE, internet, true],
    ] as const) {
      browser(ua, { standalone });
      const { dialog, unmount } = await openConsole(remote, true);
      expect(banner()).not.toBeInTheDocument();
      const section = within(dialog!).queryByRole("region", { name: "Install the console" });
      if (standalone) {
        expect(section).toHaveTextContent(/installed as an app/);
        expect(within(section!).queryByRole("list")).not.toBeInTheDocument();
      } else {
        expect(section).not.toBeInTheDocument();
      }
      unmount();
      vi.restoreAllMocks();
      resetInstallForTests();
    }
  });

  it("isn't offered at the LAN level even when Chrome offers its prompt", async () => {
    browser(CHROME);
    const { dialog } = await openConsole(lan, true);
    offerInstall();
    expect(banner()).not.toBeInTheDocument();
    expect(within(dialog!).queryByRole("region", { name: "Install the console" })).not.toBeInTheDocument();
  });

  it("stays closed after its ✕, across reloads, while Settings still offers it", async () => {
    browser(SAFARI);
    const first = await openConsole(internet);
    const note = await screen.findByRole("note", { name: "Install the console" });
    fireEvent.click(within(note).getByRole("button", { name: "Don't suggest installing again" }));
    expect(banner()).not.toBeInTheDocument();
    first.unmount();
    const { dialog } = await openConsole(internet, true);
    expect(banner()).not.toBeInTheDocument();
    const section = await within(dialog!).findByRole("region", { name: "Install the console" });
    expect(section).toHaveTextContent(/File › Add to Dock/);
  });
});
