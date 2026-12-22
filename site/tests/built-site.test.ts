// The built site, as a visitor gets it: these read the HTML `astro build` wrote to dist/ (make test-site builds first).
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const INSTALL = "brew install --cask cloud-code-factory/tap/code-factory";

function page(path: string): Document {
  const file = join(import.meta.dirname, "../dist", path);
  if (!existsSync(file)) throw new Error(`dist/${path} is missing: run astro build first`);
  return new DOMParser().parseFromString(readFileSync(file, "utf8"), "text/html");
}

describe("Home", () => {
  it("exists at the site's root", () => {
    expect(page("index.html").querySelector("h1")?.textContent).toContain("Code Factory");
  });

  it("shows the exact install command", () => {
    expect(page("index.html").body.textContent).toContain(INSTALL);
  });

  it("has a button that copies the install command", () => {
    const copy = [...page("index.html").querySelectorAll("button[data-code]")].map((b) => b.getAttribute("data-code"));
    expect(copy).toContain(INSTALL);
  });

  it("has a latest-version label, empty and hidden until the browser reads the tap's latest release", () => {
    const label = page("index.html").querySelector<HTMLElement>("[data-latest-version]");
    expect(label).not.toBeNull();
    expect(label!.hidden).toBe(true);
    expect(label!.textContent).toBe("");
  });

  it("never puts a version in the install command", () => {
    const commands = [...page("index.html").querySelectorAll("pre")].map((p) => p.textContent ?? "");
    const install = commands.filter((c) => c.includes("brew install"));
    expect(install.length).toBeGreaterThan(0);
    for (const c of install) expect(c).not.toMatch(/\d+\.\d+|@/);
  });

  it("shows a screenshot of the console", () => {
    const shot = [...page("index.html").querySelectorAll("main img")].find((img) => /console/i.test(img.getAttribute("alt") ?? ""));
    expect(shot).toBeDefined();
    const src = shot!.getAttribute("src")!;
    expect(src).toMatch(/\.(png|webp|avif)$/);
    expect(existsSync(join(import.meta.dirname, "../dist", src))).toBe(true);
  });

  // The features section: cards for what Code Factory does, each linking to the page that covers it.
  it("lists Code Factory's features as cards, each linking to a page of the site", () => {
    const home = page("index.html");
    expect(home.querySelector("main h2#what-it-does")?.textContent).toContain("What it does");
    const cards = [...home.querySelectorAll("main .card-grid .card")];
    expect(cards.length).toBeGreaterThanOrEqual(6);
    const pages = builtPages();
    const linked = cards.flatMap((card) => {
      const links = [...card.querySelectorAll("a[href]")].map((a) => a.getAttribute("href")!.split("#")[0]);
      expect(links.length, card.textContent!).toBeGreaterThan(0);
      for (const href of links) expect(pages, card.textContent!).toContain(href);
      return links;
    });
    for (const url of ["/docs/concepts/queue/", "/docs/concepts/jobs/", "/docs/concepts/merging/", "/docs/concepts/accounts-and-usage/", "/docs/remote-access/", "/docs/workers/"]) {
      expect(linked).toContain(url);
    }
  });

  it("loads the Cloudflare Web Analytics beacon in its head", () => {
    const beacon = page("index.html").head.querySelector(
      'script[src="https://static.cloudflareinsights.com/beacon.min.js"]',
    );
    expect(beacon).not.toBeNull();
    // make test-site builds with a stand-in token; the deploy passes the real one, and a build with none leaves
    // the beacon out rather than shipping a dead token.
    expect(JSON.parse(beacon!.getAttribute("data-cf-beacon")!)).toEqual({ token: process.env.CF_WEB_ANALYTICS_TOKEN });
  });
});

