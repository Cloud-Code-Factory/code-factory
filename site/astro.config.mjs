// @ts-check
// The public site (ADR 0004): Astro + Starlight, fully static, served by Cloudflare at https://codefactory.cloud
// (wrangler.jsonc). Starlight has the docs, under /docs/; Home and Pricing are in src/pages/. `make test-site` checks, builds and tests it; the deploy workflow ships it.
import sitemap from "@astrojs/sitemap";
import starlight from "@astrojs/starlight";
import { defineConfig } from "astro/config";
import starlightLinksValidator from "starlight-links-validator";
import { lastChanged } from "./src/git-dates.mjs";
import { head } from "./src/head.mjs";
import { sourcePublic, sourceRepo } from "./src/licence.mjs";
import { description, sidebar, title } from "./src/site-settings.mjs";

export default defineConfig({
  site: "https://codefactory.cloud",
  integrations: [
    // In place of the one Starlight adds. A dated version of the terms stays out: /terms/ is in (src/legal.ts).
    // Each page has the date it last changed, when git can say.
    sitemap({
      filter: (page) => !/\/terms\/./.test(page),
      serialize: (item) => ({ ...item, lastmod: lastChanged(new URL(item.url).pathname)?.toISOString() }),
    }),
    starlight({
      // Title, description and sidebar live in src/site-settings.mjs; /llms.txt and the Markdown copies read the title and sidebar too.
      title,
      description,
      // The footer: Starlight's own, then the maker and licence lines.
      components: { Footer: "./src/components/Footer.astro" },
      // The header's GitHub icon, while the repo is public (src/licence.mjs).
      social: sourcePublic ? [{ icon: "github", label: "GitHub", href: sourceRepo }] : [],
      // A broken internal link fails `astro build`. The validator can't see a page that isn't Starlight's, so Pricing is left
      // to tests/pricing.test.ts.
      plugins: [starlightLinksValidator({ exclude: ["/pricing/"] })],
      sidebar,
      head,
      // Each docs page's search title, in place of its title and the site's; then the 404 page's own tags;
      // then the date a docs page last changed.
      routeMiddleware: ["./src/search-title.ts", "./src/not-found.ts", "./src/last-changed.ts"],
      customCss: ["./src/styles/docs.css"],
    }),
  ],
});
