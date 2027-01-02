// /llms.txt and each page's Markdown copy, as `astro build` wrote them to dist/ (make test-site builds first).
// The pages are Home, Pricing, then the sidebar's, from src/site-settings.mjs, so a new page is covered with no change here.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import * as home from "../src/home";
import * as pricing from "../src/pricing";
import { markdownUrl, sidebarIds } from "../src/markdown-copy";
import { sidebar } from "../src/site-settings.mjs";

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
  it("starts with the site's title, then says in Home's words that it is a free Mac app and what it does", () => {
    const [heading, , summary] = built("llms.txt").split("\n");
    expect(heading).toBe("# Code Factory");
    for (const words of [/^> Code Factory is a Mac app\. /, /issues in your repos in Claude Code sessions/, /opens the pull requests/, /\bFree\b/]) expect(summary).toMatch(words);
    const page = new DOMParser().parseFromString(built("index.html"), "text/html").querySelector("main")!.textContent!;
    for (const sentence of summary.slice(2).split(/(?<=\.) /)) expect(page).toContain(sentence);
  });

  it("links Home's Markdown copy first, then Pricing's, each with its title and description", () => {
    expect(built("llms.txt").match(/^- .*$/gm)!.slice(0, 2)).toEqual([
      `- [Code Factory](${site}/index.md): ${home.summary}`,
      `- [Pricing](${site}/pricing/index.md): ${pricing.summary}`,
    ]);
  });

  it("links every sidebar page's Markdown copy after them, in sidebar order", () => {
    const linked = [...built("llms.txt").matchAll(/^- \[[^\]]+\]\(([^)]+)\)/gm)].map((m) => m[1]);
    expect(linked).toEqual([`${site}/index.md`, `${site}/pricing/index.md`, ...copies]);
    expect(ids.length).toBeGreaterThanOrEqual(9);
  });
});

describe("Home's Markdown copy", () => {
  it("has the tagline just above the pitch, the install command, the cost and Mac-only lines, the four steps and the docs links", () => {
    const copy = built("index.md");
    expect(copy.startsWith("# Code Factory\n")).toBe(true);
    for (const text of [home.pitch, home.summary, `\n${home.installCommand}\n`, home.cost, home.macOnly]) expect(copy).toContain(text);
    expect(copy).toContain(`\n${home.tagline}\n\n**${home.pitch}**\n`);
    for (const { name, text } of home.steps) expect(copy).toContain(`**${name}:** ${text}`);
    expect(copy).toContain(`${home.cost} [See pricing](${site}/pricing/).`);
    expect(copy).toContain(`](${site}/docs/)`);
    for (const path of ["install", "concepts/accounts-and-usage", "remote-access", "workers"]) {
      expect(copy).toContain(`](${site}/docs/${path}/)`);
    }
  });
});

describe("Home's Markdown copy, after the steps", () => {
  it("says what the console is, and links the questions people ask before installing", () => {
    const copy = built("index.md");
    const page = new DOMParser().parseFromString(built("index.html"), "text/html");
    const caption = page.querySelector("main figcaption")!.textContent!.trim();
    expect(copy.indexOf(caption), caption).toBeGreaterThan(copy.indexOf("**Merge gate:**"));
    const link = page.querySelector('main a[href="/docs/faq/#about-code-factory"]')!;
    expect(copy).toContain(`[${link.textContent}](${site}/docs/faq/#about-code-factory)`);
  });

  it("has the reviews, triage and wall display that the page has, each linked to its docs", () => {
    const copy = built("index.md");
    const page = new DOMParser().parseFromString(built("index.html"), "text/html");
    const items = [...page.querySelectorAll("main ul li")];
    expect(items).toHaveLength(3);
    for (const item of items) {
      const link = item.querySelector("a")!;
      const line = `- **[${link.textContent}](${site}${link.getAttribute("href")}):** ${item.querySelector("p")!.textContent}`;
      expect(copy.indexOf(line), line).toBeGreaterThan(copy.indexOf("**Merge gate:**"));
    }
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
