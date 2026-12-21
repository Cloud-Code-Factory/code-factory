// @ts-check
// The public site (ADR 0004): Astro + Starlight, fully static, served by Cloudflare at https://codefactory.cloud
// (wrangler.jsonc). `make test-site` checks, builds and tests it; the deploy workflow ships it.
import starlight from "@astrojs/starlight";
import { defineConfig } from "astro/config";
import starlightLinksValidator from "starlight-links-validator";
import { sourcePublic, sourceRepo } from "./src/licence.mjs";
import { description, sidebar, title } from "./src/site-settings.mjs";

// Cloudflare Web Analytics: cookieless page views, no consent banner. The token is public; it comes from the
// dashboard's Web Analytics site for codefactory.cloud, set as the repo variable CF_WEB_ANALYTICS_TOKEN, which the
// Deploy site workflow passes to the build (and refuses to deploy without). With no token the beacon is left out,
// so a dead token never ships. `make test-site` builds with a stand-in token so the tests see the beacon.
const analyticsToken = process.env.CF_WEB_ANALYTICS_TOKEN?.trim();

export default defineConfig({
  site: "https://codefactory.cloud",
  integrations: [
    starlight({
      // Title, summary and sidebar live in src/site-settings.mjs, which /llms.txt and the Markdown copies read too.
      title,
      description,
      // The footer: Starlight's own, then a "Made by BK Software Development" line.
      components: { Footer: "./src/components/Footer.astro" },
      // The header's GitHub icon, while the repo is public (src/licence.mjs).
      social: sourcePublic ? [{ icon: "github", label: "GitHub", href: sourceRepo }] : [],
      // The home page's temporary banner.
      routeMiddleware: "./src/source-banner.ts",
      // A broken internal link fails `astro build`.
      plugins: [starlightLinksValidator()],
      sidebar,
      head: [
        // Fallbacks for clients that can't use Starlight's /favicon.svg link. The .ico also holds a
        // 16x16, but with that in its sizes, or no sizes at all, Chrome takes it over the SVG.
        { tag: "link", attrs: { rel: "icon", href: "/favicon.ico", sizes: "32x32" } },
        { tag: "link", attrs: { rel: "apple-touch-icon", href: "/apple-touch-icon.png" } },
        ...(analyticsToken
          ? [
              {
                tag: /** @type {const} */ ("script"),
                attrs: {
                  defer: true,
                  src: "https://static.cloudflareinsights.com/beacon.min.js",
                  "data-cf-beacon": JSON.stringify({ token: analyticsToken }),
                },
              },
            ]
          : []),
      ],
    }),
  ],
});
