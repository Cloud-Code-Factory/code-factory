// The home page's banner announcing that the source is public, shown while `sourcePublic` in src/licence.mjs is on.
// It's route middleware because the page's frontmatter, where Starlight's `banner` option goes, can't read the flag.
// Temporary: to remove it, delete this file, its `routeMiddleware` line in astro.config.mjs and its block in
// tests/source-links.test.ts.
import { defineRouteMiddleware } from "@astrojs/starlight/route-data";
import { sourcePublic, sourceRepo } from "./licence.mjs";

export const onRequest = defineRouteMiddleware(({ url, locals }) => {
  if (!sourcePublic || url.pathname !== "/") return;
  locals.starlightRoute.entry.data.banner = {
    content: `Code Factory's source is now <a href="${sourceRepo}">on GitHub</a>.`,
  };
});
