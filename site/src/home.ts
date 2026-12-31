// What Home, the product page at the site's root, says. The page (src/pages/index.astro), its Markdown copy
// (/index.md) and its line in /llms.txt all read it from here, so they can't drift apart. Home isn't a docs page and
// isn't in the sidebar. Every claim here has to match the docs.
import { sourcePublic, sourceRepo } from "./licence.mjs";
import { title } from "./site-settings.mjs";

export { title };

// The tagline, a small line above the pitch. The README opens with both.
export const tagline = "The factory floor for Claude Code.";

export const pitch = "Your GitHub issues, turned into pull requests.";

export const summary =
  "Code Factory is a Mac app. It runs the ready issues in your repos in Claude Code sessions, each on its own branch, and opens the pull requests.";

export const installCommand = "brew install --cask cloud-code-factory/tap/code-factory";

export const cost = "Free, with no Code Factory account. Jobs run on your own Claude account.";

// The app's own requirement, as Install gives it; a worker can still be a Linux machine.
export const macOnly = "Mac only: macOS 13 or later, on Apple silicon or Intel.";

export const installGuide = "/docs/install/";

// The pricing page, whose words are in pricing.ts: the one home for prices.
export const pricingPage = "/pricing/";

// The docs' overview.
export const docsOverview = "/docs/";

export const stepsHeading = "You decide what’s ready. It does the rest in the open.";

export const steps = [
  { name: "Queue", text: "Label an issue ready on GitHub and it joins the repo’s queue. Start it yourself, or let Auto do it." },
  { name: "Session", text: "Each job gets a Claude Code session, a worktree and a branch. Watch it work, and answer when it needs you." },
  { name: "Pull request", text: "The session opens a pull request, reviews it and fixes what the review finds." },
  {
    name: "Merge gate",
    text: "Nothing merges until checks are green and review findings are handled. Ask waits for your click. Auto doesn’t.",
  },
];

// What it does besides building issues, in a section after the steps. Each links to the docs section it sums up.
export const alsoHeading = "It reviews, triages and keeps you posted.";

export const also = [
  {
    name: "Pull request reviews",
    text: "Have a Claude session review any open pull request, a teammate’s too. For one that isn’t from a fork, it can also fix what it finds and push the fixes.",
    path: "/docs/concepts/terminals/#review-terminals",
  },
  {
    name: "Triage",
    text: "Start a Claude session on an issue waiting for triage. It checks the claim against the code, asks you what isn’t clear and recommends what to do. It needs the mattpocock-skills plugin.",
    path: "/docs/concepts/queue/#the-triage-queue",
  },
  {
    name: "Wall display",
    text: "Show what is running, what is up next and what needs you on a screen that’s always on, such as a monitor, a TV or a Raspberry Pi’s.",
    path: "/docs/wall-display/",
  },
];

// The docs pages the page points to after the steps, and its Markdown copy lists after Install.
export const moreDocs = [
  { name: "accounts", title: "Accounts and usage", path: "/docs/concepts/accounts-and-usage/" },
  { name: "remote access", title: "Remote access", path: "/docs/remote-access/" },
  { name: "workers", title: "Workers", path: "/docs/workers/" },
];

// The job both demos show, all of it made up. It goes through six steps, 0 to 5, one for each status.
export const demo = {
  repo: "acme/storefront",
  issue: "#224 Search loses its filters on Back",
  pullRequest: "PR #231 Keep search filters on Back",
  question: "Keep the filters in the URL?",
  statuses: ["ready", "working", "needs you", "awaiting merge", "merging", "merged"],
};

// Home's Markdown copy, /index.md.
export function homeMarkdown(site: string): string {
  const url = (path: string) => new URL(path, site).href;
  return `# ${title}

${tagline}

**${pitch}**

${summary}

## Install

\`\`\`sh
${installCommand}
\`\`\`

${cost} [See pricing](${url(pricingPage)}). ${macOnly} [Read the install guide](${url(installGuide)})

## How it works

${stepsHeading}

${steps.map((step, i) => `${i + 1}. **${step.name}:** ${step.text}`).join("\n")}

## ${alsoHeading}

${also.map((a) => `- **[${a.name}](${url(a.path)}):** ${a.text}`).join("\n")}

## Docs

- [Overview](${url(docsOverview)})
- [Install](${url(installGuide)})
${moreDocs.map((d) => `- [${d.title}](${url(d.path)})`).join("\n")}
${sourcePublic ? `\n[Source on GitHub](${sourceRepo})\n` : ""}`;
}
