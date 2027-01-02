// A docs page's search title, `searchTitle` in its frontmatter (src/content.config.ts), as its <title> and its shared
// title. It names Code Factory itself, so nothing is added to it. The H1, the sidebar, the previous and next links and
// llms.txt go on using `title`. Starlight runs this for each of its pages (`routeMiddleware` in astro.config.mjs).
import { defineRouteMiddleware } from "@astrojs/starlight/route-data";

export const onRequest = defineRouteMiddleware(({ locals }) => {
  const { entry, head } = locals.starlightRoute;
  // None on the legal pages, nor on Starlight's own 404 page, which no schema checks.
  const { searchTitle } = entry.data;
  if (!searchTitle) return;
  for (const tag of head) {
    if (tag.tag === "title") tag.content = searchTitle;
    if (tag.tag === "meta" && tag.attrs?.property === "og:title") tag.attrs.content = searchTitle;
  }
});
