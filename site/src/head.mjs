// @ts-check
// Tags in the <head> of every page: the docs' (Starlight's `head` option in astro.config.mjs) and the
// product pages' (src/layouts/ProductPage.astro).

// Cloudflare Web Analytics: cookieless page views, no consent banner. The token is public; it comes from the
// dashboard's Web Analytics site for codefactory.cloud, set as the repo variable CF_WEB_ANALYTICS_TOKEN, which the
// Deploy site workflow passes to the build (and refuses to deploy without). With no token the beacon is left out,
// so a dead token never ships. `make test-site` builds with a stand-in token so the tests see the beacon.
const analyticsToken = process.env.CF_WEB_ANALYTICS_TOKEN?.trim();

// The picture a shared link shows, on every page: public/share.png, which make site-shots draws (shots/share.ts). Its alt
// text has the words in it, Home's headline (home.ts) among them.
export const sharePicture = {
  url: "https://codefactory.cloud/share.png", // the whole address, as sharing needs
  width: 1200,
  height: 630,
  alt: "Code Factory: your GitHub issues, turned into pull requests. Below, the console: two jobs working, one waiting on you, and the queue of ready work.",
};

/** @type {{ tag: "link" | "script" | "meta", attrs: Record<string, string | true> }[]} */
export const head = [
  // Fallbacks for clients that can't use the /favicon.svg link (Starlight's own on the docs pages). The .ico also holds
  // a 16x16, but with that in its sizes, or no sizes at all, Chrome takes it over the SVG.
  { tag: "link", attrs: { rel: "icon", href: "/favicon.ico", sizes: "32x32" } },
  { tag: "link", attrs: { rel: "apple-touch-icon", href: "/apple-touch-icon.png" } },
  { tag: "meta", attrs: { property: "og:image", content: sharePicture.url } },
  { tag: "meta", attrs: { property: "og:image:width", content: String(sharePicture.width) } },
  { tag: "meta", attrs: { property: "og:image:height", content: String(sharePicture.height) } },
  { tag: "meta", attrs: { property: "og:image:alt", content: sharePicture.alt } },
  // The large card. Starlight has this tag of its own, which this one replaces.
  { tag: "meta", attrs: { name: "twitter:card", content: "summary_large_image" } },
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
