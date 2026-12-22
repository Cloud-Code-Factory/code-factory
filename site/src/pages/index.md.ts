// Home's Markdown copy, at /index.md. The docs pages' copies are made in [...slug]/index.md.ts.
import type { APIRoute } from "astro";
import { homeMarkdown } from "../home";

export const GET: APIRoute = ({ site }) => {
  if (!site) throw new Error("astro.config.mjs sets no site");
  return new Response(homeMarkdown(site.href), { headers: { "Content-Type": "text/markdown; charset=utf-8" } });
};
