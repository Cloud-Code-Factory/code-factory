import type { RemoteStatus } from "./api";
import { browserPush } from "./webPush";

// The browser's side of installing the console as an app: the console is installable (its web app manifest,
// display: standalone; ADR 0008), and this says what this browser can do about it. Chrome and Edge (and Chrome on
// Android) fire beforeinstallprompt, whose prompt() opens their own install dialog; Safari on macOS has File › Add to
// Dock, and Safari on an iPhone or iPad Share › Add to Home Screen; Firefox installs nothing.

// InstallPromptEvent is Chrome's beforeinstallprompt event, which TypeScript's DOM types leave out.
export interface InstallPromptEvent extends Event {
  prompt: () => Promise<unknown>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

// ConsoleLevel is where this page came from: the Mac's own console (loopback, a secure context), the LAN level (plain
// HTTP on an address, which no browser installs) or the Internet level (HTTPS).
export type ConsoleLevel = "mac" | "lan" | "internet";

// consoleLevel is the level the page is on, from the state's remote status: a page that didn't come through the remote
// listener is the Mac's own; one that came through it with the Internet level's hostname (remote.push) is the Internet
// level's; any other remote page is the LAN level's.
export function consoleLevel(remote: RemoteStatus): ConsoleLevel {
  if (!remote.remote) return "mac";
  return remote.push ? "internet" : "lan";
}

const INSTALLED_KEY = "code-factory.installed.v1";
const DISMISSED_KEY = "code-factory.install-banner.v1";

// The held beforeinstallprompt event, and whether this browser installed the console (kept in localStorage: once
// installed, Chrome fires beforeinstallprompt no more, so a reload would otherwise forget it).
let held: InstallPromptEvent | null = null;
const listeners = new Set<() => void>();
let version = 0;
function changed() {
  version++;
  for (const l of listeners) l();
}

function setInstalled(on: boolean) {
  try {
    if (on) window.localStorage.setItem(INSTALLED_KEY, "1");
    else window.localStorage.removeItem(INSTALLED_KEY);
  } catch {
    // A browser that keeps nothing: it is forgotten at the next reload.
  }
}

function storedInstalled(): boolean {
  try {
    return window.localStorage.getItem(INSTALLED_KEY) === "1";
  } catch {
    return false;
  }
}

// browserInstall is the seam the tests stub, beside browserPush's user agent, touch-Mac and standalone checks.
export const browserInstall = {
  // held is the beforeinstallprompt event kept for the Install button; null when the browser gave none.
  held: (): InstallPromptEvent | null => held,
  installed: storedInstalled,
};

// listenForInstall starts listening for Chrome's beforeinstallprompt and appinstalled. It runs once, as this module
// loads (below), since the event may come before the console has drawn anything.
let listening = false;
export function listenForInstall(): void {
  if (listening || typeof window === "undefined") return;
  listening = true;
  window.addEventListener("beforeinstallprompt", (e) => {
    e.preventDefault();
    held = e as InstallPromptEvent;
    // The browser offers to install it again: whatever was installed is not, now.
    setInstalled(false);
    changed();
  });
  window.addEventListener("appinstalled", () => {
    held = null;
    setInstalled(true);
    changed();
  });
}

// subscribeInstall and installVersion are useSyncExternalStore's pair: the console redraws when the event comes or
// the console is installed.
export function subscribeInstall(l: () => void): () => void {
  listeners.add(l);
  return () => listeners.delete(l);
}
export function installVersion(): number {
  return version;
}

// promptInstall opens the browser's install dialog with the held event (which works once). Accepted, the console is
// installed, and the suggestion goes.
export async function promptInstall(): Promise<void> {
  const e = held;
  if (!e) return;
  held = null;
  try {
    await e.prompt();
    const { outcome } = await e.userChoice;
    if (outcome === "accepted") setInstalled(true);
  } catch {
    // The browser wouldn't open its dialog (the event was spent, or the tap didn't count): the Install button goes,
    // rather than stay with nothing behind it, until the browser offers again.
  } finally {
    changed();
  }
}

// InstallSupport is what this browser can do: install with its own prompt (Chrome, Edge), follow written steps (Safari
// on macOS, Safari on an iPhone or iPad), nothing because it is installed already, or nothing at all.
export type InstallSupport = "prompt" | "safari-mac" | "ios-home-screen" | "installed" | "none";

export function installSupport(level: ConsoleLevel): InstallSupport {
  if (level === "lan") return "none";
  if (browserPush.standalone()) return "installed";
  if (browserInstall.held()) return "prompt";
  if (browserInstall.installed()) return "installed";
  const ua = browserPush.userAgent();
  // The steps are Safari's: another browser on an iPhone or iPad (Chrome, Firefox, Edge) has its own share menu.
  if (/iPhone|iPad|iPod/.test(ua) || browserPush.touchMac()) return /CriOS|FxiOS|EdgiOS/.test(ua) ? "none" : "ios-home-screen";
  // A Dock app keeps none of Safari's storage, so on this Mac's own console, signed in by its token alone, it would
  // open with no token. At the Internet level it signs in with a passkey, as an iPhone's Home Screen app does.
  if (safariOnMac(ua)) return level === "internet" ? "safari-mac" : "none";
  return "none";
}

// safariOnMac is Safari itself on macOS Sonoma or later (Safari 17, which brought File › Add to Dock), not another
// browser whose user agent also names Safari.
function safariOnMac(ua: string): boolean {
  if (!/Macintosh/.test(ua) || !/Safari\//.test(ua)) return false;
  if (/Chrome|Chromium|CriOS|Edg|Firefox|FxiOS|OPR/.test(ua)) return false;
  const v = /Version\/(\d+)/.exec(ua);
  return v !== null && Number(v[1]) >= 17;
}

// installBannerDismissed and dismissInstallBanner are the banner's ✕, kept in this browser for good.
export function installBannerDismissed(): boolean {
  try {
    return window.localStorage.getItem(DISMISSED_KEY) === "dismissed";
  } catch {
    return false;
  }
}
export function dismissInstallBanner(): void {
  try {
    window.localStorage.setItem(DISMISSED_KEY, "dismissed");
  } catch {
    // A browser that keeps nothing shows the banner again at the next reload.
  }
}

// resetInstallForTests forgets the held event, for a test that starts afresh.
export function resetInstallForTests(): void {
  held = null;
  changed();
}

// The console listens from the moment it loads.
listenForInstall();
