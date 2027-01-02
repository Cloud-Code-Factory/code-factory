// Code Factory Cloud's terms, privacy policy and security page (src/legal.ts), as built into dist/ (make test-site builds
// first).
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { legalPages, type LegalEntry } from "../src/legal";

const DIST = join(import.meta.dirname, "../dist");
const read = (path: string) => readFileSync(join(DIST, path), "utf8");
const main = (path: string) => new DOMParser().parseFromString(read(`${path}/index.html`), "text/html").querySelector("main")!;

const versions = readdirSync(join(import.meta.dirname, "../src/content/legal/terms")).map((file) => file.replace(/\.md$/, "")).sort();
const pages = ["terms", ...versions.map((v) => `terms/${v}`), "privacy", "security"];

describe("The legal pages", () => {
  it.each(pages)("has /%s/, with its Markdown copy", (path) => {
    const title = main(path).querySelector("h1")!.textContent!.trim();
    expect(title).toContain("Code Factory Cloud");
    expect(read(`${path}/index.md`)).toContain(`# ${title}\n`);
  });

  it.each(pages)("leaves nothing of a draft on /%s/", (path) => {
    for (const text of [main(path).textContent!, read(`${path}/index.md`)]) expect(text).not.toMatch(/DRAFT|YYYY|\[[A-Z]{2,}/);
  });

  it("shows the newest terms at /terms/, with their version", () => {
    const newest = versions.at(-1)!;
    expect(main("terms").textContent).toContain(`Version: ${newest}. In force from: `);
    expect(main("terms").textContent).toBe(main(`terms/${newest}`).textContent);
  });

  it("dates the privacy policy", () => {
    expect(main("privacy").textContent).toMatch(/In force from: [A-Z][a-z]+ \d{1,2}, \d{4}\./);
  });

  it("has every page that they link on this site", () => {
    const links = pages.flatMap((path) => [...main(path).querySelectorAll("a[href]")].map((a) => new URL(a.getAttribute("href")!, `https://codefactory.cloud/${path}/`)));
    const here = links.filter((url) => url.hostname === "codefactory.cloud");
    expect(here.map((url) => url.pathname)).toContain("/security");
    // The link validator (astro.config.mjs) checks only the docs' headings.
    for (const { pathname, hash } of here) {
      expect(existsSync(join(DIST, pathname, "index.html")), pathname).toBe(true);
      if (hash) expect(main(pathname).querySelector(hash), `${pathname}${hash}`).not.toBeNull();
    }
  });
});

describe("legalPages", () => {
  const entry = (id: string, inForce?: string) => ({ id, data: { title: id, description: "", inForce } }) as LegalEntry;

  it("shows the newest version at terms, and keeps the older ones", () => {
    const pages = legalPages([entry("terms/2030-02-01"), entry("terms/2030-01-31")]);
    expect(pages.map((p) => [p.id, p.entry.id])).toEqual([
      ["terms", "terms/2030-02-01"],
      ["terms/2030-01-31", "terms/2030-01-31"],
      ["terms/2030-02-01", "terms/2030-02-01"],
    ]);
    expect(pages[1].dated).toBe("Version: 2030-01-31. In force from: January 31, 2030.");
  });

  it("names terms as the canonical address of the newest version, and each other page as its own", () => {
    const pages = legalPages([entry("terms/2030-02-01"), entry("terms/2030-01-31"), entry("privacy")]);
    expect(pages.map((p) => [p.id, p.canonical])).toEqual([
      ["terms", "terms"],
      ["terms/2030-01-31", "terms/2030-01-31"],
      ["terms/2030-02-01", "terms"],
      ["privacy", "privacy"],
    ]);
  });

  it("refuses a date that isn't filled in, or isn't one", () => {
    expect(() => legalPages([entry("terms/YYYY-MM-DD")])).toThrow("name it for the day");
    expect(() => legalPages([entry("terms/2030-02-30")])).toThrow("isn't a date");
    expect(() => legalPages([entry("terms/2030-01-31"), entry("privacy", "YYYY-MM-DD")])).toThrow("isn't a date");
  });
});
