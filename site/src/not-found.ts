// The docs' 404 page is Starlight's, and is no page to find: it is marked noindex, and the tags that name its address are
// taken out. A route middleware, as the `head` option (astro.config.mjs) can only add or replace tags, on every page.
import { defineRouteMiddleware } from "@astrojs/starlight/route-data";

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute;
  if (route.id !== "404") return;
  route.head = route.head.filter(({ attrs }) => attrs?.rel !== "canonical" && attrs?.property !== "og:url");
  route.head.push({ tag: "meta", attrs: { name: "robots", content: "noindex" } });
});
