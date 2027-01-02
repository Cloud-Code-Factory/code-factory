// /llms.txt: the llmstxt.org index of the site for answer engines and agents. Home, Pricing, then every sidebar
// page, in sidebar order, at its Markdown copy, with its title and description. The summary above them is in Home's words.
import type { APIRoute } from "astro";
import { getEntry } from "astro:content";
import * as home from "../home";
import { llmsTxt, sidebarIds } from "../markdown-copy";
import * as pricing from "../pricing";
import { sidebar, title } from "../site-settings.mjs";

export const GET: APIRoute = async ({ site }) => {
  if (!site) throw new Error("astro.config.mjs sets no site");
  const pages = await Promise.all(
    sidebarIds(sidebar).map(async (id) => {
      const entry = await getEntry("docs", id);
      if (!entry) throw new Error(`the sidebar names ${id}, which isn't a docs page`);
      return { id, title: entry.data.title, description: entry.data.description };
    }),
  );
  pages.unshift(
    { id: "index", title: home.title, description: home.summary },
    { id: "pricing", title: pricing.title, description: pricing.summary },
  );
  return new Response(llmsTxt(site.href, title, home.llmsSummary, pages), {
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
};
