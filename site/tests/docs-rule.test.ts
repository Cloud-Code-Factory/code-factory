// The site docs rule in CLAUDE.md says which page goes with a change, so it names every docs page by its title, and Pricing, the home for prices: a page
// added or renamed without it would be one nobody is told to update.
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { sidebarIds } from "../src/markdown-copy";
import { sidebar } from "../src/site-settings.mjs";

const ROOT = join(import.meta.dirname, "../..");
const rule = readFileSync(join(ROOT, "CLAUDE.md"), "utf8").split(/^### /m).find((section) => section.startsWith("Site docs\n")) ?? "";

function title(id: string): string {
  const base = join(ROOT, "site/src/content/docs", id.replace("/concepts/", "/Concepts/"));
  const file = [`${base}.md`, `${base}.mdx`, `${base}/index.md`].find((path) => existsSync(path));
  if (!file) throw new Error(`no source for ${id}`);
  return /^title: (.+)$/m.exec(readFileSync(file, "utf8"))![1];
}

describe("The site docs rule in CLAUDE.md", () => {
  it.each(sidebarIds(sidebar).map((id) => [title(id)]))("names the %s page", (name) => {
    expect(rule).toContain(`**${name}**`);
  });

  it("names Pricing, as the one home for prices", () => {
    expect(rule).toMatch(/^- \*\*Pricing\*\*:.*one home for prices/m);
  });
});
