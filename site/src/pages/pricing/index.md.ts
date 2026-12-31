// The pricing page's Markdown copy, at /pricing/index.md.
import type { APIRoute } from "astro";
import { pricingMarkdown } from "../../pricing";

export const GET: APIRoute = ({ site }) => {
  if (!site) throw new Error("astro.config.mjs sets no site");
  return new Response(pricingMarkdown(site.href), { headers: { "Content-Type": "text/markdown; charset=utf-8" } });
};