// The site's icons: the console's 🤖 as an SVG, with an .ico and an apple-touch-icon for clients that can't use an SVG.
describe("Icons", () => {
  const dist = (href: string) => join(import.meta.dirname, "../dist", href);
  const PNG = "89504e470d0a1a0a";

  it.each(["index.html", "docs/install/index.html", "404.html"])("links the three icons on %s, each in the build output", (path) => {
    const links = [...page(path).head.querySelectorAll('link[rel~="icon"], link[rel="apple-touch-icon"]')];
    const hrefs = links.map((link) => link.getAttribute("href")!);
    expect([...hrefs].sort()).toEqual(["/apple-touch-icon.png", "/favicon.ico", "/favicon.svg"]);
    for (const href of hrefs) expect(existsSync(dist(href)), href).toBe(true);
  });

  it("draws the 🤖 in the SVG", () => {
    expect(readFileSync(dist("/favicon.svg"), "utf8")).toContain("🤖");
  });

  // Seen in Chrome: it takes the .ico over the SVG when the link's sizes are "16x16 32x32", "any" or left out.
  it("gives the .ico link the one size that keeps Chrome on the SVG", () => {
    expect(page("index.html").head.querySelector('link[href="/favicon.ico"]')?.getAttribute("sizes")).toBe("32x32");
  });

  it("ships a real .ico holding 16x16 and 32x32 images", () => {
    const ico = readFileSync(dist("/favicon.ico"));
    expect([ico.readUInt16LE(0), ico.readUInt16LE(2)]).toEqual([0, 1]); // reserved, then type 1: an icon
    const images = Array.from({ length: ico.readUInt16LE(4) }, (_, i) => {
      const entry = 6 + 16 * i;
      const [size, offset] = [ico.readUInt32LE(entry + 8), ico.readUInt32LE(entry + 12)];
      const png = ico.subarray(offset, offset + size);
      expect(png.length).toBe(size);
      expect(png.toString("hex", 0, 8)).toBe(PNG);
      // The directory's size and the image's own agree.
      expect([ico[entry], ico[entry + 1]]).toEqual([png.readUInt32BE(16), png.readUInt32BE(20)]);
      return `${ico[entry]}x${ico[entry + 1]}`;
    });
    expect(images).toEqual(["16x16", "32x32"]);
  });

  it("ships a 180x180 PNG with no transparency as the apple-touch-icon", () => {
    const png = readFileSync(dist("/apple-touch-icon.png"));
    expect(png.toString("hex", 0, 8)).toBe(PNG);
    expect([png.readUInt32BE(16), png.readUInt32BE(20)]).toEqual([180, 180]);
    expect(png[25]).toBe(2); // colour type 2: RGB, no alpha channel (iOS fills transparency with black)
  });
});

describe("Install", () => {
  it("exists at /docs/install/", () => {
    expect(page("docs/install/index.html").querySelector("h1")?.textContent).toContain("Install");
  });

  it("shows the exact install command, with a button that copies it", () => {
    const install = page("docs/install/index.html");
    expect(install.body.textContent).toContain(INSTALL);
    const copy = [...install.querySelectorAll("button[data-code]")].map((b) => b.getAttribute("data-code"));
    expect(copy).toContain(INSTALL);
  });

  it("is linked from Home", () => {
    expect(page("index.html").querySelector('main a[href="/docs/install/"]')).not.toBeNull();
  });

  it("is in the sidebar", () => {
    expect(page("docs/install/index.html").querySelector('nav a[href="/docs/install/"]')).not.toBeNull();
  });
});

describe("Updating and uninstalling", () => {
  it("exists at /docs/updating/", () => {
    expect(page("docs/updating/index.html").querySelector("h1")?.textContent).toContain("Updating and uninstalling");
  });

  it("is in the sidebar", () => {
    expect(page("docs/install/index.html").querySelector('nav a[href="/docs/updating/"]')).not.toBeNull();
  });

  it("gives the upgrade command and where the state lives", () => {
    const text = page("docs/updating/index.html").body.textContent;
    expect(text).toContain("brew upgrade --cask code-factory");
    expect(text).toContain("~/.config/code-factory");
  });

  it("covers the update banner and the console's Update button", () => {
    const text = page("docs/updating/index.html").body.textContent;
    expect(text).toContain("Update from the console");
    expect(text).toContain("Try again");
  });
});

