// The picture a shared link to the site shows (public/share.png, made by make site-shots): every page names it. Reads what
// `astro build` wrote to dist/ (make test-site builds first).
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { pitch, title } from "../src/home";

const DIST = join(import.meta.dirname, "../dist");
const pages = readdirSync(DIST, { recursive: true, encoding: "utf8" }).filter((path) => path.endsWith(".html"));

// The one content of each of a page's meta tags of this name: a second tag would leave a client to choose.
function meta(path: string, name: string): string {
  const doc = new DOMParser().parseFromString(readFileSync(join(DIST, path), "utf8"), "text/html");
  const tags = [...doc.head.querySelectorAll(`meta[property="${name}"], meta[name="${name}"]`)];
  expect(tags, name).toHaveLength(1);
  return tags[0].getAttribute("content")!;
}

describe("The share picture", () => {
  it("is looked for on every kind of page", () => {
    expect(pages).toEqual(
      expect.arrayContaining(["index.html", "pricing/index.html", "docs/index.html", "terms/index.html", "privacy/index.html", "404.html"]),
    );
  });

  it.each(pages)("is named on %s by an absolute address, and is in the build at the size given", (path) => {
    const url = new URL(meta(path, "og:image")); // throws on a relative address
    expect(url.origin).toBe("https://codefactory.cloud");
    const png = readFileSync(join(DIST, url.pathname));
    expect(png.toString("hex", 0, 8)).toBe("89504e470d0a1a0a");
    expect([png.readUInt32BE(16), png.readUInt32BE(20)]).toEqual([1200, 630]);
    expect([meta(path, "og:image:width"), meta(path, "og:image:height")]).toEqual(["1200", "630"]);
  });

  it.each(pages)("is described on %s, its words included, and shown in a large card", (path) => {
    const alt = meta(path, "og:image:alt").toLowerCase();
    for (const words of [title, pitch, "console"]) expect(alt).toContain(words.toLowerCase());
    expect(meta(path, "twitter:card")).toBe("summary_large_image");
  });
});
