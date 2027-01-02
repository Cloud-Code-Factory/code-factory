// Each sidebar page's Markdown copy, at /<page>/index.md beside its index.html (Home's is ../index.md.ts), made from
// the page's source in src/content/docs/ when the site builds. The site's Worker serves it for Accept: text/markdown.
import type { APIRoute, GetStaticPaths, ImageMetadata } from "astro";
import { getImage } from "astro:assets";
import { getCollection, getEntry } from "astro:content";
import { posix } from "node:path";
import { tagDates } from "../../git-dates.mjs";
import { withSourceLink } from "../../licence.mjs";
import { hasScheme, imageRefs, markdownCopy, sidebarIds } from "../../markdown-copy";
import { withReleaseNotes } from "../../release-notes";
import { sidebar } from "../../site-settings.mjs";

export const getStaticPaths = (() =>
  sidebarIds(sidebar).map((id) => ({ params: { slug: id }, props: { id } }))) satisfies GetStaticPaths;

// Every image under src/assets, by its path from the project root ("src/assets/shots/queue.png").
const assets = import.meta.glob<ImageMetadata>("/src/assets/**/*.{png,jpg,jpeg,webp,avif,gif,svg}", { eager: true, import: "default" });

export const GET: APIRoute = async ({ props, site }) => {
  const { id } = props as { id: string };
  const entry = await getEntry("docs", id);
  if (!entry || !entry.filePath || entry.body === undefined) throw new Error(`docs page ${id} has no source to copy`);
  if (!site) throw new Error("astro.config.mjs sets no site");

  // An image the source references, as the built page serves it.
  const images: Record<string, string> = {};
  for (const ref of imageRefs(entry.body)) {
    if (hasScheme(ref) || ref.startsWith("/")) continue;
    const meta = assets[`/${posix.join(posix.dirname(entry.filePath), ref)}`];
    if (!meta) throw new Error(`${entry.filePath}: image ${ref} isn't under src/assets`);
    images[ref] = (await getImage({ src: meta })).src;
  }

  const body = withReleaseNotes(withSourceLink(entry.body), await getCollection("releaseNotes"), tagDates());
  const text = markdownCopy({ site: site.href, id, title: entry.data.title, body, images });
  return new Response(text, { headers: { "Content-Type": "text/markdown; charset=utf-8" } });
};
