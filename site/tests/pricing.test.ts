// The pricing page (src/pages/pricing/index.astro) and its Markdown copy, as `astro build` wrote them to dist/ (make
// test-site builds first). Its line in /llms.txt is in llms.test.ts.
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { licence, sourcePublic, sourceRepo } from "../src/licence.mjs";

const DIST = join(import.meta.dirname, "../dist");
const SITE = "https://codefactory.cloud";
const read = (path: string) => readFileSync(join(DIST, path), "utf8");
const parse = (path: string) => new DOMParser().parseFromString(read(path), "text/html");
const text = (el: Element | null | undefined) => (el?.textContent ?? "").replace(/\s+/g, " ").trim();
const hrefs = (el: Element) => [...el.querySelectorAll("a")].map((a) => a.getAttribute("href"));
const prices = (words: string) => words.match(/\$\d+(\.\d+)?/g) ?? [];

const pricing = parse("pricing/index.html");
const main = pricing.querySelector("main")!;
const copy = read("pricing/index.md");
const PRICES = ["$5", "$10", "$2", "$0.15", "$25"];
const section = (heading: string) => [...main.querySelectorAll("section")].find((s) => text(s.querySelector("h2")) === heading)!;

describe("Pricing", () => {
  it("opens with the promise, at work too", () => {
    expect([...pricing.querySelectorAll("h1")].map(text)).toEqual(["Free, and always will be."]);
    expect(text(main.querySelector("h1 + p"))).toBe(
      "Code Factory runs on your own machines and costs nothing, at work too. You pay only for what we host.",
    );
  });

  it("has its parts in order, each under a heading, with no level skipped", () => {
    expect([...main.querySelectorAll("h1, h2, h3")].map((h) => `${h.tagName} ${text(h)}`)).toEqual([
      "H1 Free, and always will be.",
      "H2 Source available",
      "H2 What we host is all you pay for.",
      "H3 Code Factory",
      "H3 Relay",
      "H3 Cloud workers",
      "H2 What you pay others",
    ]);
  });

  it("says the source is available, with the licence's one limit, and links the licence and, while it's public, the repo", () => {
    const source = section("Source available");
    for (const words of ["Read it, change it, run it yourself", "competes with Code Factory commercially", "Apache-2.0 two years after it ships"]) {
      expect(text(source)).toContain(words);
    }
    expect(hrefs(source)).toEqual([...(sourcePublic ? [sourceRepo] : []), licence.url]);
  });

  // Each column is one list item, so a screen reader reads a plan whole before the next.
  it("has three columns, each a list item that gives its name, its price, then what it is", () => {
    const columns = [...main.querySelectorAll("li")];
    expect(columns.map((li) => [...li.children].slice(0, 3).map(text))).toEqual([
      ["Code Factory", "Free", "The whole app: the queue, jobs, merging, your own workers, wall displays, and remote access at the LAN and Internet levels."],
      ["Relay", "$5 a month", "The console from anywhere, with no port opened on your router."],
      ["Cloud workers", "$10 a month, plus usage", "Machines we run for your jobs, with none of your own to set up."],
    ]);
    expect(columns.map(hrefs)).toEqual([
      ["/docs/install/"],
      ["/docs/code-factory-cloud/#the-relay-level"],
      ["/docs/code-factory-cloud/#billing-usage-and-the-spend-cap", "/docs/code-factory-cloud/#cloud-workers"],
    ]);
    for (const words of ["wall displays", "LAN and Internet levels", "any size of team, with no account", "added to the app later are free too"]) {
      expect(text(columns[0])).toContain(words);
    }
    expect(text(columns[1])).toContain("no port opened on your router");
    for (const words of [
      "Includes the Relay.",
      "Up to 3 workers at once.",
      "The first $2 of usage each month is free, for the account.",
      "An hour of light work is about $0.15.",
      "A $25 monthly spend cap on usage, which you can change.",
    ]) {
      expect(text(columns[2])).toContain(words);
    }
  });

  it("links only to docs pages and sections that are there", () => {
    for (const href of hrefs(main).filter((h) => h!.startsWith("/"))) {
      const [path, anchor] = href!.split("#");
      const doc = parse(join(path, "index.html"));
      if (anchor) expect(doc.getElementById(anchor), href!).not.toBeNull();
    }
  });

  it("says what others are paid, with no price or link of theirs", () => {
    const others = section("What you pay others");
    expect(text(others)).toContain("your own Claude account");
    expect(text(others)).toContain("a worker of your own may cost money wherever you host it");
    expect(prices(text(others))).toEqual([]);
    expect(hrefs(others)).toEqual([]);
  });

  it("offers no sign-up", () => {
    expect(main.querySelector("form, input, button")).toBeNull();
  });

  it("has a title, a description and a canonical link, and marks itself in the header", () => {
    expect(pricing.title).toMatch(/^Pricing: Code Factory/);
    expect(pricing.querySelector('meta[name="description"]')?.getAttribute("content")).toContain("free");
    expect(pricing.querySelector('link[rel="canonical"]')?.getAttribute("href")).toBe(`${SITE}/pricing/`);
    const header = pricing.querySelector("header")!;
    expect(hrefs(header)).toEqual(["/", "/pricing/", "/docs/", ...(sourcePublic ? [sourceRepo] : [])]);
    expect(text(header.querySelector('[aria-current="page"]'))).toBe("Pricing");
  });
});

