// One address for each page, for search engines: the canonical links, the sitemap, the 404 page and the links out, as
// built into dist/ (make test-site builds first). The Worker's part is in worker.test.ts.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import worker from "../worker/index";

const SITE = "https://codefactory.cloud";
const DIST = join(import.meta.dirname, "../dist");
const files = readdirSync(DIST, { recursive: true, encoding: "utf8" });
const html = files.filter((file) => file.endsWith(".html"));
const pages = html.filter((file) => file !== "404.html");
const read = (file: string) => readFileSync(join(DIST, file), "utf8");
const page = (file: string) => new DOMParser().parseFromString(read(file), "text/html");
const address = (file: string) => `${SITE}/${file.replace(/index\.html$/, "")}`;

const canonicals = (doc: Document) => [...doc.querySelectorAll('link[rel="canonical"]')].map((link) => link.getAttribute("href"));
const shared = (doc: Document) => doc.querySelector('meta[property="og:url"]')?.getAttribute("content");
const noindex = (doc: Document) => /noindex/i.test(doc.querySelector('meta[name="robots"]')?.getAttribute("content") ?? "");

const sitemap = files
  .filter((file) => /^sitemap-\d+\.xml$/.test(file))
  .flatMap((file) => [...read(file).matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]));

const terms = pages.filter((file) => /^terms\/.+\/index\.html$/.test(file)).sort();
const newestTerms = terms.at(-1)!;

describe("A page's canonical address", () => {
  it.each(pages)("is the only one on %s, and may be indexed", (file) => {
    const doc = page(file);
    const expected = file === newestTerms ? `${SITE}/terms/` : address(file);
    expect(canonicals(doc)).toEqual([expected]);
    expect(shared(doc)).toBe(expected);
    expect(noindex(doc)).toBe(false);
  });
});

describe("A Markdown copy's canonical address", () => {
  const ASSETS = { fetch: async () => new Response("the copy") };

  // For a new version of the terms, name it in NEWEST_TERMS (worker/index.ts).
  it.each(pages)("is the one that %s names", async (file) => {
    const expected = `<${canonicals(page(file))[0]}>; rel="canonical"`;
    const byAddress = await worker.fetch(new Request(`${address(file)}index.md`), { ASSETS });
    const byAccept = await worker.fetch(new Request(address(file), { headers: { Accept: "text/markdown" } }), { ASSETS });
    expect([byAddress, byAccept].map((res) => res.headers.get("link"))).toEqual([expected, expected]);
  });
});

describe("The sitemap", () => {
  it("has each page, but of the terms only /terms/", () => {
    expect(terms.length).toBeGreaterThan(0);
    expect([...sitemap].sort()).toEqual(pages.filter((file) => !terms.includes(file)).map(address).sort());
    expect(sitemap).toContain(`${SITE}/terms/`);
  });
});

describe("The 404 page", () => {
  it("is noindex, and names no address as its own", () => {
    const doc = page("404.html");
    expect(noindex(doc)).toBe(true);
    expect(canonicals(doc)).toEqual([]);
    expect(shared(doc)).toBeUndefined();
  });
});

describe("Links", () => {
  // Read as written: parsing would turn a host such as "…" into an encoded one, or refuse it.
  const host = (href: string) => href.match(/^https?:\/\/([^/?#]*)/i)?.[1];
  const placeholder = (name: string) => !/^([a-z0-9-]+\.)+[a-z]{2,}$/i.test(name) || /(^|\.)example(\.[a-z]+)?$/i.test(name);

  it.each(html)("have no placeholder for a host on %s", (file) => {
    const hosts = [...page(file).querySelectorAll("a[href]")].map((a) => host(a.getAttribute("href")!)).filter((name) => name !== undefined);
    expect(hosts.filter(placeholder)).toEqual([]);
  });
});
