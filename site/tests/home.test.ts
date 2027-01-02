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

  it("shows the console after the steps, described, with its size set, and loaded only when it's near", () => {
    const pictures = [...home.querySelectorAll("main img")];
    expect(pictures).toHaveLength(1);
    const [picture] = pictures;
    expect(home.querySelector("main ol")!.compareDocumentPosition(picture) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(picture.getAttribute("alt")).toMatch(/console/);
    expect(picture.getAttribute("loading")).toBe("lazy");
    // The screenshot's own shape, so nothing moves when it arrives.
    expect(Number(picture.getAttribute("width")) / Number(picture.getAttribute("height"))).toBeCloseTo(3200 / 2000, 2);
    const files = [picture.getAttribute("src")!, ...picture.getAttribute("srcset")!.split(", ").map((s) => s.split(" ")[0])];
    for (const file of files) {
      expect(file).toMatch(/\/console-busy\./);
      expect(existsSync(join(DIST, file)), file).toBe(true);
    }
    expect(home.querySelector('link[rel="preload"][as="image"]')).toBeNull();
  });

  it("links the questions people ask before installing, which are on the FAQ page", () => {
    expect(home.querySelector('main a[href="/docs/faq/#about-code-factory"]')).not.toBeNull();
    const faq = new DOMParser().parseFromString(readFileSync(join(DIST, "docs/faq/index.html"), "utf8"), "text/html");
    expect(faq.getElementById("about-code-factory")).not.toBeNull();
  });

  it("never says open source, and mentions no cloud, relay or latest version, but for the footer's status link", () => {
    const body = home.body.cloneNode(true) as HTMLElement;
    body.querySelector("footer .status-line")!.remove();
    const alts = [...body.querySelectorAll("[alt]")].map((el) => el.getAttribute("alt"));
    const data = [...home.querySelectorAll('script[type="application/ld+json"]')].map((el) => el.textContent);
    for (const words of [text(body), ...alts, ...data]) expect(words).not.toMatch(/open.source|code factory cloud|relay|waitlist|latest release/i);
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

describe("Home's structured data", () => {
  const blocks = [...home.querySelectorAll('script[type="application/ld+json"]')].map((el) => JSON.parse(el.textContent!));
  const graph: Record<string, any>[] = blocks[0]?.["@graph"] ?? [];
  const thing = (type: string) => graph.find((t) => t["@type"] === type)!;
  const visible = text(home.body);

  it("is one block with the site, the organization behind it and the app", () => {
    expect(blocks).toHaveLength(1);
    expect(blocks[0]["@context"]).toBe("https://schema.org");
    expect(graph.map((t) => t["@type"])).toEqual(["WebSite", "Organization", "SoftwareApplication"]);
  });

  it("gives the site's name and address", () => {
    expect(thing("WebSite")).toMatchObject({ name: "Code Factory", url: "https://codefactory.cloud/" });
  });

  it("names the maker that the footer credits, as the publisher of the site and the app", () => {
    const maker = home.querySelector("footer .made-by a")!;
    expect(thing("Organization")).toMatchObject({ name: text(maker), url: maker.getAttribute("href") });
    for (const type of ["WebSite", "SoftwareApplication"]) expect(thing(type).publisher).toEqual({ "@id": thing("Organization")["@id"] });
  });

  it("says what the app is in the page's visible words: a free developer tool for the Mac", () => {
    const app = thing("SoftwareApplication");
    expect(app).toMatchObject({ name: "Code Factory", url: "https://codefactory.cloud/", applicationCategory: "DeveloperApplication" });
    expect(app.operatingSystem).toMatch(/^macOS/);
    for (const words of [app.name, app.description, app.operatingSystem]) expect(visible).toContain(words);
    expect(app.offers).toEqual({ "@type": "Offer", price: 0, priceCurrency: "USD" });
    expect(visible).toContain("Free, with no Code Factory account.");
  });

  it("has no rating or review, as there are none", () => {
    expect(JSON.stringify(blocks)).not.toMatch(/"(rating|review|\w*(Rating|Review))\w*"/); // not operatingSystem
  });

  it("is on no other page", () => {
    const pages = readdirSync(DIST, { recursive: true, encoding: "utf8" }).filter((f) => f.endsWith(".html"));
    expect(pages.length).toBeGreaterThan(20);
    expect(pages.filter((f) => readFileSync(join(DIST, f), "utf8").includes("application/ld+json"))).toEqual(["index.html"]);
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
