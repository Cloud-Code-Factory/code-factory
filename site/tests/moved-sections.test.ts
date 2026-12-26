// The docs sections that moved (src/moved-sections.ts): the script that forwards a visitor who comes
// with an old anchor, and the list, checked against what `astro build` wrote to dist/ (make test-site builds first).
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { forwardMovedSection, movedSections } from "../src/moved-sections";

const DIST = join(import.meta.dirname, "../dist");

function page(path: string): Document {
  const file = join(DIST, path, "index.html");
  if (!existsSync(file)) throw new Error(`${path} isn't a built page`);
  return new DOMParser().parseFromString(readFileSync(file, "utf8"), "text/html");
}

// An address's page and anchor, the anchor null for a whole page.
function parts(address: string): [string, string | null] {
  const [path, anchor] = address.split("#");
  return [path, anchor ?? null];
}

function resolves(address: string): boolean {
  const [path, anchor] = parts(address);
  const doc = page(path);
  return anchor === null || doc.getElementById(anchor) !== null;
}

describe("The forwarding script", () => {
  const sections = { "/docs/old/#gone": "/docs/new/#here", "/docs/old/#whole-page": "/docs/new/" };
  const replace = vi.fn<(url: string) => void>();

  // A visit to an address on the site. go() then follows another anchor on the same page.
  function visit(address: string) {
    const location = { pathname: "", hash: "", replace };
    const go = (to: string) => {
      const { pathname, hash } = new URL(to, "https://codefactory.cloud");
      Object.assign(location, { pathname, hash });
    };
    go(address);
    const visit = Object.assign(new EventTarget(), { location });
    forwardMovedSection(sections, visit);
    return (to: string) => {
      go(to);
      visit.dispatchEvent(new Event("hashchange"));
    };
  }

  beforeEach(() => {
    replace.mockReset();
  });

  it("takes a visitor with a moved anchor to its new address, in place of the old one in their history", () => {
    visit("/docs/old/#gone");
    expect(replace).toHaveBeenCalledExactlyOnceWith("/docs/new/#here");
  });

  it("takes a section that became a page to the top of it", () => {
    visit("/docs/old/#whole-page");
    expect(replace).toHaveBeenCalledExactlyOnceWith("/docs/new/");
  });

  it.each(["/docs/old/", "/docs/old/#still-here", "/docs/other/#gone"])("leaves a visitor to %s where they are", (address) => {
    visit(address);
    expect(replace).not.toHaveBeenCalled();
  });

  it("forwards a moved anchor opened while the old page is already showing", () => {
    const go = visit("/docs/old/");
    go("/docs/old/#gone");
    expect(replace).toHaveBeenCalledExactlyOnceWith("/docs/new/#here");
  });
});

const forwards = (path: string) => page(path).querySelector("[data-moved-sections]") !== null;

describe.each(Object.entries(movedSections))("%s, now %s", (from, to) => {
  const [oldPage, oldAnchor] = parts(from);

  it("has left an old page that still exists, and that runs the script", () => {
    expect(oldAnchor).toBeTruthy();
    expect(page(oldPage).getElementById(oldAnchor!)).toBeNull();
    expect(forwards(oldPage)).toBe(true);
  });

  it("is at its new address", () => {
    expect(resolves(to)).toBe(true);
  });

  // A section that moved within its page needs no link: the visitor is on the page already.
  it.skipIf(parts(to)[0] === oldPage)("is linked from the old page's text, for a visitor without JavaScript", () => {
    const links = [...page(oldPage).querySelectorAll(".sl-markdown-content a[href]")].map((a) => parts(a.getAttribute("href")!)[0]);
    expect(links).toContain(parts(to)[0]);
  });
});

it("Only the pages that sections moved from run the script", () => {
  const pages = readdirSync(DIST, { recursive: true, encoding: "utf8" })
    .filter((path) => /^docs\/(.*\/)?index\.html$/.test(path))
    .map((path) => `/${path.replace(/index\.html$/, "")}`);
  const old = new Set(Object.keys(movedSections).map((from) => parts(from)[0]));
  expect(pages.filter(forwards).sort()).toEqual([...old].sort());
});

// Consoles already installed link to these, and can't be changed. They stay here for good, moved or not.
describe("The sections released consoles link to", () => {
  it.each([
    "/docs/workers/#keychain-locked-macos-workers",
    "/docs/workers/#outdated-encryption",
    "/docs/workers/#sign-in-with-a-token",
    "/docs/remote-access/#a-wall-display",
  ])("%s still leads to its section", (address) => {
    expect(resolves(movedSections[address] ?? address)).toBe(true);
  });
});
