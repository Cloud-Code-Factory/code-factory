// @ts-check
// The licence and the link to the source, for the footer (components/Footer.astro) and the FAQ's "Is Code
// Factory open source?" entry. The repo isn't public yet, so the link to it stays off until `sourcePublic`
// is turned on: that one line puts it in the footer, the FAQ page and the FAQ's Markdown copy. The wording around it
// ("Source available under FSL-1.1-ALv2") reads right either way.

export const licence = { id: "FSL-1.1-ALv2", url: "https://fsl.software/" };

export const sourceRepo = "https://github.com/Cloud-Code-Factory/code-factory";

// Off until the repo goes public. Turn it on when the repo's visibility switches.
export const sourcePublic = false;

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