// The sidebar's links on a page, by their path. Only its page list: on a phone the menu also holds the header's icons.
function sidebarLinks(path: string): string[] {
  return [...page(path).querySelectorAll("#starlight__sidebar .top-level a[href]")].map((a) => a.getAttribute("href")!);
}

describe("Remote access", () => {
  it("exists, under its own title", () => {
    expect(page("docs/remote-access/index.html").querySelector("h1")?.textContent).toContain("Remote access");
  });

  it("covers both levels, the remote link and token, and the live terminal", () => {
    const text = page("docs/remote-access/index.html").body.textContent!;
    for (const term of ["LAN level", "Internet level", "remote link", "remote token", "allowTerminal", "TLS"]) {
      expect(text).toContain(term);
    }
  });

  it("is in the sidebar", () => {
    expect(sidebarLinks("docs/remote-access/index.html")).toContain("/docs/remote-access/");
  });
});

describe("Workers", () => {
  it("exists, under its own title", () => {
    expect(page("docs/workers/index.html").querySelector("h1")?.textContent).toContain("Workers");
  });

  it("covers what a worker needs, how to add one, readiness and the Keychain", () => {
    const text = page("docs/workers/index.html").body.textContent!;
    for (const term of ["~/.ssh/config", "BatchMode", "tmux", "gh auth status", "claude auth status", "code-factory workers add",
      "Ready", "Not ready", "Unreachable", "Asleep", "Keychain locked", "auto_idle", "--idle-timeout", "sessions at once"]) {
      expect(text).toContain(term);
    }
  });

  it("is in the sidebar", () => {
    expect(sidebarLinks("docs/workers/index.html")).toContain("/docs/workers/");
  });
});

describe("FAQ / troubleshooting", () => {
  it("exists, under its own title", () => {
    expect(page("docs/faq/index.html").querySelector("h1")?.textContent).toContain("FAQ");
  });

  it("answers the common problems", () => {
    const headings = [...page("docs/faq/index.html").querySelectorAll("h2, h3")].map((h) => h.textContent!).join("\n");
    for (const problem of ["tmux", "gh", "signed in", "trust", "stuck merge", "waiting on you", "usage cap"]) {
      expect(headings).toContain(problem);
    }
  });

  it("is in the sidebar", () => {
    expect(sidebarLinks("docs/faq/index.html")).toContain("/docs/faq/");
  });
});

// The Concepts group of the sidebar on a page: the hrefs of its links, or [] when it has none.
function conceptLinks(path: string): string[] {
  const group = [...page(path).querySelectorAll("#starlight__sidebar details")].find(
    (d) => d.querySelector("summary")?.textContent?.trim() === "Concepts",
  );
  return group ? [...group.querySelectorAll("a[href]")].map((a) => a.getAttribute("href")!) : [];
}

describe("The queue", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/queue/index.html").querySelector("h1")?.textContent).toContain("The queue");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/queue/");
  });
});

describe("Jobs and sessions", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/jobs/index.html").querySelector("h1")?.textContent).toContain("Jobs and sessions");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/jobs/");
  });
});

// The concept pages each show a screenshot of the console, made by make site-shots and in the built site.
describe.each(["docs/concepts/queue", "docs/concepts/jobs", "docs/concepts/merging", "docs/concepts/accounts-and-usage"])("%s's screenshot", (path) => {
  it("is in the built site", () => {
    const shot = page(`${path}/index.html`).querySelector("main img");
    expect(shot).not.toBeNull();
    const src = shot!.getAttribute("src")!;
    expect(src).toMatch(/\.(png|webp|avif)$/);
    expect(existsSync(join(import.meta.dirname, "../dist", src))).toBe(true);
  });
});

