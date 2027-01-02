// @ts-check
// When each page last changed and when each version came out, from git, so nobody keeps the dates by hand (ADR 0004).
// They need the whole history and the tags: in a shallow clone, where git would give every file the one commit it has,
// there are none. The sitemap (astro.config.mjs) and the pages both ask here, so they agree.
import { spawnSync } from "node:child_process";
import { existsSync, readdirSync } from "node:fs";

const CONTENT = "src/content";

// What git prints, run from the site's folder, which npm runs the build in. Nothing if it can't say, as outside a repo.
/** @param {string[]} args */
function git(...args) {
  const { status, stdout } = spawnSync("git", args, { encoding: "utf8" });
  return status === 0 ? stdout.trim() : "";
}

/** @type {boolean | undefined} */
let whole;
const wholeHistory = () => (whole ??= git("rev-parse", "--is-shallow-repository") === "false");

/** @param {string} seconds */
const fromUnix = (seconds) => new Date(Number(seconds) * 1000);

/** @param {string} dir */
const markdownFiles = (dir) =>
  readdirSync(`${CONTENT}/${dir}`, { recursive: true, encoding: "utf8" })
    .filter((file) => /\.mdx?$/.test(file))
    .map((file) => `${CONTENT}/${dir}/${file}`)
    .sort();

// The files a page's words are in, by its path ("/docs/install/"); none for a path that is no page of ours.
/**
 * @param {string} path
 * @returns {string[]}
 */
export function sources(path) {
  if (path === "/") return ["src/home.ts"];
  if (path === "/pricing/") return ["src/pricing.ts"];
  // The page is its versions; the newest terms are the ones at /terms/ (src/legal.ts).
  if (path === "/docs/release-notes/") return markdownFiles("release-notes");
  if (path === "/terms/") return markdownFiles("legal/terms").slice(-1);
  if (path.startsWith("/docs/")) {
    // A docs page's address is its file's path in lower case, and a folder's is its index.
    return markdownFiles("docs").filter((file) => {
      const id = file.slice(`${CONTENT}/docs/`.length).replace(/(\/index)?\.mdx?$/, "");
      return `/${id.toLowerCase()}/` === path;
    });
  }
  return [`${CONTENT}/legal${path.replace(/\/$/, "")}.md`].filter((file) => existsSync(file));
}

// When a page last changed: the newest commit that touched its source.
/**
 * @param {string} path
 * @returns {Date | undefined}
 */
export function lastChanged(path) {
  const files = sources(path);
  if (files.length === 0 || !wholeHistory()) return undefined;
  const seconds = git("log", "--max-count=1", "--format=%ct", "--", ...files);
  return seconds ? fromUnix(seconds) : undefined;
}

// Each version's date, by its tag's name: when it was tagged, or the commit's date for a tag that keeps none of its own.
/** @returns {Map<string, Date>} */
export function tagDates() {
  if (!wholeHistory()) return new Map();
  const lines = git("for-each-ref", "--format=%(refname:strip=2) %(creatordate:unix)", "refs/tags/v*").split("\n");
  return new Map(
    lines.filter(Boolean).map((line) => {
      const [tag, seconds] = line.split(" ");
      return [tag, fromUnix(seconds)];
    }),
  );
}
