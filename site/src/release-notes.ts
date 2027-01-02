// The Release notes page's versions (ADR 0004): one file each in src/content/release-notes/, named for the version's tag
// (v1.2.0.md), which the tap release's notes are made from too (packaging/release_notes.sh). The page marks where they go
// with <ReleaseNotes />: components/ReleaseNotes.astro renders them there, and withReleaseNotes stands in for it in the
// page's Markdown copy. A version's date is its tag's (src/git-dates.mjs), never written in its file, which the tap release
// prints as it is. In a file, New, Changed and Fixed are h2s; here they go a level down, under their version's.
import { Fences } from "./markdown-copy";

export const RELEASE_NOTES_MARKER = "<ReleaseNotes />";

// The version's numbers, from its tag's name, which is its file's too.
function numbers(tag: string): number[] {
  const m = tag.match(/^v(\d+)\.(\d+)\.(\d+)$/);
  if (!m) throw new Error(`src/content/release-notes/${tag}.md isn't named for a plain version, such as v1.2.0.md`);
  return m.slice(1).map(Number);
}

// The versions, newest first by number: v0.10.0 is above v0.9.0. Each one's id is its tag's name.
export function newestFirst<T extends { id: string }>(versions: T[]): T[] {
  return versions
    .map((version) => ({ version, n: numbers(version.id) }))
    .sort((a, b) => b.n[0] - a.n[0] || b.n[1] - a.n[1] || b.n[2] - a.n[2])
    .map(({ version }) => version);
}

// A version's heading: 1.2.0. Its anchor is its tag's name, #v1.2.0, which the app links to (internal/update).
export function heading(tag: string): string {
  return tag.slice(1);
}

// The day a version came out, as the docs' footers write one: Dec 31, 2026.
export function day(date: Date): string {
  return date.toLocaleDateString("en", { dateStyle: "medium", timeZone: "UTC" });
}

// A version's rendered notes with each heading a level down, its id under the version's: every version has a "New".
export function nestedHtml(tag: string, html: string): string {
  return html
    .replace(/<(\/?)h([2-5])(?=[\s>])/g, (_, slash: string, level: string) => `<${slash}h${Number(level) + 1}`)
    .replace(/(<h[3-6]\b[^>]*? id=")/g, `$1${tag}-`);
}

// A page's source with the marker line replaced by every version's notes, for its Markdown copy. `dates` are the versions'
// by tag; one with none, such as a version not tagged yet, shows none.
export function withReleaseNotes(body: string, versions: { id: string; body?: string }[], dates = new Map<string, Date>()): string {
  const notes = newestFirst(versions).map(({ id, body = "" }) => {
    const fences = new Fences();
    const nested = body.trim().split("\n").map((line) => (!fences.code(line) && /^#{2,5}\s/.test(line) ? `#${line}` : line));
    const date = dates.get(id);
    return `## ${heading(id)}${date ? ` (${day(date)})` : ""}\n\n${nested.join("\n")}`;
  });
  return body
    .split("\n")
    .map((line) => (line.trim() === RELEASE_NOTES_MARKER ? notes.join("\n\n") : line))
    .join("\n");
}
