// Home, the product page at the site's root (src/pages/index.astro), as `astro build` wrote it to dist/ (make test-site
// builds first). How its demos play is in demo.test.ts, its Markdown copy in llms.test.ts.
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { sourcePublic, sourceRepo } from "../src/licence.mjs";

const DIST = join(import.meta.dirname, "../dist");
const INSTALL = "brew install --cask cloud-code-factory/tap/code-factory";

const html = readFileSync(join(DIST, "index.html"), "utf8");
const home = new DOMParser().parseFromString(html, "text/html");
const text = (el: Element | null) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();

// The page's stylesheets, linked or inline.
const css = [
  ...[...home.querySelectorAll('link[rel="stylesheet"]')].map((l) => readFileSync(join(DIST, l.getAttribute("href")!), "utf8")),
  ...[...home.querySelectorAll("style")].map((s) => s.textContent!),
].join("\n");

describe("Home", () => {
  it("opens with the pitch", () => {
    expect([...home.querySelectorAll("h1")].map(text)).toEqual(["Your GitHub issues, turned into pull requests."]);
    expect(text(home.querySelector("main"))).toContain(
      "Code Factory is a Mac app. It runs the ready issues in your repos in Claude Code sessions, each on its own branch, and opens the pull requests.",
    );
  });

  it("has the tagline directly above the headline, and not as a heading", () => {
    const tagline = home.querySelector("h1")!.previousElementSibling;
    expect(text(tagline)).toBe("The factory floor for Claude Code.");
    expect(tagline!.tagName).toBe("P");
  });

  it("links pricing, the docs and, while the source is public, GitHub in its header", () => {
    const links = [...home.querySelectorAll("header a")].map((a) => [text(a), a.getAttribute("href")]);
    expect(links).toEqual([["Pricing", "/pricing/"], ["Docs", "/docs/"], ...(sourcePublic ? [["GitHub", sourceRepo]] : [])]);
  });

  it("shows the exact install command, with no version in it, and a button that copies it", () => {
    expect(text(home.querySelector("main code"))).toBe(INSTALL);
    expect(home.querySelector("button[data-copy]")?.getAttribute("data-copy")).toBe(INSTALL);
  });

  it("says what it costs and which Macs it runs on, and links pricing and the install guide there", () => {
    const cost = [...home.querySelectorAll("main p")].find((p) => text(p).startsWith("Free"));
    expect(text(cost!)).toBe("Free, with no Code Factory account. Jobs run on your own Claude account. See pricing. Mac only: macOS 13 or later, on Apple silicon or Intel. Read the install guide");
    expect([...cost!.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["/pricing/", "/docs/install/"]);
  });

  it("explains the four steps, then links the docs", () => {
    expect([...home.querySelectorAll("main ol h3")].map(text)).toEqual(["Queue", "Session", "Pull request", "Merge gate"]);
    const more = [...home.querySelectorAll("main p")].find((p) => /accounts, remote access and workers/.test(text(p)));
    expect([...more!.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
      "/docs/",
      "/docs/concepts/accounts-and-usage/",
      "/docs/remote-access/",
      "/docs/workers/",
    ]);
  });

  it("says after the steps that it also reviews, triages and has a wall display, each linked to its docs", () => {
    const steps = home.querySelector("main ol")!;
    const links = [...home.querySelectorAll("main ul h3 a")];
    expect(links.map((a) => [text(a), a.getAttribute("href")])).toEqual([
      ["Pull request reviews", "/docs/concepts/terminals/#review-terminals"],
      ["Triage", "/docs/concepts/queue/#the-triage-queue"],
      ["Wall display", "/docs/wall-display/"],
    ]);
    for (const a of links) {
      expect(steps.compareDocumentPosition(a) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(text(a.closest("li")!.querySelector("p"))).not.toBe("");
    }
  });

  it("never says open source, and mentions no cloud, relay or latest version, but for the footer's status link", () => {
    const body = home.body.cloneNode(true) as HTMLElement;
    body.querySelector("footer .status-line")!.remove();
    expect(text(body)).not.toMatch(/open.source|code factory cloud|relay|waitlist|latest release/i);
  });

  it("has a title, a description and a canonical link", () => {
    expect(home.title).toContain("Code Factory");
    expect(home.querySelector('meta[name="description"]')?.getAttribute("content")).toMatch(/Mac app/);
    expect(home.querySelector('link[rel="canonical"]')?.getAttribute("href")).toBe("https://codefactory.cloud/");
  });

  it("loads the Cloudflare Web Analytics beacon in its head, as the docs do", () => {
    const beacon = (doc: Document) => doc.head.querySelector('script[src="https://static.cloudflareinsights.com/beacon.min.js"]');
    // make test-site builds with a stand-in token; the deploy passes the real one, and a build with none leaves
    // the beacon out rather than shipping a dead token.
    expect(JSON.parse(beacon(home)!.getAttribute("data-cf-beacon")!)).toEqual({ token: process.env.CF_WEB_ANALYTICS_TOKEN });
    const install = new DOMParser().parseFromString(readFileSync(join(DIST, "docs/install/index.html"), "utf8"), "text/html");
    expect(beacon(install)).not.toBeNull();
  });
});

describe("Home's fonts", () => {
  it("are files the site serves", () => {
    const fonts = [...css.matchAll(/url\(["']?([^"')]+\.woff2?)["']?\)/g)].map((m) => m[1]);
    expect(fonts.length).toBeGreaterThanOrEqual(2);
    for (const font of fonts) {
      expect(font).toMatch(/^\/(?!\/)/);
      expect(existsSync(join(DIST, font)), font).toBe(true);
    }
    for (const link of home.querySelectorAll('link[rel="preload"][as="font"]')) expect(fonts).toContain(link.getAttribute("href"));
  });

  it("come with their licences", () => {
    const licences = readFileSync(join(DIST, "fonts/licences.txt"), "utf8");
    for (const words of ["The Archivo Project Authors", "The Red Hat Project Authors"]) expect(licences).toContain(words);
    expect(licences.match(/SIL OPEN FONT LICENSE Version 1\.1/g)).toHaveLength(2);
  });

  it("are never another host's, and only the analytics beacon is loaded from one", () => {
    const loaded = [...home.querySelectorAll("script[src], img[src], link:not([rel=canonical])")].map((el) => el.getAttribute("src") ?? el.getAttribute("href")!);
    expect(loaded.filter((url) => /^(https?:)?\/\//.test(url))).toEqual(["https://static.cloudflareinsights.com/beacon.min.js"]);
    expect(css).not.toMatch(/url\(["']?(https?:)?\/\/|@import/);
    for (const file of readdirSync(DIST, { recursive: true, encoding: "utf8" }).filter((f) => /\.(html|css|js)$/.test(f) && !f.startsWith("pagefind"))) {
      expect(readFileSync(join(DIST, file), "utf8"), file).not.toMatch(/fonts\.(googleapis|gstatic)\.com/);
    }
  });
});

// As built, and so as a visitor without JavaScript sees them: the finished, merged state.
describe.each(["line", "thread"])("Home's demo, the %s", (name) => {
  const demo = home.querySelector<HTMLElement>(`[data-demo="${name}"]`)!;

  it("is built showing the merged state", () => {
    expect(demo.dataset.step).toBe("5");
    const shown = [...demo.querySelectorAll("[data-steps]:not(.off)")];
    expect(shown.length).toBeGreaterThan(0);
    for (const el of demo.querySelectorAll("[data-steps]")) {
      expect(!el.classList.contains("off"), text(el)).toBe(el.getAttribute("data-steps")!.split(" ").includes("5"));
    }
    expect(shown.map(text)).toContain("merged");
  });

  it("gives a screen reader a short description, not the drawing", () => {
    const drawing = demo.querySelector('[aria-hidden="true"]')!;
    expect(drawing.querySelectorAll("[data-steps]").length).toBe(demo.querySelectorAll("[data-steps]").length);
    expect(drawing.querySelector("button, a, [tabindex]")).toBeNull();
    const description = text(demo.querySelector("[data-description]"));
    expect(description.length).toBeGreaterThan(40);
    expect(description.length).toBeLessThan(300);
    expect(demo.querySelector("[aria-live], [role=status]")).toBeNull();
  });

  it("has a Pause/Play button outside the drawing", () => {
    expect(demo.querySelectorAll("button [data-toggle]").length).toBe(1);
  });
});
