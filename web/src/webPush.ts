import type { PushSubscriptionInfo } from "./api";

// The browser's side of the service worker (web/public/sw.js) and of push notifications (ADR 0008). A seam the tests
// stub: jsdom has neither.
export const browserPush = {
  userAgent: (): string => navigator.userAgent,
  // standalone is whether the console runs as the installed app (from the Home Screen), not in a browser tab.
  standalone: (): boolean =>
    window.matchMedia?.("(display-mode: standalone)").matches === true ||
    (navigator as Navigator & { standalone?: boolean }).standalone === true,
  // touchMac is an iPad that says it is a Mac, as iPadOS Safari does.
  touchMac: (): boolean => navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1,
  canPush: (): boolean => "serviceWorker" in navigator && "PushManager" in window && "Notification" in window,
  // canRegister is false where the browser runs no service worker, as over plain HTTP on an address (the LAN level).
  canRegister: (): boolean => "serviceWorker" in navigator,
  // register installs the service worker, which shows the notifications, opens the console at a tap, and says so when the
  // console can't be loaded. It asks for no permission.
  register: async (): Promise<void> => {
    await navigator.serviceWorker.register("/sw.js", { scope: "/" });
  },
  // subscribe asks for permission (a browser grants it only from a tap) and subscribes with code-factory's public key.
  subscribe: async (publicKey: string): Promise<PushSubscriptionInfo> => {
    if ((await Notification.requestPermission()) !== "granted") {
      throw new Error("Notifications are blocked for this console: allow them in the browser's or the phone's settings, then try again.");
    }
    await browserPush.register();
    const reg = await navigator.serviceWorker.ready;
    const old = await reg.pushManager.getSubscription();
    const sub = old ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: base64url(publicKey) }));
    const json = sub.toJSON();
    return { endpoint: sub.endpoint, keys: { p256dh: json.keys?.p256dh ?? "", auth: json.keys?.auth ?? "" } };
  },
  // endpoint is this browser's current subscription's endpoint; null when it has none.
  endpoint: async (): Promise<string | null> => {
    if (!("serviceWorker" in navigator)) return null;
    const reg = await navigator.serviceWorker.getRegistration("/");
    const sub = await reg?.pushManager.getSubscription();
    return sub?.endpoint ?? null;
  },
  unsubscribe: async (): Promise<void> => {
    const reg = await navigator.serviceWorker.getRegistration("/");
    const sub = await reg?.pushManager.getSubscription();
    await sub?.unsubscribe();
  },
};

function base64url(s: string): Uint8Array<ArrayBuffer> {
  const b = atob(s.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(b, (c) => c.charCodeAt(0));
}

// PushSupport is what this device can do: turn notifications on, first add the console to the Home Screen (an iPhone
// or iPad in Safari, which allows web push only to a Home Screen app), or nothing.
export type PushSupport = "supported" | "add-to-home-screen" | "unsupported";

export function pushSupport(): PushSupport {
  const apple = /iPhone|iPad|iPod/.test(browserPush.userAgent()) || browserPush.touchMac();
  if (apple && !browserPush.standalone()) return "add-to-home-screen";
  return browserPush.canPush() ? "supported" : "unsupported";
}