describe("Merging", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/merging/index.html").querySelector("h1")?.textContent).toContain("Merging");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/merging/");
  });

  it("uses the console's terms for merging", () => {
    const text = page("docs/concepts/merging/index.html").body.textContent!;
    for (const term of ["merge gate", "Claude review", "stuck merge", "Ask", "Auto", "awaiting merge", "merge stuck", "Needs you", "three rounds", "repo gate check", ".code-factory/merge-gate"]) {
      expect(text).toContain(term);
    }
  });
});

describe("Accounts and usage", () => {
  it("exists, under its own title", () => {
    expect(page("docs/concepts/accounts-and-usage/index.html").querySelector("h1")?.textContent).toContain("Accounts and usage");
  });

  it("is in the sidebar's Concepts group", () => {
    expect(conceptLinks("docs/install/index.html")).toContain("/docs/concepts/accounts-and-usage/");
  });

  it("uses the console's terms for accounts and usage", () => {
    const text = page("docs/concepts/accounts-and-usage/index.html").body.textContent!;
    for (const term of ["default account", "CLAUDE_CONFIG_DIR", "usage cap", "5-hour", "weekly", "70%", "Auto rate", "work left", "finish estimate", "issues/h"]) {
      expect(text).toContain(term);
    }
  });
});

// The site's page order, as the sidebar lists it and the prev/next links walk it: Home first, FAQ last.
const ORDER = [
  "/",
  "/docs/install/",
  "/docs/updating/",
  "/docs/concepts/queue/",
  "/docs/concepts/jobs/",
  "/docs/concepts/merging/",
  "/docs/concepts/accounts-and-usage/",
  "/docs/remote-access/",
  "/docs/workers/",
  "/docs/faq/",
];

// The built pages' paths, as their URLs: every index.html under dist/ (404.html isn't one).
function builtPages(dir = join(import.meta.dirname, "../dist"), url = "/"): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    if (e.isDirectory()) return builtPages(join(dir, e.name), `${url}${e.name}/`);
    return e.name === "index.html" ? [url] : [];
  });
}

function pagination(url: string, rel: "prev" | "next"): string | null {
  return page(`${url.slice(1)}index.html`).querySelector(`a[rel="${rel}"]`)?.getAttribute("href") ?? null;
}

describe("Page order", () => {
  it("covers every built page, so a new page can't go unplaced", () => {
    expect([...builtPages()].sort()).toEqual([...ORDER].sort());
  });

  it("labels the home page Home in the sidebar", () => {
    const home = page("docs/install/index.html").querySelector('#starlight__sidebar a[href="/"]');
    expect(home?.textContent?.trim()).toBe("Home");
  });

  // Home shows the sidebar like every other page, with Home marked as the page you're on.
  it("gives Home the full sidebar, with Home marked current, and links its next to Install", () => {
    expect(sidebarLinks("index.html")).toEqual(ORDER);
    const current = page("index.html").querySelector('#starlight__sidebar a[aria-current="page"]');
    expect(current?.getAttribute("href")).toBe("/");
    expect(pagination("/", "next")).toBe(ORDER[1]);
  });

  it.each(ORDER.slice(1))("has the full sidebar in order on %s", (url) => {
    expect(sidebarLinks(`${url.slice(1)}index.html`)).toEqual(ORDER);
  });

  it.each(ORDER.slice(1))("links %s to its neighbours as prev and next", (url) => {
    const i = ORDER.indexOf(url);
    // Install's prev may be Home or absent; no other page links to Home.
    if (i === 1) expect([null, "/"]).toContain(pagination(url, "prev"));
    else expect(pagination(url, "prev")).toBe(ORDER[i - 1]);
    expect(pagination(url, "next")).toBe(ORDER[i + 1] ?? null);
  });
});
