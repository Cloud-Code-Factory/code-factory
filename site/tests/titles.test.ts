// What a page says of itself in search results, a browser tab and a shared link, on every page in the sitemap, as
// `astro build` wrote it to dist/ (make test-site builds first). The rules, not each page's words: rewording breaks nothing.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { markdownUrl, sidebarIds } from "../src/markdown-copy";
import { sidebar } from "../src/site-settings.mjs";

const DIST = join(import.meta.dirname, "../dist");
const read = (path: string) => readFileSync(join(DIST, path), "utf8");
const page = (path: string) => new DOMParser().parseFromString(read(`${path}index.html`), "text/html");
const meta = (doc: Document, selector: string) => doc.querySelector(`meta[${selector}]`)?.getAttribute("content") ?? "";

// Each page's path, "/docs/install/".
const sitemap = readdirSync(DIST)
  .filter((file) => /^sitemap-\d+\.xml$/.test(file))
  .flatMap((file) => [...read(file).matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => new URL(m[1]).pathname));
const docs = sitemap.filter((path) => path.startsWith("/docs/"));

describe("Every page in the sitemap", () => {
  it("includes every docs page", () => {
    expect([...docs].sort()).toEqual(sidebarIds(sidebar).map((id) => `/${id}/`).sort());
  });

  it.each(sitemap)("%s names Code Factory in its title and its shared title, and has a description", (path) => {
    const doc = page(path);
    expect(doc.title).toContain("Code Factory");
    expect(meta(doc, 'property="og:title"')).toContain("Code Factory");
    expect(meta(doc, 'name="description"').trim()).not.toBe("");
  });

  it("has a title no other page has", () => {
    // A dated version of the terms has the title of the page it is a copy of.
    const titles = sitemap.filter((path) => !/^\/terms\/./.test(path)).map((path) => page(path).title);
    expect(titles.filter((title, i) => titles.indexOf(title) !== i)).toEqual([]);
  });
});

describe.each(docs)("The search title of %s", (path) => {
  const doc = page(path);
  const h1 = doc.querySelector("h1")!.textContent!.trim();

  it("is its <title> and its shared title, and names Code Factory once", () => {
    expect(meta(doc, 'property="og:title"')).toBe(doc.title);
    expect(doc.title.match(/Code Factory/g)).toHaveLength(1);
    expect(doc.title).not.toContain(" | ");
  });

  it("leaves the page's own title in the sidebar, its neighbours' links and llms.txt", () => {
    expect(h1).not.toBe(doc.title);
    expect(doc.querySelector('#starlight__sidebar a[aria-current="page"]')!.textContent!.trim()).toBe(h1);
    for (const rel of ["prev", "next"]) {
      const link = doc.querySelector(`.pagination-links a[rel="${rel}"]`);
      if (link) expect(link.querySelector(".link-title")!.textContent!.trim()).toBe(page(link.getAttribute("href")!).querySelector("h1")!.textContent!.trim());
    }
    expect(read("llms.txt")).toContain(`- [${h1}](${markdownUrl("https://codefactory.cloud", path.slice(1, -1))})`);
  });
});
