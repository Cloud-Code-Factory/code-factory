// The Release notes page: src/release-notes.ts, and the page and its Markdown copy as `astro build` wrote them to dist/
// (make test-site builds first).
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { nestedHtml, newestFirst, withReleaseNotes } from "../src/release-notes";

const root = join(import.meta.dirname, "..");
const read = (path: string) => readFileSync(join(root, path), "utf8");
const FILES = "src/content/release-notes";
const tags = newestFirst(readdirSync(join(root, FILES)).map((file) => ({ id: file.replace(/\.md$/, "") }))).map(({ id }) => id);
const OLDER = "https://github.com/Cloud-Code-Factory/homebrew-tap/releases";

const page = new DOMParser().parseFromString(read("dist/docs/release-notes/index.html"), "text/html");

describe("newestFirst", () => {
  const order = (...ids: string[]) => newestFirst(ids.map((id) => ({ id }))).map(({ id }) => id);

  it("goes by version number, not by name", () => {
    expect(order("v0.10.0", "v0.4.0", "v0.9.0", "v1.0.0", "v0.9.10", "v0.9.2")).toEqual(["v1.0.0", "v0.10.0", "v0.9.10", "v0.9.2", "v0.9.0", "v0.4.0"]);
  });

  it("refuses a file that isn't named for a plain version", () => {
    for (const id of ["0.4.0", "v0.4", "v0.4.0-rc.1", "README"]) expect(() => order(id)).toThrow(/isn't named for a plain version/);
  });
});

describe("nestedHtml", () => {
  it("puts each heading a level down, with its id under the version's", () => {
    expect(nestedHtml("v1.2.0", '<h2 id="new">New</h2>\n<p>x</p>\n<h3 id="a">A</h3>')).toBe(
      '<h3 id="v1.2.0-new">New</h3>\n<p>x</p>\n<h4 id="v1.2.0-a">A</h4>',
    );
  });
});

describe("withReleaseNotes", () => {
  it("replaces the marker with every version, 0.10.0 above 0.9.0, headings a level down outside code", () => {
    const versions = [
      { id: "v0.9.0", body: "## New\n- nine\n" },
      { id: "v0.10.0", body: "## Fixed\n- ten\n\n```sh\n## a comment\n```\n" },
    ];
    expect(withReleaseNotes("Before\n\n<ReleaseNotes />\n\nAfter", versions)).toBe(
      "Before\n\n## 0.10.0\n\n### Fixed\n- ten\n\n```sh\n## a comment\n```\n\n## 0.9.0\n\n### New\n- nine\n\nAfter",
    );
  });

  it("puts a version's date beside its heading, in UTC, and nothing beside one with none", () => {
    const versions = [{ id: "v0.9.0", body: "nine" }, { id: "v0.10.0", body: "ten" }];
    const dates = new Map([["v0.9.0", new Date("2026-12-31T23:30:00Z")]]);
    expect(withReleaseNotes("<ReleaseNotes />", versions, dates)).toBe("## 0.10.0\n\nten\n\n## 0.9.0 (Dec 31, 2026)\n\nnine");
  });
});

describe("The Release notes page", () => {
  it("lists every version under its anchor, newest first: 0.6.0 above 0.4.0", () => {
    const versions = [...page.querySelectorAll(".sl-markdown-content h2")].filter((h) => /^\d/.test(h.textContent!));
    expect(versions.map((h) => h.id)).toEqual(tags);
    expect(versions.map((h) => `v${h.firstChild!.textContent!.trim()}`)).toEqual(tags);
    expect(tags.indexOf("v0.6.0")).toBeGreaterThanOrEqual(0);
    expect(tags.indexOf("v0.6.0")).toBeLessThan(tags.indexOf("v0.4.0"));
  });

  it("shows each version's own notes under it, with no id used twice", () => {
    expect(page.getElementById("v0.6.0-new")?.tagName).toBe("H3");
    expect(page.getElementById("v0.6.0-new")?.nextElementSibling?.textContent).toContain("Images in Claude windows:");
    expect(page.getElementById("v0.4.0-new")?.nextElementSibling?.textContent).toContain("Choose the model:");
    const ids = [...page.querySelectorAll(".sl-markdown-content [id]")].map((e) => e.id);
    expect(new Set(ids).size).toBe(ids.length);
  });

  it("ends with a link to the older releases", () => {
    const links = [...page.querySelectorAll(".sl-markdown-content a[href]")].map((a) => a.getAttribute("href"));
    expect(links.at(-1)).toBe(OLDER);
  });

  it("is where the app's release notes link goes", () => {
    const address = read("../internal/update/update.go").match(/^const ReleaseNotesPage = "([^"]+)"$/m)?.[1];
    expect(address).toBe(page.querySelector('link[rel="canonical"]')?.getAttribute("href"));
  });

  it("is linked from Updating", () => {
    const updating = new DOMParser().parseFromString(read("dist/docs/updating/index.html"), "text/html");
    expect(updating.querySelector('main a[href="/docs/release-notes/"]')).not.toBeNull();
  });
});

describe("The Release notes page's Markdown copy", () => {
  it("has every version's notes, and the link to the older ones", () => {
    const copy = read("dist/docs/release-notes/index.md");
    for (const tag of tags) {
      expect(copy.split("\n").map((l) => l.replace(/ \(.+\)$/, ""))).toContain(`## ${tag.slice(1)}`);
      for (const line of read(`${FILES}/${tag}.md`).split("\n").filter((l) => l.startsWith("- "))) expect(copy).toContain(line);
    }
    expect(copy.search(/\n## 0\.6\.0\b/)).toBeLessThan(copy.search(/\n## 0\.4\.0\b/));
    expect(copy).toContain(`](${OLDER})`);
    expect(copy).not.toContain("ReleaseNotes");
  });
});
