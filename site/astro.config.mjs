// @ts-check
// The public site (ADR 0004): Astro + Starlight, fully static, served by Cloudflare at https://codefactory.cloud
// (wrangler.jsonc). Starlight has the docs, under /docs/; Home is src/pages/index.astro. `make test-site` checks, builds and tests it; the deploy workflow ships it.
import starlight from "@astrojs/starlight";
import { defineConfig } from "astro/config";
import starlightLinksValidator from "starlight-links-validator";
import { head } from "./src/head.mjs";
import { sourcePublic, sourceRepo } from "./src/licence.mjs";
import { description, sidebar, title } from "./src/site-settings.mjs";

export default defineConfig({
  site: "https://codefactory.cloud",
  integrations: [
    starlight({
      // Title, summary and sidebar live in src/site-settings.mjs, which /llms.txt and the Markdown copies read too.
      title,
      description,
      // The footer: Starlight's own, then the maker and licence lines.
      components: { Footer: "./src/components/Footer.astro" },
      // The header's GitHub icon, while the repo is public (src/licence.mjs).
      social: sourcePublic ? [{ icon: "github", label: "GitHub", href: sourceRepo }] : [],
      // A broken internal link fails `astro build`.
      plugins: [starlightLinksValidator()],
      sidebar,
      head,
      customCss: ["./src/styles/docs.css"],
    }),
  ],
});
