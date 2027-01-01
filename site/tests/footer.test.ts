// The footer's maker and status lines: every built page credits BK Software Development and links to its site, with the licence
// line (tests/licence.test.ts) after it and the link to Code Factory Cloud's status page last. The product pages' own footer (Home, Pricing) holds all three. On the docs pages they come right after Starlight's own footer (edit link, prev/next, credits): Starlight's Footer has no slot, so the override wraps it and puts the lines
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

describe("The footer's maker and status lines", () => {
  it("is checked on Home and the FAQ, among the rest", () => {
    expect(pages).toContain("index.html");
    expect(pages).toContain("docs/faq/index.html");
  });

  it.each(pages)("credits BK Software Development, linked, at the end of %s", (path) => {
    const doc = new DOMParser().parseFromString(readFileSync(join(DIST, path), "utf8"), "text/html");
    const footer = doc.querySelector("footer");
    expect(footer, "no footer").not.toBeNull();
    const line = ["index.html", "pricing/index.html"].includes(path) ? footer!.firstElementChild : footer!.nextElementSibling;
    expect(line, "no maker line").not.toBeNull();
    expect(line!.nextElementSibling?.classList.contains("licence-line"), "the licence line doesn't follow it").toBe(true);
    const status = line!.nextElementSibling!.nextElementSibling;
    expect(status?.classList.contains("status-line"), "the status line doesn't follow the licence line").toBe(true);
    expect(status!.nextElementSibling, "the status line isn't last").toBeNull();
    expect(status!.textContent?.trim()).toBe("Code Factory Cloud status");
    expect(status!.querySelector("a")?.getAttribute("href")).toBe("https://status.codefactory.cloud");
    const link = line!.querySelector('a[href="https://bksoftwaredevelopment.com"]');
    expect(link, "no link to bksoftwaredevelopment.com").not.toBeNull();
    expect(link!.textContent?.trim()).toBe("BK Software Development");
    expect(link!.getAttribute("target")).toBeNull();
    expect(line!.textContent?.replace(/\s+/g, " ").trim()).toBe("Made by BK Software Development");
  });
});
