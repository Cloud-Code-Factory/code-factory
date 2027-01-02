// The FAQ's two parts, questions about Code Factory and then troubleshooting, in the page and the Markdown copy
// `astro build` wrote to dist/ (make test-site builds first).
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const read = (path: string) => readFileSync(join(import.meta.dirname, "../dist/docs/faq", path), "utf8");
const doc = new DOMParser().parseFromString(read("index.html"), "text/html");
const copy = read("index.md");
const content = doc.querySelector(".sl-markdown-content")!;

const ABOUT = "About Code Factory";
const TROUBLESHOOTING = "Troubleshooting";

// Asked before installing. The first seven came with the part; the last two were on the page already.
const questions = [
  "What is Code Factory?",
  "What does it add to Claude Code alone?",
  "How does it differ from Claude Code's GitHub Action?",
  "Does it run on Linux or Windows?",
  "Where does my code go?",
  "Which Claude sign-in does it need?",
  "Is it free?",
  "What do cloud workers cost?",
  "Is Code Factory open source?",
];

// The entries' anchors from when the page was one list. People and other pages link to them, so they stay for good.
const anchors = [
  "tmux-or-gh-is-missing",
  "gh-is-not-signed-in",
  "github-is-limiting-requests",
  "a-claude-account-is-not-signed-in",
  "a-job-asks-whether-to-trust-its-folder",
  "a-job-asks-whether-to-use-the-full-screen-renderer",
  "a-job-shows-claude-codes-welcome-or-sign-in-screen",
  "a-job-stops-on-its-node-version",
  "a-job-is-waiting-on-you",
  "macos-says-code-factory-was-prevented-from-modifying-apps-on-your-mac",
  "macos-says-code-factory-would-like-to-access-files-in-your-desktop-folder",
  "a-stuck-merge",
  "auto-paused-at-the-usage-cap",
  "this-mac-is-slow",
  "a-repos-jobs-wait-or-a-worker-is-never-used",
  "what-do-cloud-workers-cost",
  "a-job-says-worker-unreachable",
  "a-worker-needs-node-or-a-repos-tool",
  "copying-text-from-the-consoles-terminal",
  "i-cant-open-the-console-from-another-device",
  "is-code-factory-open-source",
];

// Text with straight quotes: the page curls them, and the Markdown copy keeps the source's.
const plain = (text: string) => text.trim().replace(/[‘’]/g, "'").replace(/[“”]/g, '"');

// Each part's heading, with the entries under it.
const parts: { name: string; id: string; entries: Element[] }[] = [];
for (const h of content.querySelectorAll("h2, h3")) {
  if (h.tagName === "H2") parts.push({ name: plain(h.textContent!), id: h.id, entries: [] });
  else parts.at(-1)!.entries.push(h);
}

// What follows an entry's heading, up to the next heading. Starlight wraps each heading in a div with its anchor link.
function answer(heading: Element): Element[] {
  const elements: Element[] = [];
  let next = (heading.closest(".sl-heading-wrapper") ?? heading).nextElementSibling;
  while (next && !next.matches("h2, h3, .sl-heading-wrapper")) {
    elements.push(next);
    next = next.nextElementSibling;
  }
  return elements;
}

describe("The FAQ page", () => {
  it("has the questions about Code Factory first, then troubleshooting, at anchors other pages can link to", () => {
    expect(parts.map(({ name, id }) => [name, id])).toEqual([
      [ABOUT, "about-code-factory"],
      [TROUBLESHOOTING, "troubleshooting"],
    ]);
  });

  it("asks what people ask before installing in the first part", () => {
    expect(parts[0].entries.map((h) => plain(h.textContent!))).toEqual(questions);
  });

  it.each(parts[0].entries.map((h) => [h.textContent!, h] as const))("answers “%s” in a paragraph, with a link to more", (_, heading) => {
    const elements = answer(heading);
    expect(elements[0]?.tagName).toBe("P");
    expect(elements.some((el) => el.querySelector("a[href]"))).toBe(true);
  });

  it.each(anchors)("still has #%s on an entry", (id) => {
    expect(doc.getElementById(id)?.tagName).toBe("H3");
  });

  it("states no price", () => {
    expect(content.textContent).not.toMatch(/[$€£]\s?\d/);
  });
});

describe("The FAQ's Markdown copy", () => {
  it("has both parts, with the same entries in each", () => {
    const headings = [...copy.matchAll(/^(##|###) (.+)$/gm)].map(([, level, text]) => `${level} ${plain(text)}`);
    expect(headings).toEqual(parts.flatMap(({ name, entries }) => [`## ${name}`, ...entries.map((h) => `### ${plain(h.textContent!)}`)]));
  });
});
