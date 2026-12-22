// A page's Markdown copy, for answer engines and agents: /<page>/index.md beside the page's index.html, and the
// index of them in /llms.txt. Pure functions over a page's source; src/pages/[...slug]/index.md.ts and
// src/pages/llms.txt.ts call them when the site builds.

// A sidebar entry as src/site-settings.mjs writes them (Starlight's sidebar config, the forms this site uses).
export type SidebarEntry = string | { label?: string; link?: string; slug?: string; items?: SidebarEntry[] };

// The docs ids of the sidebar's pages, in sidebar order: "index" for Home, "docs/concepts/queue" for a page in a group.
export function sidebarIds(sidebar: SidebarEntry[]): string[] {
  return sidebar.flatMap((entry): string[] => {
    if (typeof entry === "string") return [entry];
    if (entry.items) return sidebarIds(entry.items);
    if (entry.slug !== undefined) return [entry.slug];
    if (entry.link !== undefined && entry.link.startsWith("/")) return [entry.link.replace(/^\/|\/$/g, "") || "index"];
    throw new Error(`sidebar entry ${JSON.stringify(entry)} has no page this site can copy`);
  });
}

// A docs id's page path: "/" for Home, "/docs/install/" for docs/install.
export function pagePath(id: string): string {
  return id === "index" ? "/" : `/${id}/`;
}

// The Markdown copy's address on the site.
export function markdownUrl(site: string, id: string): string {
  return new URL(`${pagePath(id)}index.md`, site).href;
}

export interface Page {
  id: string;
  title: string;
  description?: string;
}

// /llms.txt, as llmstxt.org lays it out: the site's title and summary, then a line for each page, at its Markdown copy.
export function llmsTxt(site: string, title: string, summary: string, pages: Page[]): string {
  const lines = pages.map((p) => `- [${p.title}](${markdownUrl(site, p.id)})${p.description ? `: ${p.description}` : ""}`);
  return `# ${title}\n\n> ${summary}\n\n## Pages\n\n${lines.join("\n")}\n`;
}

// The image paths a page's source references (Markdown images, as written: "../../assets/shots/queue.png").
export function imageRefs(body: string): string[] {
  const refs = new Set<string>();
  for (const line of outsideCode(body)) {
    for (const m of withoutInlineCode(line).matchAll(/!\[[^\]]*\]\(([^)\s]+)/g)) refs.add(m[1]);
  }
  return [...refs];
}

// A line with its inline code spans blanked, so nothing in them reads as a link.
function withoutInlineCode(line: string): string {
  return line.replace(/`[^`]*`/g, "``");
}

// Fenced code blocks, line by line: code(line) says whether the line is part of one (its fences included). A block
// ends only at a fence of the same character, at least as long as the one that opened it, with nothing after it.
export class Fences {
  private open: string | null = null;

  code(line: string): boolean {
    const trimmed = line.trimStart();
    if (this.open === null) {
      const f = trimmed.match(/^(`{3,}|~{3,})/)?.[1];
      if (f) this.open = f;
      return f !== undefined;
    }
    const close = trimmed.match(/^(`{3,}|~{3,})\s*$/)?.[1];
    if (close && close[0] === this.open[0] && close.length >= this.open.length) this.open = null;
    return true;
  }
}

// The lines of a source that aren't in a fenced code block.
function outsideCode(body: string): string[] {
  const fences = new Fences();
  return body.split("\n").filter((line) => !fences.code(line));
}

export interface CopyInput {
  site: string; // the site's origin, `site` in astro.config.mjs
  id: string; // the page's docs id
  title: string;
  body: string; // the page's source after its frontmatter
  images: Record<string, string>; // an image path as the source writes it → its URL in the built site
}

const ASIDE_OPEN = /^:::(note|tip|caution|danger)(?:\[(.*)\])?\s*$/;

// A page's Markdown copy: its title as an H1, then its body as plain Markdown. MDX imports and components and
// Starlight asides become Markdown (a card's title becomes a heading; an aside, a blockquote), relative links become
// absolute URLs on the site, and an image points at the file the built site serves.
export function markdownCopy({ site, id, title, body, images }: CopyInput): string {
  const base = new URL(pagePath(id), site);
  const out: string[] = [];
  const fences = new Fences();
  // The MDX components the line is inside, each with the indent of its content (set by its first non-blank line),
  // which comes off so Markdown doesn't read the content as code.
  const components: (number | null)[] = [];
  let aside = false;

  for (const raw of body.split("\n")) {
    let line = raw;
    if (components.length > 0 && line.trim() !== "") {
      const indent = line.match(/^ */)![0].length;
      if (components[components.length - 1] === null) components[components.length - 1] = indent;
      line = line.slice(Math.min(indent, components[components.length - 1]!));
    }
    if (fences.code(line)) {
      out.push(aside ? `> ${line}` : line);
      continue;
    }

    if (/^import\s.+\sfrom\s/.test(line) || /^export\s/.test(line)) continue;

    const open = line.match(ASIDE_OPEN);
    if (open) {
      aside = true;
      out.push(`> **${open[2] || open[1][0].toUpperCase() + open[1].slice(1)}**`, ">");
      continue;
    }
    if (aside && /^:::\s*$/.test(line)) {
      aside = false;
      continue;
    }

    // MDX components, alone on their lines: <X />, </X>, <X ...>.
    if (/^\s*<[A-Z][\w.]*\b[^>]*\/>\s*$/.test(line)) continue;
    if (/^\s*<\/[A-Z][\w.]*>\s*$/.test(line)) {
      components.pop();
      out.push("");
      continue;
    }
    const component = line.match(/^\s*<[A-Z][\w.]*\b([^>]*)>\s*$/);
    if (component) {
      components.push(null);
      const heading = component[1].match(/\btitle="([^"]*)"/)?.[1];
      if (heading) out.push("", `### ${heading}`, "");
      continue;
    }
    line = absoluteLinks(line, base, images);
    out.push(aside ? (line === "" ? ">" : `> ${line}`) : line);
  }

  const text = out.join("\n").replace(/\n{3,}/g, "\n\n").trim();
  return `# ${title}\n\n${text}\n`;
}

// A line's links and images, made absolute, leaving inline code alone.
function absoluteLinks(line: string, base: URL, images: Record<string, string>): string {
  return line
    .split(/(`[^`]*`)/)
    .map((part, i) =>
      i % 2 === 1
        ? part
        : part.replace(/(!?)\[([^\]]*)\]\(([^)\s]+)((?:\s+"[^"]*")?)\)/g, (_, bang: string, text: string, url: string, t: string) => {
            const target = bang && images[url] ? images[url] : url;
            return `${bang}[${text}](${absolute(target, base)}${t})`;
          }),
    )
    .join("");
}

// Whether a URL names its scheme (https:, mailto: …).
export function hasScheme(url: string): boolean {
  return /^[a-z][a-z0-9+.-]*:/i.test(url);
}

function absolute(url: string, base: URL): string {
  if (hasScheme(url)) return url;
  return new URL(url, base).href;
}
