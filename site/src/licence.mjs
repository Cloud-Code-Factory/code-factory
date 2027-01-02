// @ts-check
// The licence and the link to the source, for the footers (components/Credits.astro), the FAQ's "Is Code Factory open
// source?" entry, the docs header's GitHub icon (astro.config.mjs) and the product pages' GitHub link
// (layouts/ProductPage.astro) and the pricing page's (pricing.ts).
// `sourcePublic` puts the link to the repo in all of them, and in the FAQ's, Home's and Pricing's Markdown copies; turn it off if the repo
// stops being public. The wording around it ("Source available under
// FSL-1.1-ALv2") reads right either way.

// Who makes and signs Code Factory, for the footers and Home's structured data (home.ts).
export const maker = { name: "BK Software Development", url: "https://bksoftwaredevelopment.com" };

export const licence = { id: "FSL-1.1-ALv2", url: "https://fsl.software/" };

export const sourceRepo = "https://github.com/Cloud-Code-Factory/code-factory";

// Whether the site links the source repo. Keep it in step with the repo's visibility.
export const sourcePublic = true;

// A page marks where the source link goes with this MDX component, alone on its line (the FAQ does). On the page,
// components/SourceLink.astro renders it; in the page's Markdown copy, withSourceLink below stands in for it. With
// the flag off both are nothing; with it on, a sentence linking the repo.
export const SOURCE_LINK_MARKER = "<SourceLink />";

export const SOURCE_LINK_TEXT = "The source is on GitHub:";
export const SOURCE_REPO_NAME = new URL(sourceRepo).pathname.slice(1);

/**
 * A page's source with the marker line replaced, for its Markdown copy (src/pages/[...slug]/index.md.ts).
 * @param {string} body
 * @param {boolean} [isPublic]
 */
export function withSourceLink(body, isPublic = sourcePublic) {
  const sentence = isPublic ? `${SOURCE_LINK_TEXT} [${SOURCE_REPO_NAME}](${sourceRepo}).` : "";
  return body
    .split("\n")
    .map((line) => (line.trim() === SOURCE_LINK_MARKER ? sentence : line))
    .join("\n");
}
