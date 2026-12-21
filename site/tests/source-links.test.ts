// The header's GitHub icon, on every page, and the home page's banner: both link the source repo, and show only while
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

describe("The header's GitHub icon", () => {
  it.each(pages)("links the source repo on %s, with an accessible name, only when the flag is on", (path) => {
    const links = [...page(path).querySelectorAll(`header a[href="${sourceRepo}"]`)];
    expect(links.map((a) => a.textContent?.trim())).toEqual(sourcePublic ? ["GitHub"] : []);
  });
});

// Temporary: delete this block with src/source-banner.ts.
describe("The source banner", () => {
  it.each(pages)("is on Home only, and only when the flag is on: %s", (path) => {
    const banners = [...page(path).querySelectorAll(".sl-banner")];
    if (path !== "index.html" || !sourcePublic) {
      expect(banners).toEqual([]);
      return;
    }
    expect(banners.map((b) => b.textContent?.trim())).toEqual(["Code Factory's source is now on GitHub."]);
    expect(banners[0].querySelector(`a[href="${sourceRepo}"]`)?.textContent).toBe("on GitHub");
  });
});
