// The Markdown copy of the page beside it.
import type { APIRoute, GetStaticPaths } from "astro";
import { getCollection } from "astro:content";
import { legalMarkdown, legalPages, type LegalPage } from "../../../legal";

export const getStaticPaths = (async () =>
  legalPages(await getCollection("legal"))
    .filter(({ id }) => id.startsWith("terms/"))
    .map((page) => ({ params: { version: page.id.slice("terms/".length) }, props: { page } }))) satisfies GetStaticPaths;

export const GET: APIRoute = ({ props, site }) => {
  if (!site) throw new Error("astro.config.mjs sets no site");
  const { page } = props as { page: LegalPage };
  return new Response(legalMarkdown(site.href, page), { headers: { "Content-Type": "text/markdown; charset=utf-8" } });
};
