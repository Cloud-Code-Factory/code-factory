// The footer's maker line: every built page credits BK Software Development and links to its site, with the licence
// line (tests/licence.test.ts) after it, last. Home's own footer holds both. On the docs pages they come right after Starlight's own footer (edit link, prev/next, credits): Starlight's Footer has no slot, so the override wraps it and puts the lines
// just after its <footer> (a <footer> can't hold another). Reads the HTML `astro build` wrote to dist/.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const DIST = join(import.meta.dirname, "../dist");

// Every built HTML page under dist/, as its path relative to dist/.
function htmlPages(dir = DIST, rel = ""): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    if (e.isDirectory()) return htmlPages(join(dir, e.name), `${rel}${e.name}/`);
    return e.name.endsWith(".html") ? [`${rel}${e.name}`] : [];
  });
}

const pages = htmlPages();

describe("The footer's maker line", () => {
  it("is checked on Home and the FAQ, among the rest", () => {
    expect(pages).toContain("index.html");
    expect(pages).toContain("docs/faq/index.html");
  });

  it.each(pages)("credits BK Software Development, linked, at the end of %s", (path) => {
    const doc = new DOMParser().parseFromString(readFileSync(join(DIST, path), "utf8"), "text/html");
    const footer = doc.querySelector("footer");
    expect(footer, "no footer").not.toBeNull();
    const line = path === "index.html" ? footer!.firstElementChild : footer!.nextElementSibling;
    expect(line, "no maker line").not.toBeNull();
    expect(line!.nextElementSibling?.classList.contains("licence-line"), "the licence line doesn't follow it").toBe(true);
    expect(line!.nextElementSibling!.nextElementSibling, "the licence line isn't last").toBeNull();
    const link = line!.querySelector('a[href="https://bksoftwaredevelopment.com"]');
    expect(link, "no link to bksoftwaredevelopment.com").not.toBeNull();
    expect(link!.textContent?.trim()).toBe("BK Software Development");
    expect(link!.getAttribute("target")).toBeNull();
    expect(line!.textContent?.replace(/\s+/g, " ").trim()).toBe("Made by BK Software Development");
  });
});
