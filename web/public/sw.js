// The console's service worker (ADR 0008), on the Mac's own console and at the Internet level. It shows the push
// notifications code-factory sends to a device that turned them on at the Internet level (internal/push), and a tap
// opens the console, or brings it forward, at the notification's route: a job's or terminal's window, or the console
// itself. With the passkey session ended, the page sends the device through /login, which lands on the same route.
// And when the console's page can't be loaded, as Code Factory isn't running or can't be reached, it answers with a
// message that says so. Nothing is cached: the console needs this machine, and the message is written here.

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

// NO_ANSWER_MS is how long the console's page may take before the message shows in its place: a machine that is asleep
// may never refuse the connection.
const NO_ANSWER_MS = 30_000;

// Only a load of the console's own page is answered here. The API, the assets, the sign-in and enroll pages and the wall
// display go to the network as if there were no worker.
self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);
  if (request.mode !== "navigate" || request.method !== "GET" || url.origin !== self.location.origin || url.pathname !== "/") return;
  event.respondWith(consolePage(request));
});

async function consolePage(request) {
  let timer;
  const late = new Promise((_, fail) => (timer = setTimeout(() => fail(new Error("no answer")), NO_ANSWER_MS)));
  try {
    const r = await Promise.race([self.fetch(request), late]);
    if (!(await fromGateway(r))) return r;
  } catch {
    // No answer: the message.
  } finally {
    clearTimeout(timer);
  }
  return noAnswer();
}

// fromGateway is whether r is the error of a tunnel or proxy in front that couldn't reach Code Factory (502, 503, 504,
// or Cloudflare's 52x and 530), whose own errors are {"error": reason}. The message's script has a copy of it, so it uses
// nothing outside itself. The page tells them apart the same way (web/src/api.ts).
async function fromGateway(r) {
  if (!((r.status >= 502 && r.status <= 504) || (r.status >= 520 && r.status <= 530))) return false;
  const body = await r.clone().json().catch(() => null);
  return typeof body?.error !== "string";
}

// watch is the message's script: it asks for the console's page every few seconds, and loads it once Code Factory
// answers, at the same address. A redirect, to the sign-in page, is an answer. Refresh asks at once, and says when there
// is still no answer; the checks the page makes by itself leave the button and that line alone.
function watch(fromGateway) {
  let back = false;
  // look is one check: whether Code Factory has answered.
  const look = async () => {
    try {
      const r = await fetch("/", { cache: "no-store", redirect: "manual", signal: AbortSignal.timeout(15_000) });
      if (!back && !(await fromGateway(r))) {
        back = true;
        location.reload();
      }
    } catch {
      // Still no answer.
    }
    return back;
  };
  setInterval(look, 3000);
  document.addEventListener("visibilitychange", look);

  const button = document.getElementById("refresh");
  const still = document.getElementById("still");
  button.addEventListener("click", async () => {
    button.disabled = true;
    button.textContent = "Checking…";
    still.textContent = "";
    // At least half a second: a refused connection ends at once, and the click would seem to do nothing.
    const [answered] = await Promise.all([look(), new Promise((done) => setTimeout(done, 500))]);
    if (answered) return; // the console is loading
    button.disabled = false;
    button.textContent = "Refresh";
    still.textContent = "Still no answer.";
  });
}

// noAnswer is the message, a page of its own: the same words as the open console's (web/src/NoAnswer.tsx), in the
// colours of web/src/palette.css, with the button of web/src/console.css.
function noAnswer() {
  const mac = /^(localhost|127(\.\d+){3}|\[::1\])$/.test(self.location.hostname);
  const words = mac
    ? "<p>Code Factory isn't running. Open it from Applications to continue.</p>"
    : `<h1>Can't reach Code Factory</h1>
<p>The Mac may be asleep or offline, Code Factory may not be running there, or this device may be offline.</p>`;
  const nonce = crypto.randomUUID();
  const html = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="theme-color" content="#141c2b">
<title>Code Factory</title>
<style>
:root { color-scheme: light dark; --bg: #f4f5f7; --panel: #ffffff; --text: #1d2129; --border: #d9dce1; --accent: #2f6fde; --control: #ffffff; }
@media (prefers-color-scheme: dark) { :root { --bg: #15171b; --panel: #1e2126; --text: #e5e7eb; --border: #343941; --accent: #5b8ff0; --control: #262a30; } }
body { margin: 0; padding: 24px; background: var(--bg); color: var(--text); font: 16px/1.45 system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif; }
main { max-width: 34em; margin: 15vh auto 0; padding: 24px; border: 1px solid var(--border); border-radius: 8px; background: var(--panel); }
h1 { margin: 0 0 8px; font-size: 18px; }
p { margin: 0; }
[role="status"] + p { margin-top: 8px; }
.refresh { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 16px; }
button { padding: 4px 12px; border: 1px solid var(--border); border-radius: 6px; background: var(--control); color: inherit; font: inherit; white-space: nowrap; cursor: pointer; }
button:not(:disabled):hover { border-color: var(--accent); }
button:disabled { opacity: 0.5; cursor: progress; }
button:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
</style>
</head>
<body>
<main>
<div role="status">${words}</div>
<p>This page checks again every few seconds.</p>
<div class="refresh"><button type="button" id="refresh">Refresh</button> <span id="still" aria-live="polite"></span></div>
</main>
<script nonce="${nonce}">(${watch})(${fromGateway});</script>
</body>
</html>`;
  return new Response(html, {
    status: 503,
    headers: {
      "Content-Type": "text/html; charset=utf-8",
      "Cache-Control": "no-store",
      "Content-Security-Policy":
        `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'unsafe-inline'; connect-src 'self'; ` +
        "base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
    },
  });
}
