// /llms.txt and each page's Markdown copy, as `astro build` wrote them to dist/ (make test-site builds first).
// The pages are the sidebar's, from src/site-settings.mjs, so a new page is covered with no change here.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { markdownUrl, sidebarIds } from "../src/markdown-copy";
import { description, sidebar } from "../src/site-settings.mjs";

// `site` as astro.config.mjs sets it (read as text, as robots.test.ts does).
const site = readFileSync(join(import.meta.dirname, "../astro.config.mjs"), "utf8").match(/^\s*site:\s*"([^"]+)"/m)![1];

function built(path: string): string {
  const file = join(import.meta.dirname, "../dist", path);
  if (!existsSync(file)) throw new Error(`dist/${path} is missing: run astro build first`);
  return readFileSync(file, "utf8");
}

const ids = sidebarIds(sidebar);
const copies = ids.map((id) => markdownUrl(site, id));

// The lines of a Markdown file outside its fenced code blocks.
function prose(md: string): string[] {
  let fenced = false;
  return md.split("\n").filter((line) => {
    if (/^\s*(>\s*)?(```|~~~)/.test(line)) {
      fenced = !fenced;
      return false;
    }
    return !fenced;
  });
}

describe("llms.txt", () => {
  it("starts with the site's title and summary", () => {
    expect(built("llms.txt").startsWith(`# Code Factory\n\n> ${description}\n`)).toBe(true);
  });

  it("links every sidebar page's Markdown copy, in sidebar order", () => {
    const linked = [...built("llms.txt").matchAll(/^- \[[^\]]+\]\(([^)]+)\)/gm)].map((m) => m[1]);
    expect(linked).toEqual(copies);
    expect(ids.length).toBeGreaterThanOrEqual(10);
  });
});

describe.each(ids)("the Markdown copy of %s", (id) => {
  const path = new URL(markdownUrl(site, id)).pathname.slice(1);

  it("exists beside the page's HTML, starting with its title as an H1", () => {
    const html = built(path.replace(/index\.md$/, "index.html"));
    const title = new DOMParser().parseFromString(html, "text/html").querySelector("h1")!.textContent!.trim();
    expect(built(path).startsWith(`# ${title}\n`)).toBe(true);
  });

  it("has no MDX imports, components or asides left in it", () => {
    for (const line of prose(built(path))) {
      expect(line).not.toMatch(/^\s*(import|export)\s/);
      expect(line).not.toMatch(/^\s*<\/?[A-Z]/);
      expect(line).not.toMatch(/^:::/);
    }
  });

  it("has no relative links, and its images are files the site serves", () => {
    for (const line of prose(built(path))) {
      for (const m of line.replace(/`[^`]*`/g, "").matchAll(/(!?)\[[^\]]*\]\(([^)\s]+)/g)) {
        expect(m[2], line).toMatch(/^(https?|mailto):/);
        if (m[1]) {
          expect(m[2].startsWith(`${site}/`), m[2]).toBe(true);
          expect(existsSync(join(import.meta.dirname, "../dist", new URL(m[2]).pathname)), m[2]).toBe(true);
        }
      }
    }
  });
});
