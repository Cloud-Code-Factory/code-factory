// What the pricing page (/pricing/) says: the one home for prices. The page (src/pages/pricing/index.astro), its Markdown
// copy (/pricing/index.md) and its line in /llms.txt all read it from here. The rule behind it is ADR 0023: everything that
// runs on the user's machines is free for good, and only what we host is paid. The prices are final. When Code Factory
// Cloud opens (#9), the "Not available yet" labels go.
import { installGuide, pricingPage } from "./home";
import { licence, sourcePublic, sourceRepo } from "./licence.mjs";

export { pricingPage };

export const title = "Pricing";

export const summary =
  "Code Factory is free, at work too, and always will be. You pay only for what we host: the Relay and cloud workers, which aren’t available yet.";

export const headline = "Free, and always will be.";

export const intro = "Code Factory runs on your own machines and costs nothing, at work too. You pay only for what we host.";

export interface Link {
  text: string;
  href: string; // a path on the site, or another site's address
}

export const source = {
  heading: "Source available",
  text: "Read it, change it, run it yourself. The one limit: you can’t use it to make a product that competes with Code Factory commercially. Each release becomes Apache-2.0 two years after it ships.",
  links: [
    ...(sourcePublic ? [{ text: "Read the source on GitHub", href: sourceRepo }] : []),
    { text: `Read the licence, ${licence.id}`, href: licence.url },
  ] as Link[],
};

export const plansHeading = "What we host is all you pay for.";

export interface Plan {
  name: string;
  price: string;
  available: string;
  what: string;
  details: { text: string; link?: Link }[];
  link: Link;
}

export const plans: Plan[] = [
  {
    name: "Code Factory",
    price: "Free",
    available: "Available now",
    what: "The whole app: the queue, jobs, merging, your own workers, wall displays, and remote access at the LAN and Internet levels.",
    details: [{ text: "For any size of team, with no account." }, { text: "Features added to the app later are free too." }],
    link: { text: "Install Code Factory", href: installGuide },
  },
  {
    name: "Relay",
    price: "$5 a month",
    available: "Not available yet",
    what: "The console from anywhere, with no port opened on your router.",
    details: [],
    link: { text: "Read about the Relay", href: "/docs/code-factory-cloud/#the-relay-level" },
  },
  {
    name: "Cloud workers",
    price: "$10 a month, plus usage",
    available: "Not available yet",
    what: "Machines we run for your jobs, with none of your own to set up.",
    details: [
      { text: "Includes the Relay." },
      { text: "Up to 3 workers at once." },
      { text: "The first $2 of usage each month is free, for the account." },
      { text: "An hour of light work is about $0.15." },
      {
        text: "A $25 monthly spend cap on usage, which you can change.",
        link: { text: "How the spend cap works", href: "/docs/code-factory-cloud/#billing-usage-and-the-spend-cap" },
      },
    ],
    link: { text: "Read about cloud workers", href: "/docs/code-factory-cloud/#cloud-workers" },
  },
];

export const currency = "Prices are in US dollars, before tax.";

export const others = {
  heading: "What you pay others",
  text: "Jobs run on your own Claude account, and a worker of your own may cost money wherever you host it.",
};

// The page's Markdown copy, /pricing/index.md.
export function pricingMarkdown(site: string): string {
  const link = ({ text, href }: Link) => `[${text}](${new URL(href, site).href})`;
  const plan = (p: Plan) => `### ${p.name}: ${p.price}

${p.available}. ${p.what}

${[...p.details.map((d) => (d.link ? `${d.text} ${link(d.link)}` : d.text)), link(p.link)].map((line) => `- ${line}`).join("\n")}`;
  return `# ${title}

**${headline}**

${intro}

## ${source.heading}

${source.text}

${source.links.map((l) => `- ${link(l)}`).join("\n")}

## ${plansHeading}

${plans.map(plan).join("\n\n")}

${currency}

## ${others.heading}

${others.text}
`;
}
