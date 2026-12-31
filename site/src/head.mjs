// @ts-check
// Tags in the <head> of every page: the docs' (Starlight's `head` option in astro.config.mjs) and the
// product pages' (src/layouts/ProductPage.astro).

// Cloudflare Web Analytics: cookieless page views, no consent banner. The token is public; it comes from the
// dashboard's Web Analytics site for codefactory.cloud, set as the repo variable CF_WEB_ANALYTICS_TOKEN, which the
// Deploy site workflow passes to the build (and refuses to deploy without). With no token the beacon is left out,
// so a dead token never ships. `make test-site` builds with a stand-in token so the tests see the beacon.
const analyticsToken = process.env.CF_WEB_ANALYTICS_TOKEN?.trim();

/** @type {{ tag: "link" | "script", attrs: Record<string, string | true> }[]} */
export const head = [
  // Fallbacks for clients that can't use the /favicon.svg link (Starlight's own on the docs pages). The .ico also holds
  // a 16x16, but with that in its sizes, or no sizes at all, Chrome takes it over the SVG.
  { tag: "link", attrs: { rel: "icon", href: "/favicon.ico", sizes: "32x32" } },
  { tag: "link", attrs: { rel: "apple-touch-icon", href: "/apple-touch-icon.png" } },
];

if (analyticsToken) {
  head.push({
    tag: "script",
    attrs: {
      defer: true,
      src: "https://static.cloudflareinsights.com/beacon.min.js",
      "data-cf-beacon": JSON.stringify({ token: analyticsToken }),
    },
  });
}
