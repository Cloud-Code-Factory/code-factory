// The licence and the source link: the footer and the FAQ name the licence on every build; the link to the
// source repo shows only while `sourcePublic` in src/licence.mjs is on, which stays off until the repo goes public.
// The first block checks both states of the flag for the Markdown copy; the rest read the HTML and Markdown
// `astro build` wrote to dist/, built with the flag as committed (components/SourceLink.astro renders the page's).
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { licence, SOURCE_LINK_MARKER, sourcePublic, sourceRepo, withSourceLink } from "../src/licence.mjs";

const DIST = join(import.meta.dirname, "../dist");

function built(path: string): string {
  const file = join(DIST, path);
  if (!existsSync(file)) throw new Error(`dist/${path} is missing: run astro build first`);
  return readFileSync(file, "utf8");
}

function htmlPages(dir = DIST, rel = ""): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    if (e.isDirectory()) return htmlPages(join(dir, e.name), `${rel}${e.name}/`);
    return e.name.endsWith(".html") ? [`${rel}${e.name}`] : [];
  });
}

const parse = (html: string) => new DOMParser().parseFromString(html, "text/html");

describe("the source link, either way the flag is set", () => {
  const body = `Before.\n\n${SOURCE_LINK_MARKER}\n\nAfter.\n`;

  it("names the licence by its SPDX id", () => {
    expect(licence.id).toBe("FSL-1.1-ALv2");
  });

  it("leaves the Markdown copy without the marker or a link while the repo is private", () => {
    const text = withSourceLink(body, false);
    expect(text).not.toContain(SOURCE_LINK_MARKER);
    expect(text).not.toContain(sourceRepo);
    expect(text).toContain("Before.");
    expect(text).toContain("After.");
  });

  it("puts the repo link in the Markdown copy once it's public", () => {
    const text = withSourceLink(body, true);
    expect(text).not.toContain(SOURCE_LINK_MARKER);
    expect(text).toContain(`](${sourceRepo})`);
  });
});

describe("the built site, with the flag as committed", () => {
  it.each(htmlPages())("%s's footer names the licence, and links the source only when the flag is on", (path) => {
    const html = built(path);
    const line = parse(html).querySelector(".licence-line");
    expect(line, "no licence line").not.toBeNull();
    expect(line!.textContent?.replace(/\s+/g, " ").trim()).toBe(`Source available under ${licence.id}`);
    expect(line!.querySelector(`a[href="${licence.url}"]`)?.textContent?.trim()).toBe(licence.id);
    expect(html.includes(sourceRepo)).toBe(sourcePublic);
  });

  it("answers what the licence is in the FAQ", () => {
    const doc = parse(built("faq/index.html"));
    const heading = [...doc.querySelectorAll("h2")].find((h) => /open source/i.test(h.textContent!));
    expect(heading, "no licence question in the FAQ").toBeDefined();
    const text = doc.querySelector("main")!.textContent!;
    expect(text).toContain(licence.id);
    expect(text).toContain("Apache-2.0");
    expect(doc.body.innerHTML).not.toContain("SourceLink");
  });

  it("carries the FAQ's licence answer into its Markdown copy, without the marker", () => {
    const md = built("faq/index.md");
    expect(md).toMatch(/^## .*open source/im);
    expect(md).toContain(licence.id);
    expect(md).not.toContain(SOURCE_LINK_MARKER);
    expect(md.includes(sourceRepo)).toBe(sourcePublic);
  });
});
