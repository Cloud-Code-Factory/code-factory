// @ts-check
// The site's title, description and sidebar, shared by astro.config.mjs (which hands them to Starlight) and the endpoints
// that write /llms.txt and each page's Markdown copy, so a page added to the sidebar gets both with no further
// changes. Home and Pricing aren't docs pages: what they say is in src/home.ts and src/pricing.ts.

export const title = "Code Factory";

// Starlight's, for a page with none of its own. The summary in /llms.txt is Home's (src/home.ts).
export const description =
  "Runs the ready work in your GitHub repos in Claude Code sessions, and shows them in a local console.";

// The sidebar, and so the prev/next links, in a fixed order: the overview (/docs/) first, FAQ last. Every page is under
// /docs/, its source in src/content/docs/docs/. A new page goes in here by hand; the built-site test fails on a page the
// sidebar leaves out.
/** @satisfies {NonNullable<import("@astrojs/starlight/types").StarlightUserConfig["sidebar"]>} */
export const sidebar = [
  "docs",
  { label: "Get started", items: ["docs/install", "docs/prepare-your-work"] },
  {
    label: "Concepts",
    items: ["docs/concepts/queue", "docs/concepts/jobs", "docs/concepts/terminals", "docs/concepts/merging", "docs/concepts/accounts-and-usage"],
  },
  {
    label: "Devices and machines",
    items: [
      "docs/using-the-console",
      "docs/remote-access",
      "docs/cloudflare-tunnel",
      "docs/wall-display",
      "docs/workers",
      "docs/add-a-worker",
      "docs/where-jobs-run",
      "docs/worker-sign-ins",
      "docs/worker-troubleshooting",
      "docs/fly-sprites",
      "docs/code-factory-cloud",
      "docs/set-up-a-cloud-worker",
    ],
  },
  { label: "Updates and help", items: ["docs/updating", "docs/reference", "docs/release-notes", "docs/faq"] },
];
