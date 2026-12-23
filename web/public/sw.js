// The console's service worker (ADR 0008): it shows the push notifications code-factory sends to a device that
// turned them on at the Internet level (internal/push), and a tap opens the console, or brings it forward, at the
// notification's route: a job's or terminal's window, or the console itself. Nothing is cached: the console needs this machine.
// With the passkey session ended, the page sends the device through /login, which lands on the same route.

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));

// route is where a tap goes: a path on the console's own origin, never anywhere else.
function route(url) {
  return typeof url === "string" && url.startsWith("/") && !url.startsWith("//") ? url : "/";
}

self.addEventListener("push", (event) => {
  let m = {};
  try {
    m = event.data ? event.data.json() : {};
  } catch {
    m = { body: event.data ? event.data.text() : "" };
  }
  event.waitUntil(
    self.registration.showNotification(m.title || "code-factory", {
      body: m.body || "",
      icon: "/icons/icon-192.png",
      data: { url: route(m.url) },
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const url = new URL(route(event.notification.data && event.notification.data.url), self.location.origin).href;
  event.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
      for (const w of windows) {
        if (new URL(w.url).origin !== self.location.origin) continue;
        const focused = await w.focus();
        try {
          await (focused || w).navigate(url);
        } catch {
          // A window this worker doesn't control can't be navigated: open one that is.
          await self.clients.openWindow(url);
        }
        return;
      }
      await self.clients.openWindow(url);
    })(),
  );
});
