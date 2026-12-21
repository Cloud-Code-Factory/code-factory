// robots.txt: crawlers find the sitemap from it. Reads what `astro build` wrote to dist/ (make test-site builds
// first). The Sitemap URL is checked against `site` in astro.config.mjs, so the two can't drift apart.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// `site` as astro.config.mjs sets it (read as text: importing the config pulls Starlight into the test environment).
const site = readFileSync(join(import.meta.dirname, "../astro.config.mjs"), "utf8").match(/^\s*site:\s*"([^"]+)"/m)?.[1];

function built(path: string): string {
  const file = join(import.meta.dirname, "../dist", path);
  if (!existsSync(file)) throw new Error(`dist/${path} is missing: run astro build first`);
  return readFileSync(file, "utf8");
}

describe("robots.txt", () => {
  it("points crawlers at the sitemap index on the site's own origin", () => {
    expect(site).toBe("https://codefactory.cloud");
    const sitemap = new URL("/sitemap-index.xml", site).href;
    expect(built("robots.txt").split(/\r?\n/)).toContain(`Sitemap: ${sitemap}`);
  });

  it("names a sitemap the build actually wrote", () => {
    expect(built("sitemap-index.xml")).toContain("<sitemapindex");
  });
});
