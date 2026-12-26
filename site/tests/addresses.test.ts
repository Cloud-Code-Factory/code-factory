// The docs pages are under /docs/ (ADR 0004). Nothing the site serves may link to the addresses they had at the root:
// those only redirect. Reads what `astro build` wrote to dist/ (make test-site builds first).
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const DIST = join(import.meta.dirname, "../dist");
const SITE = "https://codefactory.cloud";
const OLD = /^\/(install|updating|concepts\/(queue|jobs|merging|accounts-and-usage)|remote-access|workers|faq)(\/|\/index\.(md|html))?$/;

const files = readdirSync(DIST, { recursive: true, encoding: "utf8" });
const read = (path: string) => readFileSync(join(DIST, path), "utf8");

// The URLs that are an old address on the site, each resolved against the file that holds it.
function oldAddresses(path: string, urls: string[]): string[] {
  const base = new URL(path.replace(/index\.(html|md)$/, ""), `${SITE}/`);
  return urls.filter((url) => {
    if (!URL.canParse(url, base)) return false;
    const { hostname, pathname } = new URL(url, base);
    return /^(www\.)?codefactory\.cloud$/.test(hostname) && OLD.test(pathname);
  });
}

// Every absolute URL on the site in a text file.
const siteUrls = (text: string) => text.match(/https?:\/\/(www\.)?codefactory\.cloud[^\s)<>"'`\]]*/g) ?? [];

describe("The old addresses", () => {
  it("hold no built page or Markdown copy", () => {
    expect(files.filter((path) => OLD.test(`/${path}`))).toEqual([]);
  });

  it.each(files.filter((path) => path.endsWith(".html")))("aren't linked from %s", (path) => {
    const doc = new DOMParser().parseFromString(read(path), "text/html");
    const urls = [
      ...[...doc.querySelectorAll("[href]")].map((el) => el.getAttribute("href")!),
      ...[...doc.querySelectorAll("meta[content]")].map((el) => el.getAttribute("content")!),
    ];
    expect(urls.length).toBeGreaterThan(0);
    expect(oldAddresses(path, urls)).toEqual([]);
  });

  it.each(files.filter((path) => /\.md$|^llms\.txt$|^sitemap.*\.xml$/.test(path)))("aren't linked from %s", (path) => {
    const urls = siteUrls(read(path));
    // A Markdown copy may link to no other page; the indexes always do.
    if (!path.endsWith(".md")) expect(urls.length).toBeGreaterThan(0);
    expect(oldAddresses(path, urls)).toEqual([]);
  });

  it("aren't in the sitemap, which lists the pages under /docs/", () => {
    const urls = files.filter((path) => /^sitemap-\d+\.xml$/.test(path)).flatMap((path) => siteUrls(read(path)));
    expect(urls).toContain(`${SITE}/docs/`);
    expect(urls).toContain(`${SITE}/docs/install/`);
    expect(urls).toContain(`${SITE}/docs/concepts/queue/`);
    expect(urls).toContain(`${SITE}/`);
  });
});
