// make site-shots: the console's screenshots for the site (ADR 0004). Each scene (scenes.ts) opens the built console
// page (web/dist, from make web) in headless Chromium, with every /api request and the terminal's WebSocket answered
// from the scene's fixtures, and saves src/assets/shots/<scene>.png. Nothing else is reached: no code-factory server,
// tmux, gh, Claude or network (any other request is refused). The PNGs are committed; CI never runs this.
//
// Last, it draws the share picture, public/share.png, from the busy console's screenshot (share.ts). That one needs no
// web/dist.
//
//   node shots/shoot.ts [scene ... | share]   (from site/; no names: every scene, and share)
import { existsSync, mkdirSync, readFileSync } from "node:fs";
import { extname, join, normalize, sep } from "node:path";
import { chromium, type Page } from "playwright";
import { NOW, TOKEN } from "./fixtures.ts";
import { type Scene, scenes } from "./scenes.ts";
import { shootShare } from "./share.ts";

const ORIGIN = "http://127.0.0.1:7390"; // where the page thinks it is: nothing listens there
const DIST = join(import.meta.dirname, "../../web/dist");
const OUT = join(import.meta.dirname, "../src/assets/shots");
const TYPES: Record<string, string> = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".css": "text/css",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
  ".png": "image/png",
};

async function shoot(page: Page, scene: Scene): Promise<void> {
  // The page's files from web/dist; /api from the scene; anything else refused.
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url());
    if (url.origin !== ORIGIN) return route.abort();
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: api(scene, route.request().method(), url.pathname) });
    const file = join(DIST, normalize({ "/": "/index.html", "/display": "/display.html" }[url.pathname] ?? url.pathname));
    if (!file.startsWith(DIST + sep) || !existsSync(file)) return route.fulfill({ status: 404 });
    return route.fulfill({ body: readFileSync(file), contentType: TYPES[extname(file)] ?? "application/octet-stream" });
  });
  // A job's terminal, or an account's first-run one, gets its scene's screen, once, as the server's binary frames.
  await page.routeWebSocket(`${ORIGIN.replace("http", "ws")}/api/term**`, (ws) => {
    const url = new URL(ws.url());
    const text = url.pathname === "/api/term/first-run" ? scene.firstRun : scene.terminals?.[url.searchParams.get("job") ?? ""];
    if (text) ws.send(Buffer.from(text));
  });
  await page.clock.setFixedTime(NOW);
  const route = scene.route ? `&${scene.route}` : "";
  await page.goto(`${ORIGIN}${scene.page ?? "/"}#token=${TOKEN}${route}`);
  await page.waitForLoadState("networkidle");
  await page.evaluate(() => document.fonts.ready);
  await scene.then?.(page);
  await page.waitForTimeout(500); // the terminals draw on the next frames
  await page.screenshot({ path: join(OUT, `${scene.name}.png`) });
}

// api answers the page's calls: the state, an empty guide, and an empty success for anything the page sends that the
// scene has no answer for ("POST <path>").
function api(scene: Scene, method: string, path: string): unknown {
  if (method === "GET" && path === "/api/state") return scene.state;
  if (method === "GET" && path === "/api/guide") return { accounts: [], repos: [] };
  if (method === "GET" && scene.api && path in scene.api) return scene.api[path];
  if (method === "GET" && (path === "/api/worker/capacity" || path === "/api/machine/capacity")) return { test: { phase: "", rounds: [] } };
  if (method === "GET" && path === "/api/worker/display") return { install: { phase: "", runs: [] }, remove: { commands: [] } };
  return scene.api?.[`${method} ${path}`] ?? {};
}

const wanted = process.argv.slice(2);
const isWanted = (name: string) => wanted.length === 0 || wanted.includes(name);
const unknown = wanted.filter((n) => n !== "share" && !scenes.some((s) => s.name === n));
if (unknown.length) throw new Error(`no such scene: ${unknown.join(", ")}`);
const shown = scenes.filter((s) => isWanted(s.name));
if (shown.length && !existsSync(join(DIST, "index.html"))) throw new Error("web/dist has no page: run make web first");
mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch();
try {
  for (const scene of shown) {
    const context = await browser.newContext({
      viewport: scene.viewport ?? { width: 1600, height: 1000 },
      deviceScaleFactor: 2,
      colorScheme: scene.colorScheme ?? "dark",
      timezoneId: "UTC",
      locale: "en-US",
      serviceWorkers: "block",
    });
    try {
      await shoot(await context.newPage(), scene);
      console.log(`src/assets/shots/${scene.name}.png`);
    } finally {
      await context.close();
    }
  }
  if (isWanted("share")) {
    await shootShare(browser);
    console.log("public/share.png");
  }
} finally {
  await browser.close();
}