describe.each([
  ["page", text(main)],
  ["Markdown copy", copy],
])("Pricing's %s", (_, words) => {
  it("has the prices, in US dollars before tax, and no others", () => {
    expect(prices(words)).toEqual(PRICES);
    expect(words).toContain("Prices are in US dollars, before tax.");
  });

  it("says how much the Relay carries each month", () => {
    expect(words).toContain("50 GB a month at full speed, then slowed until the next month.");
  });

  it("never says open source, that a price may change, or to sign up", () => {
    expect(words).not.toMatch(/open.source|planned|subject to change|sign up|waitlist|e-?mail/i);
  });
});

describe("Pricing's Markdown copy", () => {
  it("says all that the page does, with its links made absolute", () => {
    expect(copy.startsWith("# Pricing\n\n**Free, and always will be.**\n")).toBe(true);
    for (const el of main.querySelectorAll("h1, h2, h3, p:not(:has(a))")) expect(copy).toContain(text(el));
    for (const a of main.querySelectorAll("a")) expect(copy).toContain(`[${text(a)}](${new URL(a.getAttribute("href")!, SITE).href})`);
  });
});

describe("The rest of the site", () => {
  const files = readdirSync(DIST, { recursive: true, encoding: "utf8" });

  it("has Pricing in its sitemap, and not in the docs sidebar", () => {
    expect(files.filter((f) => /^sitemap-\d+\.xml$/.test(f)).map(read).join()).toContain(`<loc>${SITE}/pricing/</loc>`);
    expect(parse("docs/index.html").querySelector('#starlight__sidebar a[href="/pricing/"]')).toBeNull();
  });

  it.each(["index.html", "docs/faq/index.html", "docs/code-factory-cloud/index.html"])("links it from %s", (path) => {
    expect(parse(path).querySelector('main a[href="/pricing/"]')).not.toBeNull();
  });

  // The console's own amounts in the docs (usage against a spend cap) are examples, not prices. The terms of service have to say
  // what is paid, and a version of them never changes.
  it("states no price of Code Factory Cloud's, but for the terms of service", () => {
    const others = files.filter((f) => (f.endsWith(".md") && f !== join("pricing", "index.md") && !f.startsWith(join("terms", "/"))) || f === "llms.txt");
    expect(others.length).toBeGreaterThan(10);
    for (const file of others) {
      expect(prices(read(file)).filter((price) => PRICES.includes(price)), file).toEqual([]);
      expect(read(file), file).not.toMatch(/\$\d+(\.\d+)? (a|per) (month|hour)/);
    }
    expect(existsSync(join(DIST, "pricing/index.md"))).toBe(true);
  });
});
