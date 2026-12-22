// The header's GitHub link, on every page (an icon in the docs): it links the source repo, and shows only while
// `sourcePublic` in src/licence.mjs is on. Reads the HTML `astro build` wrote to dist/, built with the flag as
// committed. That a build with the flag off has no link to the repo at all is in tests/licence.test.ts.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { sourcePublic, sourceRepo } from "../src/licence.mjs";

const DIST = join(import.meta.dirname, "../dist");

const pages = readdirSync(DIST, { recursive: true, encoding: "utf8" }).filter((path) => path.endsWith(".html"));

function page(path: string): Document {
  return new DOMParser().parseFromString(readFileSync(join(DIST, path), "utf8"), "text/html");
}

describe("The header's GitHub link", () => {
  it.each(pages)("links the source repo on %s, with an accessible name, only when the flag is on", (path) => {
    const links = [...page(path).querySelectorAll(`header a[href="${sourceRepo}"]`)];
    expect(links.map((a) => a.textContent?.trim())).toEqual(sourcePublic ? ["GitHub"] : []);
  });
});
