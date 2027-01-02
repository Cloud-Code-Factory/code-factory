// When each page last changed and when each version came out, as built into dist/ (make test-site builds first). The dates
// are git's (src/git-dates.mjs), so what is there varies with the clone: a shallow one has none.
import { spawnSync } from "node:child_process";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { sources } from "../src/git-dates.mjs";

const SITE = "https://codefactory.cloud";
const ROOT = join(import.meta.dirname, "..");
const DIST = join(ROOT, "dist");
const read = (file: string) => readFileSync(join(DIST, file), "utf8");
const page = (path: string) => new DOMParser().parseFromString(read(`${path}index.html`), "text/html");
const git = (...args: string[]) => spawnSync("git", args, { cwd: ROOT, encoding: "utf8" }).stdout?.trim() ?? "";

const history = git("rev-parse", "--is-shallow-repository") === "false";
const tags = new Set(history ? git("tag", "--list", "v*").split("\n") : []);

// Each page's path in the sitemap, and its date there.
const sitemap = new Map(
  readdirSync(DIST)
    .filter((file) => /^sitemap-\d+\.xml$/.test(file))
    .flatMap((file) => [...read(file).matchAll(/<url><loc>([^<]+)<\/loc>(?:<lastmod>([^<]+)<\/lastmod>)?/g)])
    .map(([, url, date]): [string, string | undefined] => [url.slice(SITE.length), date]),
);

// A real moment in the repo's life, and not the build's own: the first commit is from 2026.
function expectReal(date: string) {
  expect(new Date(date).toISOString().slice(0, date.length)).toBe(date);
  expect(Date.parse(date)).toBeGreaterThan(Date.parse("2026-01-01"));
  expect(Date.parse(date)).toBeLessThanOrEqual(Date.now());
}
const shown = (time: Element) =>
  new Date(time.getAttribute("datetime")!).toLocaleDateString("en", { dateStyle: "medium", timeZone: "UTC" });

describe("The date a page last changed", () => {
  it.each([...sitemap.keys()])("has a source to come from on %s", (path) => {
    expect(sources(path)).not.toEqual([]);
  });

  it.each([...sitemap])("is a real one, or left out, in the sitemap for %s", (_, date) => {
    if (!history) expect(date).toBeUndefined();
    if (date) expectReal(date);
  });

  it.each([...sitemap].filter(([path]) => path.startsWith("/docs/")))("is the sitemap's on %s", (path, date) => {
    const time = page(path).querySelector("footer .meta time");
    expect(time?.getAttribute("datetime")).toBe(date);
    if (time) expect(time.textContent!.trim()).toBe(shown(time));
  });

  // Their sources have long been committed, one of each kind of page.
  it.runIf(history).each(["/", "/pricing/", "/docs/", "/docs/concepts/queue/", "/docs/faq/", "/docs/release-notes/", "/terms/", "/privacy/"])(
    "is there with the full history, on %s",
    (path) => expect(sitemap.get(path)).toBeDefined(),
  );
});

describe("The date a version came out", () => {
  const versions = [...page("/docs/release-notes/").querySelectorAll(".sl-markdown-content h2[id^=v]")];
  const copy = read("docs/release-notes/index.md").split("\n");

  it.each(versions.map((h): [string, Element] => [h.id, h]))("is beside %s if it has a tag, and in the Markdown copy", (tag, heading) => {
    const time = heading.querySelector("time");
    expect(time !== null).toBe(tags.has(tag));
    if (time) {
      expectReal(time.getAttribute("datetime")!);
      expect(time.textContent).toBe(shown(time));
    }
    expect(copy).toContain(`## ${tag.slice(1)}${time ? ` (${time.textContent})` : ""}`);
  });
});
