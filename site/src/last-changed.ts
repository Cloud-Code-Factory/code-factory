// The date each docs page last changed, in its footer. Starlight's own `lastUpdated` option would show a shallow clone's
// one commit as every page's date, and the Release notes page's would be its own file's rather than its versions'.
import { defineRouteMiddleware } from "@astrojs/starlight/route-data";
import { lastChanged } from "./git-dates.mjs";
import { pagePath } from "./markdown-copy";

export const onRequest = defineRouteMiddleware(({ locals }) => {
  const route = locals.starlightRoute;
  const path = pagePath(route.id);
  // The legal pages say when they are in force instead.
  if (path.startsWith("/docs/")) route.lastUpdated = lastChanged(path);
});
